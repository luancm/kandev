package messagequeue

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// AdmitErrandReturn joins the immutable outbox, transcript and managed FIFO under
// the same admission lock as ordinary prompts. Only the outbox supplies content.
func (s *Service) AdmitErrandReturn(ctx context.Context, identity QueueSessionIdentity, id string) (ManagedInputReceipt, error) {
	repo, ok := s.repo.(*sqliteRepository)
	if !ok {
		return ManagedInputReceipt{}, ErrEntryNotFound
	}
	var receipt ManagedInputReceipt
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

func (r *sqliteRepository) admitErrandReturn(ctx context.Context, identity QueueSessionIdentity, id string, maxQueue int) (ManagedInputReceipt, error) {
	tx, unlock, err := r.beginManagedInputTx(ctx, identity, "errand return", true)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	defer func() { _ = tx.Rollback(); unlock() }()
	var out errandReturn
	err = tx.GetContext(ctx, &out, tx.Rebind(`SELECT e.id,e.origin_turn_id,o.input_id,o.message_id,o.occurrence_key,o.payload,o.digest,o.state,o.receipt_id FROM errand_returns o
 JOIN errands e ON e.id=o.errand_id JOIN tasks t ON t.id=e.task_id AND t.workspace_id=e.workspace_id
 JOIN task_sessions s ON s.id=e.session_id AND s.task_id=t.id AND s.queue_incarnation_id=e.incarnation_id
 JOIN task_session_turns turn ON turn.id=e.origin_turn_id AND turn.task_session_id=s.id AND turn.task_id=t.id
 WHERE e.id=? AND e.task_id=? AND e.session_id=? AND e.incarnation_id=? AND (o.state='queued' OR (o.state='pending' AND s.state IN ('RUNNING','IDLE','WAITING_FOR_INPUT','STARTING')))`), id, identity.TaskID, identity.SessionID, identity.SessionIncarnationID)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(out.Payload))) != out.Digest {
		return ManagedInputReceipt{}, ErrQueueIDConflict
	}
	receipt, err := r.enqueueErrandReport(ctx, tx, identity, out, maxQueue)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return ManagedInputReceipt{}, err
	}
	return receipt, nil
}

func (r *sqliteRepository) enqueueErrandReport(ctx context.Context, tx *sqlx.Tx, identity QueueSessionIdentity, out errandReturn, maxQueue int) (ManagedInputReceipt, error) {
	request := ManagedInputRequest{ID: out.InputID, OccurrenceKey: out.Occurrence, PayloadDigest: out.Digest, Payload: out.Payload, Origin: "errand"}
	msg := managedInputQueueMessage(identity, request)
	msg.Metadata[MetadataDurableTranscriptMessageID] = out.MessageID
	msg.Metadata["errand_id"] = out.ID
	fp, err := managedInputFingerprint(identity, request)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	qfp, err := queueAdmissionFingerprint(identity, msg)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	receipt, replay, err := r.admitManagedInputTx(ctx, tx, identity, request, maxQueue, fp, qfp, msg)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	if receipt.ID != out.InputID || replay != (out.State == "queued") {
		return ManagedInputReceipt{}, ErrQueueIDConflict
	}
	meta, err := json.Marshal(map[string]string{"errand_id": out.ID, "digest": out.Digest})
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	if replay {
		if err := out.verifyReplay(ctx, tx, identity, string(meta), qfp); err != nil {
			return ManagedInputReceipt{}, err
		}
		return receipt, nil
	}

	now := time.Now().UTC()
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO task_session_messages(id,task_session_id,task_id,turn_id,author_type,content,metadata,created_at,updated_at) VALUES(?,?,?,?,'user',?,?,?,?)`), out.MessageID, identity.SessionID, identity.TaskID, out.TurnID, out.Payload, string(meta), now, now)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE errand_returns SET state='queued',receipt_id=? WHERE errand_id=?"), receipt.ID, out.ID)
	if err != nil {
		return ManagedInputReceipt{}, err
	}
	return receipt, nil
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
