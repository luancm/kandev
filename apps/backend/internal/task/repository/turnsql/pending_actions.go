package turnsql

import (
	"fmt"
	"strings"

	"github.com/kandev/kandev/internal/db/dialect"
	"github.com/kandev/kandev/internal/task/models"
)

func PendingActionsBySession(driverName string, placeholders []string) string {
	placeholderList := strings.Join(placeholders, ",")
	statusExpr := dialect.JSONExtract(driverName, "m.metadata", "status")
	presentationExpr := dialect.JSONExtract(driverName, "m.metadata", models.PermissionPresentationMetadataKey)
	permissionOrderExpr := PendingActionMessageOrder(driverName, "m")
	// Durable turns are authoritative. A message without a matching turn is
	// malformed under the schema foreign key and must not reactivate old input.
	// Terminal sessions quarantine pending history even when best-effort expiry
	// persistence failed. Both message CTEs inherit the requested-session
	// boundary through their task_session_id and turn_id joins to current_turn.
	predicate, orderBy := CurrentTurnAuthority(driverName, "turn_row")
	return fmt.Sprintf(`
		WITH current_turn AS (
			SELECT task_session_id, id AS turn_id
			FROM (
				SELECT task_session_id,
				       id,
				       ROW_NUMBER() OVER (
				         PARTITION BY task_session_id
				         ORDER BY %s
				       ) AS rn
				FROM task_session_turns turn_row
				WHERE turn_row.task_session_id IN (%s)
				  AND %s
				  AND %s
			) ranked
			WHERE rn = 1
		),
		pending_clarifications AS (
			SELECT DISTINCT m.task_session_id, 'clarification' AS action
			FROM task_session_messages m
			JOIN current_turn current
			  ON current.task_session_id = m.task_session_id
			 AND current.turn_id = m.turn_id
			WHERE m.type = 'clarification_request'
			  AND COALESCE(%s, '') IN ('', 'pending')
		),
		latest_permissions AS (
			SELECT m.task_session_id,
			       COALESCE(%s, '') AS status,
			       COALESCE(%s, '') AS presentation,
			       ROW_NUMBER() OVER (
			         PARTITION BY m.task_session_id
			         ORDER BY m.created_at DESC, %s DESC
			       ) AS rn
			FROM task_session_messages m
			JOIN current_turn current
			  ON current.task_session_id = m.task_session_id
			 AND current.turn_id = m.turn_id
			WHERE m.type = 'permission_request'
		)
		SELECT task_session_id, action
		FROM pending_clarifications
		UNION ALL
		SELECT task_session_id, 'permission' AS action
		FROM latest_permissions
		WHERE rn = 1 AND status IN ('', 'pending')
		  AND presentation NOT IN ('automatic', 'unavailable')
	`, orderBy, placeholderList, predicate,
		NonTerminalSession("turn_row"), statusExpr, statusExpr, presentationExpr,
		permissionOrderExpr)
}

func PendingActionMessageOrder(driverName string, qualifier string) string {
	column := "id"
	if driverName == dialect.SQLite3 {
		column = "rowid"
	}
	if qualifier == "" {
		return column
	}
	return qualifier + "." + column
}

func NonTerminalSession(messageAlias string) string {
	return fmt.Sprintf(`EXISTS (
		SELECT 1
		FROM task_sessions session_row
		WHERE session_row.id = %s.task_session_id
		  AND session_row.state NOT IN ('%s', '%s', '%s')
	)`,
		messageAlias,
		models.TaskSessionStateCompleted,
		models.TaskSessionStateFailed,
		models.TaskSessionStateCancelled,
	)
}
