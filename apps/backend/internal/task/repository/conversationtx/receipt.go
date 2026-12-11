// Package conversationtx captures source revisions inside their owning transaction.
package conversationtx

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/kandev/kandev/internal/db/dialect"
	"github.com/kandev/kandev/internal/task/models"
)

// LockRevision serializes the source revision before its owner changes transcript rows.
func LockRevision(ctx context.Context, tx *sqlx.Tx, sessionID string) (int64, error) {
	result, err := tx.ExecContext(ctx, tx.Rebind(`
		INSERT INTO conversation_session_revisions(session_id, revision)
		SELECT ?, 0
		WHERE EXISTS (SELECT 1 FROM task_sessions WHERE id = ?)
		ON CONFLICT(session_id) DO NOTHING
	`), sessionID, sessionID)
	if err != nil {
		return 0, fmt.Errorf("ensure conversation revision: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		var exists int
		if scanErr := tx.QueryRowxContext(ctx, tx.Rebind(`SELECT 1 FROM task_sessions WHERE id = ?`), sessionID).Scan(&exists); scanErr != nil {
			if scanErr == sql.ErrNoRows {
				return 0, fmt.Errorf("task session %s not found", sessionID)
			}
			return 0, scanErr
		}
	}
	query := `SELECT revision FROM conversation_session_revisions WHERE session_id = ?`
	if dialect.IsPostgres(tx.DriverName()) {
		query += " FOR UPDATE"
	}
	var revision int64
	if err := tx.QueryRowxContext(ctx, tx.Rebind(query), sessionID).Scan(&revision); err != nil {
		return 0, fmt.Errorf("read base conversation revision: %w", err)
	}
	return revision, nil
}

// Receipt reads the final source revision after all mutation triggers have run.
func Receipt(
	ctx context.Context,
	tx *sqlx.Tx,
	sessionID string,
	base int64,
	operation models.ConversationMutationOperation,
) (*models.ConversationMutationReceipt, error) {
	var revision int64
	if err := tx.QueryRowxContext(ctx, tx.Rebind(
		`SELECT revision FROM conversation_session_revisions WHERE session_id = ?`,
	), sessionID).Scan(&revision); err != nil {
		return nil, fmt.Errorf("read committed conversation revision: %w", err)
	}
	return &models.ConversationMutationReceipt{
		SessionID:    sessionID,
		BaseRevision: base,
		Revision:     revision,
		Operations:   []models.ConversationMutationOperation{operation},
		Complete:     revision == base+1,
	}, nil
}

// MessageReceipt describes a message change using the row observed inside its transaction.
func MessageReceipt(
	ctx context.Context,
	tx *sqlx.Tx,
	receipt *models.ConversationMutationReceipt,
	base int64,
	message *models.Message,
	kind models.ConversationMutationKind,
) error {
	result := message
	if kind == models.ConversationMutationUpsert {
		read, err := ReadMessage(ctx, tx, message.ID)
		if err != nil {
			return err
		}
		result = read
	}
	operation := models.ConversationMutationOperation{
		Kind:       kind,
		Entity:     models.ConversationEntityMessage,
		ID:         message.ID,
		SessionID:  message.TaskSessionID,
		TaskID:     message.TaskID,
		AuthorType: string(message.AuthorType),
	}
	if kind == models.ConversationMutationUpsert {
		operation.Message = result
	}
	updated, err := Receipt(ctx, tx, message.TaskSessionID, base, operation)
	if err != nil {
		return err
	}
	*receipt = *updated
	return nil
}

// ReadMessage loads the persisted row for a transcript upsert.
func ReadMessage(ctx context.Context, tx *sqlx.Tx, messageID string) (*models.Message, error) {
	message := &models.Message{}
	var requestsInput int
	var messageType string
	var metadataJSON string
	err := tx.QueryRowxContext(ctx, tx.Rebind(`
		SELECT id, task_session_id, task_id, turn_id, author_type, author_id, content,
		       requests_input, type, metadata, created_at, updated_at,
		       CASE WHEN author_type = 'user' THEN prompt_seq ELSE 0 END
		FROM task_session_messages WHERE id = ?
	`), messageID).Scan(
		&message.ID, &message.TaskSessionID, &message.TaskID, &message.TurnID,
		&message.AuthorType, &message.AuthorID, &message.Content, &requestsInput,
		&messageType, &metadataJSON, &message.CreatedAt, &message.UpdatedAt,
		&message.PromptIndex,
	)
	if err != nil {
		return nil, err
	}
	message.RequestsInput = requestsInput == 1
	message.Type = models.MessageType(messageType)
	if metadataJSON != "" && metadataJSON != "{}" {
		if err := json.Unmarshal([]byte(metadataJSON), &message.Metadata); err != nil {
			return nil, fmt.Errorf("deserialize conversation message: %w", err)
		}
	}
	return message, nil
}

// InsertMessage records an append and captures its committed source row in the same transaction.
func InsertMessage(ctx context.Context, tx *sqlx.Tx, message *models.Message, metadata string) (*models.ConversationMutationReceipt, error) {
	base, err := LockRevision(ctx, tx, message.TaskSessionID)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, tx.Rebind(`INSERT INTO task_session_messages(id,task_session_id,task_id,turn_id,author_type,content,type,metadata,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`), message.ID, message.TaskSessionID, message.TaskID, message.TurnID, message.AuthorType, message.Content, message.Type, metadata, message.CreatedAt, message.UpdatedAt)
	if err != nil {
		return nil, err
	}
	receipt := new(models.ConversationMutationReceipt)
	err = MessageReceipt(ctx, tx, receipt, base, message, models.ConversationMutationUpsert)
	return receipt, err
}
