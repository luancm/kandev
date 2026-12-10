// Package turnsql shares the durable turn authority across repository transactions.
package turnsql

import (
	"fmt"

	"github.com/kandev/kandev/internal/db/dialect"
	"github.com/kandev/kandev/internal/task/models"
)

// turnAuthorityPredicate excludes an empty successor reservation until prompt
// dispatch is attempted or published. An attempt marker or referencing message
// is durable evidence that the prompt may have been accepted before a crash, so
// that turn remains current. The orchestrator keeps its live reservation private
// from ready handling until dispatch resolution.
//
// Startup recovery removes stale empty reservations before prompt admission
// resumes. A new live unattempted reservation remains intentionally excluded
// until dispatch resolution or durable attempt evidence makes it authoritative.
func turnAuthorityPredicate(driverName, turnAlias string) string {
	pending := DispatchPending(driverName, turnAlias)
	attempted := turnDispatchAttemptedPredicate(driverName, turnAlias)
	// Positive invariant: a turn is authoritative once it is not a pure
	// reservation, or durable attempt/message evidence proves it was started.
	return fmt.Sprintf(`(
		NOT (%s)
		OR (%s)
		OR EXISTS (
			SELECT 1
			FROM task_session_messages turn_authority_message
			WHERE turn_authority_message.turn_id = %s.id
		)
	)`, pending, attempted, turnAlias)
}

// HistoryPredicate keeps live prompt reservations out of client history.
// An attempt marker is authority for crash recovery, but not publication: the
// reservation can still be rejected and rolled back without a turn event.
func HistoryPredicate(driverName, turnAlias string) string {
	pending := DispatchPending(driverName, turnAlias)
	return fmt.Sprintf(`(
		NOT (%s)
		OR EXISTS (
			SELECT 1
			FROM task_session_messages turn_history_message
			WHERE turn_history_message.turn_id = %s.id
		)
	)`, pending, turnAlias)
}

func DispatchPending(driverName, turnAlias string) string {
	return MetadataFlag(
		driverName, turnAlias, models.TurnMetaKeyPromptDispatchPending,
	)
}

func turnDispatchAttemptedPredicate(driverName, turnAlias string) string {
	return MetadataFlag(
		driverName, turnAlias, models.TurnMetaKeyPromptDispatchAttempted,
	)
}

// CurrentTurnAuthority returns the predicate and total ordering shared by current-turn
// readers. An open turn sorts first. Timestamps and the primary key break ties.
func CurrentTurnAuthority(driverName, turnAlias string) (predicate, orderBy string) {
	authority := turnAuthorityPredicate(driverName, turnAlias)
	lifecycle := LifecycleOnly(driverName, turnAlias)
	predicate = fmt.Sprintf("(%s AND NOT (%s))", authority, lifecycle)
	orderBy = fmt.Sprintf(
		"CASE WHEN %s.completed_at IS NULL THEN 0 ELSE 1 END ASC, %s.started_at DESC, %s.created_at DESC, %s.id DESC",
		turnAlias, turnAlias, turnAlias, turnAlias,
	)
	return predicate, orderBy
}

func LifecycleOnly(driverName, turnAlias string) string {
	return MetadataFlag(driverName, turnAlias, models.TurnMetaKeyLifecycleOnly)
}

func MetadataFlag(driverName, turnAlias, key string) string {
	value := dialect.JSONExtract(
		driverName,
		turnAlias+".metadata",
		key,
	)
	// Metadata normally stores JSON booleans, but older/manual rows can contain
	// equivalent string values. Normalizing to text keeps both dialects tolerant.
	return fmt.Sprintf("CAST(COALESCE(%s, '') AS TEXT) IN ('true', '1')", value)
}
