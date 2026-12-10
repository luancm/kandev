package errands_test

import (
	"context"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/orchestrator/messagequeue"
	"github.com/kandev/kandev/internal/task/models"
	"github.com/kandev/kandev/internal/task/repository/conversationtx"
	"github.com/kandev/kandev/internal/task/repository/turnsql"
	"github.com/stretchr/testify/require"
)

func TestErrandReturnConcurrentTranscriptInsert(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		if f.pool.Writer().DriverName() != "pgx" {
			t.Skip("PostgreSQL row lock ordering")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		a := settleReport(t, f, "concurrent")
		peer := f.reopen()
		peer.Writer().SetMaxOpenConns(1)
		var admissionPID int
		require.NoError(t, peer.Writer().GetContext(ctx, &admissionPID, "SELECT pg_backend_pid()"))
		repo, err := messagequeue.NewSQLiteRepository(peer.Writer(), peer.Reader())
		require.NoError(t, err)
		q := messagequeue.NewService(repo, 3, logger.Default())
		identity := messagequeue.QueueSessionIdentity{TaskID: f.origin.TaskID, SessionID: f.origin.SessionID, SessionIncarnationID: "inc-parent"}
		ordinary, err := f.pool.Writer().BeginTxx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = ordinary.Rollback() }()
		require.NoError(t, turnsql.LockSessionTurnWrites(ctx, ordinary, ordinary.DriverName(), identity.SessionID))
		_, err = conversationtx.LockRevision(ctx, ordinary, "parent")
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { _, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID); done <- err }()
		require.Eventually(t, func() bool {
			var waiting bool
			err := ordinary.GetContext(ctx, &waiting, "SELECT pg_backend_pid()=ANY(pg_blocking_pids($1))", admissionPID)
			return err == nil && waiting
		}, 3*time.Second, 10*time.Millisecond)
		now := time.Now().UTC()
		_, err = conversationtx.InsertMessage(ctx, ordinary, &models.Message{ID: "ordinary", TaskID: "task", TaskSessionID: "parent", TurnID: "origin-turn", AuthorType: models.MessageAuthorAgent, Type: models.MessageTypeMessage, Content: "ordinary output", CreatedAt: now, UpdatedAt: now}, "{}")
		require.NoError(t, err)
		require.NoError(t, ordinary.Commit())
		require.NoError(t, <-done)
		replay, err := q.AdmitErrandReturn(ctx, identity, a.ErrandID)
		require.NoError(t, err)
		require.Nil(t, replay.Conversation)
		var count int
		require.NoError(t, peer.Reader().Get(&count, "SELECT COUNT(*) FROM task_session_messages WHERE type='message'"))
		require.Equal(t, 2, count)
		require.NoError(t, peer.Reader().Get(&count, "SELECT COUNT(*) FROM queued_messages"))
		require.Equal(t, 1, count)
	})
}
