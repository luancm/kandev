package errands_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/testutil"
	"github.com/stretchr/testify/require"
)

const outputSelect = `SELECT sequence FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>=? ORDER BY sequence LIMIT ?`

func historyFixture(t testing.TB, f *fixture, completed int) (errands.Attempt, []string) {
	t.Helper()
	ctx := t.Context()
	active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
	require.NoError(t, err)
	pool := f.pool.Writer()
	tx, err := pool.BeginTxx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	const series = `WITH RECURSIVE seq(n) AS (SELECT 1 WHERE ?>0 UNION ALL SELECT n+1 FROM seq WHERE n<?) `
	seed := func(query string, count int, args ...any) {
		t.Helper()
		_, err := tx.ExecContext(ctx, tx.Rebind(series+query), append([]any{count, count}, args...)...)
		require.NoError(t, err)
	}
	seed(`INSERT INTO errands(id,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,request_id,fingerprint,brief,profile_id,model,state,created_at)
		SELECT 'done-'||n,workspace_id,task_id,session_id,incarnation_id,origin_turn_id,'done-'||n,fingerprint,brief,profile_id,model,'succeeded',created_at
		FROM seq CROSS JOIN errands WHERE id=?`, completed, active.ErrandID)
	seed(`INSERT INTO errand_attempts(id,errand_id,token,phase,environment_id,owner_id,generation,workspace_path,selection,execution_id,submission_id,stream_id)
		SELECT 'attempt-'||n,'done-'||n,'token-'||n,'settled',environment_id,owner_id,generation,workspace_path,selection,'execution-'||n,'submission-'||n,'stream-'||n
		FROM seq CROSS JOIN errand_attempts WHERE id=?`, completed, active.ID)
	const frame = `{"type":"message_chunk","text":"bounded worker output"}`
	seed("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) SELECT 'attempt-'||n,'stream-'||n,1,? FROM seq", completed, frame)
	seed("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) SELECT ?,?,n,? FROM seq", 10000, active.ID, active.StreamID, frame)
	const insert = `INSERT INTO errand_display_chunks(attempt_id,stream_id,sequence,byte_offset,kind,total_bytes,data) `
	value := []byte("bounded worker output")
	seed(insert+`SELECT 'attempt-'||n,'stream-'||n,1,0,'message_chunk',?,? FROM seq`, completed, len(value), value)
	seed(insert+`SELECT ?,?,n,0,'message_chunk',?,? FROM seq`, 10000, active.ID, active.StreamID, len(value), value)
	require.NoError(t, tx.Commit())
	_, err = pool.ExecContext(ctx, "ANALYZE errand_events")
	require.NoError(t, err)
	ids := []string{active.ErrandID}
	for i := 1; i <= min(completed, 19); i++ {
		ids = append(ids, fmt.Sprintf("done-%d", i))
	}
	return active, ids
}

// @covers AC-TASKS-ERRANDS-007.2
func TestErrandBoundedReads(t *testing.T) {
	for _, driver := range []string{"sqlite3", "pgx"} {
		for _, completed := range []int{0, 1000, 10000} {
			t.Run(fmt.Sprintf("%s/%d", driver, completed), func(t *testing.T) {
				f := newFixture(t, isolatedHistoryDB(t, driver))
				active, ids := historyFixture(t, f, completed)
				checkBoundedHistory(t, f, active, ids)
				checkHistoryByteBoundary(t, f, active)
			})
		}
	}
}

func checkHistoryByteBoundary(t *testing.T, f *fixture, active errands.Attempt) {
	t.Helper()
	scope := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
	value := strings.Repeat("<aλ", 10000)
	large, err := json.Marshal(map[string]string{"type": "message_chunk", "text": value})
	require.NoError(t, err)
	require.Len(t, large, 90034)
	writer := f.pool.Writer()
	const update = "UPDATE errand_events SET frame=? WHERE attempt_id=? AND stream_id=? AND sequence=?"
	writer.MustExec(writer.Rebind(update), string(large), active.ID, active.StreamID, 2)
	const deleteDisplay = "DELETE FROM errand_display_chunks WHERE attempt_id=? AND stream_id=? AND sequence=?"
	writer.MustExec(writer.Rebind(deleteDisplay), active.ID, active.StreamID, 2)
	seedHistoryDisplay(t, writer, active, 2, "message_chunk", value)
	first, err := f.store.ReadTaskOutput(t.Context(), scope, active.ErrandID, "", 1)
	require.NoError(t, err)
	require.Len(t, first.Items, 1)
	require.EqualValues(t, 1, first.Items[0].Sequence)
	require.NotEmpty(t, first.Next)
	oversizedCursor := first.Next
	for _, limit := range []int{50, 200} {
		page, err := f.store.ReadTaskOutput(t.Context(), scope, active.ErrandID, oversizedCursor, limit)
		require.NoError(t, err)
		body, err := json.Marshal(page)
		require.NoError(t, err)
		require.Less(t, len(page.Items), limit, "fixture should reach the byte boundary first")
		require.LessOrEqual(t, len(body), 64<<10)
		require.NotEmpty(t, page.Next)
		next, err := f.store.ReadTaskOutput(t.Context(), scope, active.ErrandID, page.Next, limit)
		require.NoError(t, err)
		require.NotEmpty(t, next.Items)
		last := page.Items[len(page.Items)-1]
		require.Equal(t, last.Sequence, next.Items[0].Sequence)
		require.Equal(t, last.Offset+len(last.Text), next.Items[0].Offset)
		t.Logf("byte_boundary_limit=%d output_rows=%d output_bytes=%d", limit, len(page.Items), len(body))
	}
}

func checkBoundedHistory(t *testing.T, f *fixture, active errands.Attempt, ids []string) {
	t.Helper()
	s := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
	start := time.Now()
	summaries, err := f.store.ReadTaskSummaries(t.Context(), s, ids)
	require.NoError(t, err)
	body, err := json.Marshal(summaries)
	require.NoError(t, err)
	require.Len(t, summaries, len(ids))
	require.LessOrEqual(t, len(body), 64<<10)
	t.Logf("parent_rows=%d parent_bytes=%d server_duration=%s", len(summaries), len(body), time.Since(start))

	for _, limit := range []int{50, 200} {
		start := time.Now()
		page, err := f.store.ReadTaskOutput(t.Context(), s, active.ErrandID, "", limit)
		require.NoError(t, err)
		body, err := json.Marshal(page)
		require.NoError(t, err)
		require.Len(t, page.Items, limit)
		require.LessOrEqual(t, len(body), 64<<10)
		duration := time.Since(start)
		next, err := f.store.ReadTaskOutput(t.Context(), s, active.ErrandID, page.Next, limit)
		require.NoError(t, err)
		require.NotEmpty(t, next.Items)
		require.EqualValues(t, limit+1, next.Items[0].Sequence)
		t.Logf("limit=%d output_rows=%d output_bytes=%d server_duration=%s", limit, len(page.Items), len(body), duration)
		explainHistory(t, f.pool.Reader(), active, limit)
	}
}

// @covers AC-TASKS-ERRANDS-007.2
func TestErrandSparseOutputAdvancesWithinPageLimit(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		writer := f.pool.Writer()
		seed := writer.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)")
		control, err := json.Marshal(map[string]string{"type": "session_status", "text": strings.Repeat("<aλ", 10000)})
		require.NoError(t, err)
		for i := 1; i < 4; i++ {
			writer.MustExec(seed, active.ID, active.StreamID, i, string(control))
		}
		writer.MustExec(seed, active.ID, active.StreamID, 4, `{"type":"message_chunk","text":"visible after control frames"}`)
		seedHistoryDisplay(t, writer, active, 4, "message_chunk", "visible after control frames")
		scope := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
		var cursor string
		for range 3 {
			page, err := f.store.ReadTaskOutput(ctx, scope, active.ErrandID, cursor, 1)
			require.NoError(t, err)
			require.Empty(t, page.Items)
			require.NotEmpty(t, page.Next)
			require.NotEqual(t, cursor, page.Next)
			cursor = page.Next
		}
		page, err := f.store.ReadTaskOutput(ctx, scope, active.ErrandID, cursor, 1)
		require.NoError(t, err)
		require.Equal(t, []errands.OutputItem{{Sequence: 4, Kind: "message_chunk", Text: "visible after control frames"}}, page.Items)
		require.Empty(t, page.Next)
	})
}

// @covers AC-TASKS-ERRANDS-007.2
func TestErrandMixedOutputAdvancesWithinPageLimit(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		writer := f.pool.Writer()
		seed := writer.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)")
		const escapedText = "<\x00λ\u2028"
		visible, err := json.Marshal(map[string]string{"type": "message_chunk", "text": escapedText})
		require.NoError(t, err)
		hidden, err := json.Marshal(map[string]string{"type": "session_status", "text": strings.Repeat("<aλ", 10000)})
		require.NoError(t, err)
		for i := 1; i <= 6; i += 2 {
			writer.MustExec(seed, active.ID, active.StreamID, i, string(visible))
			seedHistoryDisplay(t, writer, active, i, "message_chunk", escapedText)
			writer.MustExec(seed, active.ID, active.StreamID, i+1, string(hidden))
		}

		scope := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
		reader := f.pool.Reader()
		const limit = 2
		var cursor string
		for i := int64(1); i <= 5; i += limit {
			var keys []int64
			require.NoError(t, reader.Select(&keys, reader.Rebind(outputSelect), active.ID, active.StreamID, i, limit+1))
			expected := []int64{i, i + 1}
			if i < 5 {
				expected = append(expected, i+2)
			}
			require.Equal(t, expected, keys)

			page, err := f.store.ReadTaskOutput(ctx, scope, active.ErrandID, cursor, limit)
			require.NoError(t, err)
			require.Equal(t, []errands.OutputItem{{Sequence: i, Kind: "message_chunk", Text: escapedText}}, page.Items)
			body, err := json.Marshal(page)
			require.NoError(t, err)
			require.LessOrEqual(t, len(body), 64<<10)
			require.Contains(t, string(body), "\\u003c\\u0000λ\\u2028")
			if i < 5 {
				require.NotEmpty(t, page.Next)
				require.NotEqual(t, cursor, page.Next)
			} else {
				require.Empty(t, page.Next)
			}
			t.Logf("page_start=%d key_rows=%d visible_items=%d json_bytes=%d", i, len(keys), len(page.Items), len(body))
			cursor = page.Next
		}
	})
}

func seedHistoryDisplay(t *testing.T, writer *sqlx.DB, a errands.Attempt, seq int, kind, value string) {
	t.Helper()
	const chunkSize = 8192
	query := writer.Rebind(`INSERT INTO errand_display_chunks(attempt_id,stream_id,sequence,byte_offset,kind,total_bytes,data)
 VALUES(?,?,?,?,?,?,?)`)
	for offset := 0; offset <= len(value); offset += chunkSize {
		writer.MustExec(query, a.ID, a.StreamID, seq, offset, kind, len(value), []byte(value[offset:min(len(value), offset+chunkSize)]))
	}
}

func explainHistory(t *testing.T, reader *sqlx.DB, active errands.Attempt, limit int) {
	t.Helper()
	args := []any{active.ID, active.StreamID, limit + 1, limit + 1}
	if reader.DriverName() != "sqlite3" {
		var lines []string
		require.NoError(t, reader.Select(&lines, reader.Rebind("EXPLAIN (ANALYZE, BUFFERS) "+outputSelect), args...))
		plan := strings.Join(lines, "\n")
		require.Contains(t, plan, "using errand_events_pkey")
		t.Logf("PostgreSQL SQL-only keyset plan (%d-row request):\n%s", limit, plan)
		return
	}
	var id, parent, unused int
	var detail string
	require.NoError(t, reader.QueryRow("EXPLAIN QUERY PLAN "+outputSelect, args...).Scan(&id, &parent, &unused, &detail))
	require.Contains(t, detail, "SEARCH errand_events USING COVERING INDEX")
	require.Contains(t, detail, "sequence>?")
	t.Logf("SQLite SQL-only keyset plan (%d-row request): %s", limit, detail)
}

func BenchmarkErrandHistory(b *testing.B) {
	for _, completed := range []int{0, 1000, 10000} {
		b.Run(fmt.Sprint(completed), func(b *testing.B) {
			f := newFixture(b, isolatedHistoryDB(b, "sqlite3"))
			active, ids := historyFixture(b, f, completed)
			scope := errands.TaskScope{WorkspaceID: f.origin.WorkspaceID, TaskID: f.origin.TaskID}
			for _, limit := range []int{50, 200} {
				b.Run(fmt.Sprint(limit), func(b *testing.B) {
					for b.Loop() {
						_, err := f.store.ReadTaskSummaries(b.Context(), scope, ids)
						require.NoError(b, err)
						_, err = f.store.ReadTaskOutput(b.Context(), scope, active.ErrandID, "", limit)
						require.NoError(b, err)
					}
				})
			}
		})
	}
}

func isolatedHistoryDB(t testing.TB, driver string) *sqlx.DB {
	t.Helper()
	if driver != "sqlite3" {
		dsn := os.Getenv("KANDEV_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("requires disposable PostgreSQL")
		}
		return testutil.OpenIsolatedPostgres(t, dsn)
	}
	raw, err := db.OpenSQLite(filepath.Join(t.TempDir(), "history.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, raw.Close()) })
	return sqlx.NewDb(raw, "sqlite3")
}
