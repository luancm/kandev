package errands_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-007.2
func TestErrandAgentOutputByteCap(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		attempt, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		pool := f.pool.Writer()
		large, err := json.Marshal(outputEvent(attempt, 2, strings.Repeat("<aλ😀\\\n", 12000)))
		require.NoError(t, err)
		want := []string{`{"type":"session_status"}`, string(large), `{"type":"message_chunk","text":"last observation"}`}
		for i, frame := range want {
			pool.MustExec(pool.Rebind("INSERT INTO errand_events(attempt_id,stream_id,sequence,frame) VALUES(?,?,?,?)"), attempt.ID, attempt.StreamID, i+1, frame)
		}
		store, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		checkRawCursor(t, store, f.origin, attempt, want)
	})
}

func checkRawCursor(t *testing.T, store *errands.Store, origin errands.Origin, attempt errands.Attempt, want []string) {
	t.Helper()
	ctx := t.Context()
	chunks := make([]strings.Builder, len(want))
	var after int64
	var cursor string
	for range 100 {
		page, err := store.ReadPosition(ctx, origin, attempt.ErrandID, after, cursor, 2)
		require.NoError(t, err)
		encoded, err := json.Marshal(page)
		require.NoError(t, err)
		require.LessOrEqual(t, len(encoded), 64<<10)
		require.NotEmpty(t, page.Output)
		require.LessOrEqual(t, len(page.Output), 2)
		for _, chunk := range page.Output {
			require.True(t, utf8.ValidString(chunk.Frame))
			require.LessOrEqual(t, len(chunk.Frame), 16<<10)
			require.GreaterOrEqual(t, chunk.Sequence, int64(1))
			require.LessOrEqual(t, chunk.Sequence, int64(len(want)))
			sink := &chunks[chunk.Sequence-1]
			require.Equal(t, sink.Len(), chunk.Offset)
			sink.WriteString(chunk.Frame)
		}
		if page.NextChunkCursor == "" && page.Next == 0 {
			for i, expected := range want {
				require.Equal(t, len(expected), chunks[i].Len(), "reassembled byte count for frame %d", i+1)
				require.True(t, expected == chunks[i].String(), "reassembled bytes differ for frame %d", i+1)
			}
			return
		}
		if page.NextChunkCursor != "" {
			require.NotEqual(t, cursor, page.NextChunkCursor)
			other := origin
			other.SessionID = "sibling"
			_, err := store.ReadPosition(ctx, other, attempt.ErrandID, 0, page.NextChunkCursor, 2)
			require.ErrorIs(t, err, errands.ErrUnavailable)
			cursor, after = page.NextChunkCursor, 0
		} else {
			require.Greater(t, page.Next, after)
			cursor, after = "", page.Next
		}
	}
	t.Fatal("agent output cursor did not reach the end of the stream")
}
