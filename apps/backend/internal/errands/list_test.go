package errands_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

func TestOriginListBounds(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		for i := range 90 {
			b := f.brief
			b.RequestID = fmt.Sprint(i)
			b.Name = strings.Repeat("<", 160)
			_, _, err := f.store.Reserve(ctx, f.origin, b, f.profile)
			require.NoError(t, err)
		}
		for _, limit := range []int{-1, 201} {
			_, err := f.store.List(ctx, f.origin, "", limit)
			require.ErrorIs(t, err, errands.ErrConflict)
		}
		_, err := f.store.List(ctx, f.origin, strings.Repeat("x", 65), 1)
		require.ErrorIs(t, err, errands.ErrConflict)
		seen := map[string]bool{}
		cursor := ""
		for {
			page, err := f.store.List(ctx, f.origin, cursor, 200)
			require.NoError(t, err)
			encoded, err := json.Marshal(page)
			require.NoError(t, err)
			require.LessOrEqual(t, len(encoded), 64<<10)
			if cursor == "" {
				require.NotEmpty(t, page.Next)
			}
			for _, row := range page.Errands {
				require.False(t, seen[row.ID])
				seen[row.ID] = true
			}
			if page.Next == "" {
				break
			}
			cursor = page.Next
		}
		require.Len(t, seen, 90)
	})
}
