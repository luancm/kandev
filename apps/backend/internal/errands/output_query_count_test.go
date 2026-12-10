//go:build sqlite_trace

package errands_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-007.2
func TestErrandOutputQueryCount(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		writer := f.pool.Writer()
		writer.MustExec(writer.Rebind(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<201)
			INSERT INTO errand_events(attempt_id,stream_id,sequence,frame)
			SELECT ?,?,n,'{"type":"message_chunk","text":"output"}' FROM seq`), active.ID, active.StreamID)
		for i := 1; i <= 201; i++ {
			seedHistoryDisplay(t, writer, active, i, "message_chunk", "output")
		}
		var statements []string
		reader := traceOutputQueries(t, f, &statements)
		store, err := errands.NewStore(db.NewPool(writer, reader))
		require.NoError(t, err)
		// Reads can see the authorized WAL/MVCC snapshot while ordinary writes own the task.
		tx, err := writer.BeginTxx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET title=title WHERE id='task'")
		require.NoError(t, err)
		scope := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
		for _, limit := range []int{50, 200} {
			statements = nil
			page, err := store.ReadTaskOutput(ctx, scope, active.ErrandID, "", limit)
			require.NoError(t, err)
			require.Len(t, page.Items, limit)
			require.NotEmpty(t, page.Next)
			require.NotEmpty(t, statements)
			require.LessOrEqual(t, len(statements), 3, "task output SQL statements at limit %d", limit)
			t.Logf("task limit=%d output_statements=%d", limit, len(statements))

			statements = nil
			raw, err := store.Read(ctx, f.origin, active.ErrandID, 0, limit)
			require.NoError(t, err)
			require.Len(t, raw.Output, limit)
			require.EqualValues(t, limit, raw.Next)
			require.NotEmpty(t, statements)
			require.LessOrEqual(t, len(statements), 3, "agent output SQL statements at limit %d", limit)
			t.Logf("agent limit=%d output_statements=%d", limit, len(statements))
		}
	})
}

func traceOutputQueries(t *testing.T, f *fixture, statements *[]string) *sqlx.DB {
	t.Helper()
	record := func(query string) {
		if strings.Contains(query, "errand_events") || strings.Contains(query, "errand_display_chunks") || strings.Contains(query, "errand_raw_chunks") {
			*statements = append(*statements, query)
		}
	}
	if f.pool.Reader().DriverName() == "pgx" {
		config, err := pgx.ParseConfig(f.target)
		require.NoError(t, err)
		config.Tracer = outputQueryTracer{record}
		pool := stdlib.OpenDB(*config)
		t.Cleanup(func() { _ = pool.Close() })
		return sqlx.NewDb(pool, "pgx")
	}
	rawDB, err := db.OpenSQLiteReader(f.target)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rawDB.Close() })
	reader := sqlx.NewDb(rawDB, "sqlite3")
	reader.SetMaxOpenConns(1)
	conn, err := reader.Conn(t.Context())
	require.NoError(t, err)
	require.NoError(t, conn.Raw(func(raw any) error {
		return raw.(*sqlite3.SQLiteConn).SetTrace(&sqlite3.TraceConfig{
			EventMask: sqlite3.TraceStmt,
			Callback:  func(info sqlite3.TraceInfo) int { record(info.StmtOrTrigger); return 0 },
		})
	}))
	require.NoError(t, conn.Close())
	return reader
}

type outputQueryTracer struct{ record func(string) }

func (t outputQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	t.record(data.SQL)
	return ctx
}

func (outputQueryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
