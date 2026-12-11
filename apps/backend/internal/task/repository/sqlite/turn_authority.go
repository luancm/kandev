package sqlite

import "github.com/kandev/kandev/internal/task/repository/turnsql"

func turnDispatchPendingPredicate(driverName, turnAlias string) string {
	return turnsql.DispatchPending(driverName, turnAlias)
}

func turnHistoryPredicate(driverName, turnAlias string) string {
	return turnsql.HistoryPredicate(driverName, turnAlias)
}

func turnLifecycleOnlyPredicate(driverName, turnAlias string) string {
	return turnsql.LifecycleOnly(driverName, turnAlias)
}

func turnMetadataFlagPredicate(driverName, turnAlias, key string) string {
	return turnsql.MetadataFlag(driverName, turnAlias, key)
}

func currentTurnAuthority(driverName, turnAlias string) (string, string) {
	return turnsql.CurrentTurnAuthority(driverName, turnAlias)
}
