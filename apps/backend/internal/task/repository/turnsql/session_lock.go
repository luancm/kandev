package turnsql

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/kandev/kandev/internal/db/dialect"
)

const SessionTurnLockNamespace = "task-session-turn:"

// LockSessionTurnWrites serializes current-turn decisions with successor-turn
// creation on PostgreSQL. The lock must be acquired in its own statement so a
// following READ COMMITTED statement observes commits made by the prior owner.
// All message types participate intentionally: any durable successor-turn
// message is acceptance evidence during reserved-prompt recovery, including
// ordinary agent output and tool results, not only clarification messages.
func LockSessionTurnWrites(
	ctx context.Context,
	tx interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	},
	driverName string,
	sessionIDs ...string,
) error {
	if !dialect.IsPostgres(driverName) {
		// SQLite's database-level single-writer lock already serializes these writes.
		return nil
	}
	unique := make(map[string]struct{}, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		if sessionID != "" {
			unique[sessionID] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(unique))
	for sessionID := range unique {
		ordered = append(ordered, sessionID)
	}
	sort.Strings(ordered)
	for _, sessionID := range ordered {
		if _, err := tx.ExecContext(
			ctx,
			`SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`,
			SessionTurnLockNamespace+sessionID,
		); err != nil {
			return fmt.Errorf("lock turn writes for session %q: %w", sessionID, err)
		}
	}
	return nil
}
