package messagequeue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands/metrics"
)

// ErrandReceiptIdentity binds the outbox (o) and managed receipt (r) to the
// immutable origin (e).
const ErrandReceiptIdentity = `r.input_id=o.receipt_id AND r.input_id=o.input_id
 AND r.task_id=e.task_id AND r.session_id=e.session_id AND r.session_incarnation_id=e.incarnation_id
 AND r.payload_digest=o.digest AND r.occurrence_key=o.occurrence_key AND r.origin='errand'`

const errandSubmissionIdentity = `submission.id='prompt:errand-return:' || r.input_id
 AND submission.dispatch_attempt_id=submission.id AND submission.incarnation_id=r.session_incarnation_id AND submission.session_id=r.session_id`

const errandTerminalEvidence = `EXISTS (SELECT 1 FROM agent_delivery_submissions submission WHERE ` + errandSubmissionIdentity + `
 AND submission.state='completed' AND submission.terminal_sequence>0 AND submission.terminal_stream_id<>'' AND submission.terminal_turn_id<>'')`

const errandTerminalAccepted = "errand_terminal_accepted"

const errandBoundWake = `(r.turn_id<>'' AND r.execution_id<>'')`
const errandSavedWake = `(r.state='completed' AND r.outcome='` + errandTerminalAccepted + `')`

// ErrandWakeAccepted is the provider acceptance predicate for the exact
// managed receipt (r), shared by wake reconciliation and history cleanup.
const ErrandWakeAccepted = "(" + errandBoundWake + " OR " + errandSavedWake + " OR " + errandTerminalEvidence + ")"

type errandPurgeCandidate struct {
	ID         string
	ErrandID   string `db:"errand_id"`
	QueuedBy   string `db:"queued_by"`
	Metadata   string `db:"metadata_json"`
	Digest     string
	Occurrence string
	Submitted  bool
}

// reconcilePurgedErrandWakes runs under the purge's session locks. The FIFO
// marker is authoritative until purge removes it. A missing row gives no proof
// that dispatch was unattempted.
func reconcilePurgedErrandWakes(ctx context.Context, tx *sqlx.Tx, identity QueueSessionIdentity, changes *metrics.WakeChanges) error {
	for _, table := range []string{"errand_returns", "managed_input_receipts"} {
		present, err := db.TableExistsContext(ctx, tx, table)
		if err != nil || !present {
			return err
		}
	}
	now := time.Now().UTC()
	scope := "e.task_id=?"
	args := []any{identity.TaskID}
	if identity.SessionID != "" {
		scope += " AND e.session_id=? AND e.incarnation_id=?"
		args = append(args, identity.SessionID, identity.SessionIncarnationID)
	}
	const receipts = " FROM errands e JOIN errand_returns o ON o.errand_id=e.id JOIN managed_input_receipts r ON " + ErrandReceiptIdentity
	bind := tx.Rebind(`UPDATE managed_input_receipts SET state='completed',outcome=?,updated_at=?
 WHERE input_id IN (SELECT r.input_id` + receipts + " WHERE " + scope +
		" AND o.state='queued' AND NOT " + errandBoundWake + " AND NOT " + errandSavedWake + " AND " + errandTerminalEvidence + ")")
	result, err := tx.ExecContext(ctx, bind, append([]any{errandTerminalAccepted, now}, args...)...)
	if err != nil {
		return fmt.Errorf("retain terminal errand acceptance: %w", err)
	}
	saved, err := result.RowsAffected()
	if err != nil {
		return err
	}
	changes.Accepted += saved
	var candidates []errandPurgeCandidate
	query := `SELECT q.id,e.id AS errand_id,q.queued_by,q.metadata_json,o.digest,o.occurrence_key AS occurrence,
 EXISTS (SELECT 1 FROM agent_delivery_submissions submission WHERE ` + errandSubmissionIdentity + `) AS submitted` + receipts + `
 JOIN queued_messages q ON q.id=r.input_id AND q.task_id=e.task_id AND q.session_id=e.session_id
 WHERE ` + scope + ` AND o.state='queued' AND r.state='accepted' AND r.turn_id='' AND r.execution_id=''`
	if err := tx.SelectContext(ctx, &candidates, tx.Rebind(query), args...); err != nil {
		return fmt.Errorf("read errand wake purge candidates: %w", err)
	}
	for _, candidate := range candidates {
		if err := candidate.reconcile(ctx, tx, now, changes); err != nil {
			return err
		}
	}
	return nil
}

func (c errandPurgeCandidate) reconcile(ctx context.Context, tx *sqlx.Tx, now time.Time, changes *metrics.WakeChanges) error {
	msg := QueuedMessage{ID: c.ID, QueuedBy: c.QueuedBy}
	if json.Unmarshal([]byte(c.Metadata), &msg.Metadata) != nil || !msg.IsErrandReturn() ||
		msg.Metadata["errand_id"] != c.ErrandID || msg.Metadata[metadataManagedInputDigest] != c.Digest ||
		msg.Metadata[metadataManagedInputOccurrenceKey] != c.Occurrence {
		return nil
	}
	marker, present := msg.Metadata[MetadataDeliveryAttempted]
	attempted, valid := marker.(bool)
	if present && !valid {
		return nil
	}
	state, outcome := ManagedInputStateCancelled, "origin_unavailable"
	if attempted || c.Submitted {
		state, outcome = ManagedInputStateUncertain, "dispatch_attempted_without_receipt"
	}
	result, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE managed_input_receipts AS r SET state=?,outcome=?,updated_at=?
 WHERE r.input_id=? AND r.state='accepted' AND r.turn_id='' AND r.execution_id='' AND EXISTS (
 SELECT 1 FROM errands e JOIN errand_returns o ON o.errand_id=e.id WHERE e.id=? AND o.state='queued'
 AND `+ErrandReceiptIdentity+`)`), state, outcome, now, c.ID, c.ErrandID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 1 {
		countRetiredWake(changes, state)
	}
	return err
}
