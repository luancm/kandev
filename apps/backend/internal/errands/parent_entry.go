package errands

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db/dialect"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/kandev/kandev/internal/task/repository/conversationtx"
)

// SetMessagePublisher installs the application transcript publisher at startup.
func (s *Store) SetMessagePublisher(publish func(context.Context, *models.ConversationMutationReceipt)) {
	s.publish = publish
}

func insertParentEntry(ctx context.Context, tx *sqlx.Tx, o Origin, id, turn, name string) (*models.ConversationMutationReceipt, error) {
	now := time.Now().UTC()
	mutation, err := conversationtx.InsertMessage(ctx, tx, &models.Message{ID: id, TaskID: o.TaskID, TaskSessionID: o.SessionID, TurnID: turn, AuthorType: models.MessageAuthorAgent, Content: name, Type: models.MessageTypeErrandRef, CreatedAt: now, UpdatedAt: now}, "{}")
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind("UPDATE tasks SET errand_count=errand_count+1 WHERE id=? AND workspace_id=?"), o.TaskID, o.WorkspaceID)
	return mutation, err
}

// Initialize the projection once for rows admitted before the parent entry existed.
func initializeParentEntries(tx *sqlx.Tx) error {
	result, err := tx.Exec(`INSERT INTO kandev_meta(key,value) VALUES('errands.parent_entry_v1','1') ON CONFLICT(key) DO NOTHING`)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil || inserted == 0 {
		return err
	}
	if _, err := tx.Exec(`UPDATE tasks SET errand_count=(SELECT COUNT(*) FROM errands e WHERE e.task_id=tasks.id AND e.workspace_id=tasks.workspace_id)
 WHERE EXISTS (SELECT 1 FROM errands e WHERE e.task_id=tasks.id AND e.workspace_id=tasks.workspace_id)`); err != nil {
		return err
	}
	name := "json_extract(e.brief, '$.name')"
	if dialect.IsPostgres(tx.DriverName()) {
		name = "(CAST(e.brief AS jsonb)->>'name')"
	}
	_, err = tx.Exec(fmt.Sprintf(`INSERT INTO task_session_messages
 (id,task_session_id,task_id,turn_id,author_type,content,type,created_at,updated_at)
 SELECT e.id,e.session_id,e.task_id,e.origin_turn_id,'agent',%s,'errand_ref',e.created_at,e.created_at
 FROM errands e JOIN task_sessions s ON s.id=e.session_id AND s.task_id=e.task_id AND s.queue_incarnation_id=e.incarnation_id
 JOIN task_session_turns turn ON turn.id=e.origin_turn_id AND turn.task_session_id=s.id AND turn.task_id=e.task_id
 ON CONFLICT(id) DO NOTHING`, name))
	return err
}
