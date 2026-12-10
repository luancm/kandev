package messagequeue

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/errands/metrics"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/kandev/kandev/internal/task/repository/conversationtx"
	"github.com/kandev/kandev/internal/task/repository/turnsql"
)

const managedInputOriginErrand = "errand"

type ErrandAdmissionReceipt struct {
	ManagedInputReceipt
	Conversation *models.ConversationMutationReceipt
}

// AdmitErrandReturn joins the immutable outbox, transcript and managed FIFO under
// the same admission lock as ordinary prompts. Only the outbox supplies content.
func (s *Service) AdmitErrandReturn(ctx context.Context, identity QueueSessionIdentity, id string) (ErrandAdmissionReceipt, error) {
	repo, ok := s.repo.(*sqliteRepository)
	if !ok {
		return ErrandAdmissionReceipt{}, ErrEntryNotFound
	}
	var receipt ErrandAdmissionReceipt
	err := s.WithSessionAdmission(ctx, identity.SessionID, func(ctx context.Context) error {
		var err error
		receipt, err = repo.admitErrandReturn(ctx, identity, id, s.MaxPerSession())
		return err
	})
	return receipt, err
}

type errandReturn struct {
	ID         string
	InputID    string `db:"input_id"`
	MessageID  string `db:"message_id"`
	TurnID     string `db:"origin_turn_id"`
	Occurrence string `db:"occurrence_key"`
	Payload    string
	Digest     string
	State      string
	ReceiptID  string `db:"receipt_id"`
}

func (r *sqliteRepository) admitErrandReturn(ctx context.Context, identity QueueSessionIdentity, id string, maxQueue int) (ErrandAdmissionReceipt, error) {
	// The active-task guard locks the task without excluding foreign-key references.
	// Ordinary transcript writers take the turn lock before the conversation revision.
	lock := func(ctx context.Context, tx *sqlx.Tx, taskID string) error {
		if err := r.guardActiveTaskTx(ctx, tx, taskID); err != nil {
			return err
		}
		return turnsql.LockSessionTurnWrites(ctx, tx, tx.DriverName(), identity.SessionID)
	}
	tx, unlock, err := r.beginManagedInputWithLocks(ctx, identity, "errand return", lock)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	defer func() { _ = tx.Rollback(); unlock() }()
	var out errandReturn
	err = tx.GetContext(ctx, &out, tx.Rebind(`SELECT e.id,e.origin_turn_id,o.input_id,o.message_id,o.occurrence_key,o.payload,o.digest,o.state,o.receipt_id FROM errand_returns o
 JOIN errands e ON e.id=o.errand_id JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id
 JOIN task_sessions s ON s.id=e.session_id AND s.task_id=t.id AND s.queue_incarnation_id=e.incarnation_id
 JOIN task_session_turns turn ON turn.id=e.origin_turn_id AND turn.task_session_id=s.id AND turn.task_id=t.id
 WHERE e.id=? AND e.task_id=? AND e.session_id=? AND e.incarnation_id=? AND (o.state='queued' OR (o.state='pending' AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT','STARTING')))`), id, identity.TaskID, identity.SessionID, identity.SessionIncarnationID)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(out.Payload))) != out.Digest {
		return ErrandAdmissionReceipt{}, ErrQueueIDConflict
	}
	receipt, err := r.enqueueErrandReport(ctx, tx, identity, out, maxQueue)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	if out.State == "pending" {
		metrics.Queued()
	}
	return receipt, nil
}

func (r *sqliteRepository) enqueueErrandReport(ctx context.Context, tx *sqlx.Tx, identity QueueSessionIdentity, out errandReturn, maxQueue int) (ErrandAdmissionReceipt, error) {
	request := ManagedInputRequest{ID: out.InputID, OccurrenceKey: out.Occurrence, PayloadDigest: out.Digest, Payload: out.Payload, Origin: managedInputOriginErrand}
	msg := managedInputQueueMessage(identity, request)
	msg.Metadata[MetadataDurableTranscriptMessageID] = out.MessageID
	msg.Metadata["errand_id"] = out.ID
	fp, err := managedInputFingerprint(identity, request)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	qfp, err := queueAdmissionFingerprint(identity, msg)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	receipt, replay, err := r.admitManagedInputTx(ctx, tx, identity, request, maxQueue, fp, qfp, msg)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	if receipt.ID != out.InputID || replay != (out.State == "queued") {
		return ErrandAdmissionReceipt{}, ErrQueueIDConflict
	}
	meta, err := json.Marshal(map[string]string{"errand_id": out.ID, "digest": out.Digest})
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	if replay {
		if err := out.verifyReplay(ctx, tx, identity, string(meta), qfp); err != nil {
			return ErrandAdmissionReceipt{}, err
		}
		return ErrandAdmissionReceipt{ManagedInputReceipt: receipt}, nil
	}

	now := time.Now().UTC()
	mutation, err := conversationtx.InsertMessage(ctx, tx, &models.Message{ID: out.MessageID, TaskID: identity.TaskID, TaskSessionID: identity.SessionID, TurnID: out.TurnID, AuthorType: models.MessageAuthorUser, Type: models.MessageTypeMessage, Content: out.Payload, CreatedAt: now, UpdatedAt: now}, string(meta))
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_returns SET state='queued',receipt_id=? WHERE errand_id=?"), receipt.ID, out.ID)
	if err != nil {
		return ErrandAdmissionReceipt{}, err
	}
	return ErrandAdmissionReceipt{ManagedInputReceipt: receipt, Conversation: mutation}, nil
}

func (out errandReturn) verifyReplay(ctx context.Context, tx *sqlx.Tx, identity QueueSessionIdentity, meta, qfp string) error {
	var count int
	err := tx.GetContext(ctx, &count, tx.Rebind(`SELECT COUNT(*) FROM task_session_messages m JOIN queue_admission_receipts q ON q.task_id=m.task_id AND q.session_id=m.task_session_id WHERE m.id=? AND m.task_id=? AND m.task_session_id=? AND m.turn_id=? AND m.content=? AND m.metadata=? AND q.session_incarnation_id=? AND q.client_queue_id=? AND q.accepted_queue_id=? AND q.request_fingerprint=?`), out.MessageID, identity.TaskID, identity.SessionID, out.TurnID, out.Payload, meta, identity.SessionIncarnationID, out.Occurrence, out.InputID, qfp)
	if err != nil {
		return err
	}
	if count != 1 || out.ReceiptID != out.InputID {
		return ErrQueueIDConflict
	}
	return nil
}

func retireRemovedErrand(ctx context.Context, tx *sqlx.Tx, msg QueuedMessage, changes *metrics.WakeChanges) error {
	if msg.QueuedBy != QueuedByServer || msg.Metadata[metadataManagedInputOrigin] != managedInputOriginErrand {
		return nil
	}
	return retireErrandReceipt(ctx, tx, msg, "user_removed", changes)
}

func retireErrandReceipt(ctx context.Context, tx *sqlx.Tx, msg QueuedMessage, reason string, changes *metrics.WakeChanges) error {
	state := ManagedInputStateCancelled
	if msg.IsDeliveryAttempted() {
		state, reason = ManagedInputStateUncertain, "dispatch_attempted_without_receipt"
	}
	res, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE managed_input_receipts SET state=?,outcome=?,updated_at=?
 WHERE input_id=? AND task_id=? AND session_id=? AND origin='errand' AND state='accepted'`), state, reason, time.Now().UTC(), msg.ID, msg.TaskID, msg.SessionID)
	if err != nil {
		return err
	}
	if err := requireOneManagedInputRow(res); err != nil {
		return err
	}
	countRetiredWake(changes, state)
	return nil
}

func countRetiredWake(changes *metrics.WakeChanges, state ManagedInputState) {
	if state == ManagedInputStateUncertain {
		changes.Uncertain++
	} else {
		changes.Unavailable++
	}
}

func commitWakeChanges(tx *sqlx.Tx, changes *metrics.WakeChanges) error {
	if err := tx.Commit(); err != nil {
		return err
	}
	changes.Publish()
	return nil
}
