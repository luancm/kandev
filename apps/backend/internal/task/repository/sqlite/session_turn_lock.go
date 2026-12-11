package sqlite

import (
	"context"

	"github.com/kandev/kandev/internal/task/repository/turnsql"
)

const sessionTurnLockNamespace = turnsql.SessionTurnLockNamespace

func lockSessionTurnWrites(ctx context.Context, tx taskSessionExecutor, driverName string, sessionIDs ...string) error {
	return turnsql.LockSessionTurnWrites(ctx, tx, driverName, sessionIDs...)
}
