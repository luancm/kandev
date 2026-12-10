package errands_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-005.3 AC-TASKS-ERRANDS-007.3
func TestErrandUpgrade(t *testing.T) {
	for _, legacy := range []string{"raw", "projected", "projected-after-rollback", "chunked-display"} {
		t.Run(legacy, func(t *testing.T) {
			withDatabases(t, func(t *testing.T, f *fixture) {
				checkErrandUpgrade(t, f, legacy)
			})
		})
	}
}

func checkErrandUpgrade(t *testing.T, f *fixture, legacyShape string) {
	t.Helper()
	ctx := t.Context()
	active, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
	require.NoError(t, err)
	require.NoError(t, f.store.BeginAllocation(ctx, active))
	boundary := errands.Boundary{Manager: "fixture", Boot: "boot", SliceInvocation: "slice", ServiceInvocation: "service", Device: 1, DirectoryInode: 2, EventsInode: 3}
	require.NoError(t, f.store.Bind(ctx, active, boundary))
	require.NoError(t, f.store.Start(ctx, active))
	first := outputEvent(active, 1, "kept after restart")
	require.NoError(t, f.store.RecordFrame(ctx, active, first))
	large := outputEvent(active, 2, "")
	large.Type = streams.EventTypeToolUpdate
	large.ToolName = "read"
	large.ToolStatus = "completed"
	large.ToolCallContents = []streams.ToolCallContentItem{
		{Type: "content", Content: &streams.ContentBlock{Type: "text", Text: strings.Repeat("<aλ\x00\u2028", 10000)}},
		{Type: "content", Content: &streams.ContentBlock{Type: "text", Text: "last tool line"}},
	}
	large.NormalizedPayload = streams.NewGeneric("read", map[string]string{"path": "notes.txt"})
	require.NoError(t, f.store.RecordFrame(ctx, active, large))
	require.NoError(t, f.store.RecordFrame(ctx, active, large))
	normalized, err := json.MarshalIndent(large.NormalizedPayload, "", "  ")
	require.NoError(t, err)
	want := "read (completed)\n" + large.ToolCallContents[0].Content.Text + "\nlast tool line\n" + string(normalized)
	assertPagedToolOutput(t, f.store, active, want)
	_, err = f.store.Cancel(ctx, f.origin, active.ErrandID)
	require.NoError(t, err)

	pendingBrief := f.brief
	pendingBrief.RequestID = "legacy-pending-return"
	pending, _, err := f.store.Reserve(ctx, f.origin, pendingBrief, f.profile)
	require.NoError(t, err)
	_, err = f.store.Cancel(ctx, f.origin, pending.ErrandID)
	require.NoError(t, err)

	legacy := f.pool.Writer()
	firstFrame, err := json.Marshal(first)
	require.NoError(t, err)
	canonical, err := json.Marshal(large)
	require.NoError(t, err)
	prepareLegacyOutput(t, f, active, pending, want, legacyShape)
	var inputID string
	require.NoError(t, legacy.Get(&inputID, legacy.Rebind("SELECT input_id FROM errand_returns WHERE errand_id=?"), pending.ErrandID))
	legacy.MustExec("ALTER TABLE errands DROP COLUMN recovery_reason")
	legacy.MustExec(legacy.Rebind("UPDATE errands SET state='stop_unconfirmed' WHERE id=?"), active.ErrandID)
	legacy.MustExec("DELETE FROM kandev_meta WHERE key='errands.parent_entry_v1'")
	legacy.MustExec("DELETE FROM task_session_messages WHERE type='errand_ref'")
	legacy.MustExec("UPDATE tasks SET errand_count=0 WHERE id='task'")
	now := time.Now().UTC()
	legacy.MustExec(legacy.Rebind(`INSERT INTO task_session_turns
		(id,task_session_id,task_id,started_at,created_at,updated_at)
		VALUES ('ordinary-turn','sibling','task',?,?,?)`), now, now, now)
	legacy.MustExec(legacy.Rebind(`INSERT INTO task_session_messages
		(id,task_session_id,task_id,turn_id,author_type,content,type,created_at,updated_at)
		VALUES ('ordinary-message','sibling','task','ordinary-turn','user','original prompt','message',?,?)`), now, now)

	for range 2 {
		checkUpgradedErrands(t, f, active, pending, inputID, want, []string{string(firstFrame), string(canonical)})
		var frame string
		require.NoError(t, legacy.Get(&frame, legacy.Rebind("SELECT frame FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence=2"), active.ID, active.StreamID))
		require.Equal(t, string(canonical), frame)
	}
}

func prepareLegacyOutput(t *testing.T, f *fixture, active, pending errands.Attempt, display, legacyShape string) {
	t.Helper()
	legacy := f.pool.Writer()
	replay := legacyShape == "projected-after-rollback"
	if !replay {
		legacy.MustExec("DROP TABLE errand_raw_chunks")
		legacy.MustExec("DROP INDEX idx_errand_raw_backfill")
		legacy.MustExec("ALTER TABLE errand_events DROP COLUMN raw_projected")
	}
	if legacyShape == "chunked-display" {
		legacy.MustExec(legacy.Rebind(`INSERT INTO errand_events(attempt_id,stream_id,sequence,frame)
			VALUES (?,?,17,'{"type":"message_chunk","text":"last historical entry"}')`), pending.ID, pending.StreamID)
		seedHistoryDisplay(t, legacy, pending, 17, "message_chunk", "last historical entry")
		return
	}
	if !replay {
		legacy.MustExec("DROP TABLE errand_display_chunks")
	}
	projected := legacyShape != "raw"
	if projected {
		legacy.MustExec("ALTER TABLE errand_events ADD COLUMN display_kind TEXT NOT NULL DEFAULT ''")
		columnType := "BLOB"
		if legacy.DriverName() == "pgx" {
			columnType = "BYTEA"
		}
		legacy.MustExec("ALTER TABLE errand_events ADD COLUMN display_text " + columnType)
		legacy.MustExec(legacy.Rebind("UPDATE errand_events SET display_kind='tool_update', display_text=? WHERE attempt_id=? AND stream_id=? AND sequence=2"),
			[]byte(display), active.ID, active.StreamID)
	}
	legacy.MustExec(legacy.Rebind(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n<17)
		INSERT INTO errand_events(attempt_id,stream_id,sequence,frame)
		SELECT ?,?,n,'{"type":"message_chunk","text":"historical entry"}' FROM seq`), pending.ID, pending.StreamID)
	const lastFrame = "UPDATE errand_events SET frame=? WHERE attempt_id=? AND stream_id=? AND sequence=17"
	legacy.MustExec(legacy.Rebind(lastFrame), "{", pending.ID, pending.StreamID)
	_, err := errands.NewStore(f.reopen())
	require.ErrorContains(t, err, "initialize errand output")
	table, err := db.TableExists(legacy, "errand_display_chunks")
	require.NoError(t, err)
	require.Equal(t, replay, table, "a failed later frame rolls back the projection migration")
	if replay {
		var chunks int
		require.NoError(t, legacy.Get(&chunks, legacy.Rebind("SELECT count(*) FROM errand_display_chunks WHERE attempt_id=?"), active.ID))
		require.Greater(t, chunks, 2, "failed rebuild must preserve existing chunks")
	}
	column, err := db.ColumnExists(legacy, "errand_events", "display_text")
	require.NoError(t, err)
	require.Equal(t, projected, column, "the old schema survives a failed upgrade")
	legacy.MustExec(legacy.Rebind(lastFrame), `{"type":"message_chunk","text":"last historical entry"}`, pending.ID, pending.StreamID)
}

func checkUpgradedErrands(t *testing.T, f *fixture, active, pending errands.Attempt, inputID, display string, canonical []string) {
	t.Helper()
	ctx := t.Context()
	pool := f.reopen()
	store, err := errands.NewStore(pool)
	require.NoError(t, err)
	detail, err := store.Get(ctx, f.origin, active.ErrandID)
	require.NoError(t, err)
	require.Equal(t, "writer_stop_unverified", detail.RecoveryReason)
	require.Nil(t, detail.Stop)
	require.ErrorContains(t, store.FenceTaskCleanup(ctx, f.origin.TaskID), "confirmed errand writer stop")
	checkRawCursor(t, store, f.origin, active, canonical)
	assertPagedToolOutput(t, store, active, display)

	detail, err = store.Get(ctx, f.origin, pending.ErrandID)
	require.NoError(t, err)
	require.Equal(t, "pending", detail.ReturnState)
	require.NotNil(t, detail.Stop)

	reader := pool.Reader()
	var last []byte
	require.NoError(t, reader.Get(&last, reader.Rebind("SELECT data FROM errand_display_chunks WHERE attempt_id=? AND stream_id=? AND sequence=17 AND byte_offset=0"), pending.ID, pending.StreamID))
	require.Equal(t, "last historical entry", string(last))
	require.NoError(t, reader.Get(&last, reader.Rebind("SELECT data FROM errand_raw_chunks WHERE attempt_id=? AND stream_id=? AND sequence=17 AND byte_offset=0"), pending.ID, pending.StreamID))
	require.JSONEq(t, `{"type":"message_chunk","text":"last historical entry"}`, string(last))
	var storedBytes int
	require.NoError(t, reader.Get(&storedBytes, reader.Rebind("SELECT SUM(length(data)) FROM errand_display_chunks WHERE attempt_id=? AND stream_id=? AND sequence=2"), active.ID, active.StreamID))
	require.Equal(t, len(display), storedBytes)
	present, err := db.ColumnExists(reader, "errand_events", "display_text")
	require.NoError(t, err)
	require.False(t, present)
	var gotInput string
	require.NoError(t, reader.Get(&gotInput, reader.Rebind("SELECT input_id FROM errand_returns WHERE errand_id=?"), pending.ErrandID))
	require.Equal(t, inputID, gotInput)
	var sessions, anchors []string
	require.NoError(t, reader.Select(&sessions, "SELECT id FROM task_sessions ORDER BY id"))
	require.Equal(t, []string{"parent", "sibling"}, sessions)
	require.NoError(t, reader.Select(&anchors, "SELECT id FROM task_session_messages WHERE task_session_id='parent' AND type='errand_ref'"))
	require.ElementsMatch(t, []string{active.ErrandID, pending.ErrandID}, anchors)
	var count int
	require.NoError(t, reader.Get(&count, "SELECT errand_count FROM tasks WHERE id='task'"))
	require.Equal(t, 2, count)
	var prompt string
	require.NoError(t, reader.Get(&prompt, "SELECT content FROM task_session_messages WHERE id='ordinary-message' AND task_session_id='sibling'"))
	require.Equal(t, "original prompt", prompt)
}

func assertPagedToolOutput(t *testing.T, store *errands.Store, active errands.Attempt, want string) {
	t.Helper()
	scope := errands.TaskScope{WorkspaceID: "workspace", TaskID: "task"}
	const offset = len("read (completed)\n<aλ\x00\u2028")
	oldCursor := fmt.Sprintf(`{"a":%q,"s":2,"o":%d}`, active.ID, offset)
	cursor := base64.RawURLEncoding.EncodeToString([]byte(oldCursor))
	_, err := store.ReadTaskOutput(t.Context(), errands.TaskScope{WorkspaceID: "other", TaskID: "task"}, active.ErrandID, cursor, 2)
	require.ErrorIs(t, err, errands.ErrUnavailable)
	var got strings.Builder
	for pageNumber := 0; ; pageNumber++ {
		require.Less(t, pageNumber, 50)
		page, err := store.ReadTaskOutput(t.Context(), scope, active.ErrandID, cursor, 2)
		require.NoError(t, err)
		body, err := json.Marshal(page)
		require.NoError(t, err)
		require.LessOrEqual(t, len(body), 64<<10)
		require.NotEmpty(t, page.Items)
		for _, item := range page.Items {
			require.EqualValues(t, 2, item.Sequence)
			require.Equal(t, "tool_update", item.Kind)
			require.Equal(t, offset+got.Len(), item.Offset)
			require.True(t, utf8.ValidString(item.Text))
			got.WriteString(item.Text)
		}
		if page.Next == "" {
			break
		}
		require.NotEqual(t, cursor, page.Next)
		cursor = page.Next
	}
	require.Equal(t, want[offset:], got.String())
}
