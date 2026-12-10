package errands_test

import (
	"context"
	"testing"

	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

// @covers AC-TASKS-ERRANDS-001.2
func TestErrandProfileInheritsPinnedRoute(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		conn := f.pool.Writer()
		conn.MustExec(`UPDATE task_sessions SET agent_profile_id='logical',execution_profile_id='concrete',route_generation=2,agent_profile_snapshot='{"id":"concrete","model":"gpt-6.1-sol"}' WHERE id='parent'`)
		conn.MustExec(`INSERT INTO dynamic_route_states(session_id,logical_profile_id,execution_profile_id,route_generation,state,updated_at) VALUES('parent','logical','concrete',2,'active',CURRENT_TIMESTAMP)`)
		qualify := func(_ context.Context, _, selector string, origin errands.Profile) (errands.Profile, error) {
			selection, err := origin.Select(selector)
			if err != nil {
				return errands.Profile{}, err
			}
			selector = selection.ID
			if selector != "concrete" && selector != "override" {
				return errands.Profile{}, errands.ErrUnavailable
			}
			return errands.Profile{ID: selector, Logical: selection.Logical, Model: "gpt-6.1-sol"}, nil
		}
		a, err := f.store.Admit(ctx, f.origin, f.brief, qualify)
		require.NoError(t, err)
		require.Equal(t, "concrete", a.Effective)
		require.Equal(t, "logical", a.Logical)
		b := f.brief
		b.RequestID, b.AgentProfile = "explicit", "override"
		explicit, err := f.store.Admit(ctx, f.origin, b, qualify)
		require.NoError(t, err)
		require.Equal(t, "override", explicit.Effective)
		b.RequestID, b.AgentProfile = "named", "logical"
		named, err := f.store.Admit(ctx, f.origin, b, qualify)
		require.NoError(t, err)
		require.Equal(t, "concrete", named.Effective)
		b.RequestID, b.AgentProfile = "fresh", "another-dynamic"
		_, err = f.store.Admit(ctx, f.origin, b, qualify)
		require.ErrorIs(t, err, errands.ErrUnavailable)
		var count int
		require.NoError(t, conn.Get(&count, "SELECT COUNT(*) FROM errands"))
		require.Equal(t, 3, count)
		require.NoError(t, conn.Get(&count, "SELECT route_generation FROM dynamic_route_states WHERE session_id='parent'"))
		require.Equal(t, 2, count)
		conn.MustExec("UPDATE task_sessions SET execution_profile_id='changed',route_generation=3 WHERE id='parent'")
		b.RequestID, b.AgentProfile = "invalid-pin", "logical"
		_, err = f.store.Admit(ctx, f.origin, b, qualify)
		require.ErrorIs(t, err, errands.ErrUnavailable)
		b.AgentProfile = ""
		_, err = f.store.Admit(ctx, f.origin, b, qualify)
		require.ErrorIs(t, err, errands.ErrUnavailable)
		require.NoError(t, conn.Get(&count, "SELECT COUNT(*) FROM errands"))
		require.Equal(t, 3, count)
		reopened, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		again, err := reopened.Admit(ctx, f.origin, f.brief, nil)
		require.NoError(t, err)
		require.True(t, again.Replayed)
		require.Equal(t, a.ID, again.ID)
		require.Equal(t, a.Effective, again.Effective)
		require.Equal(t, a.Logical, again.Logical)
		conn.MustExec("UPDATE task_sessions SET agent_profile_id='override',execution_profile_id='',agent_profile_snapshot='{}' WHERE id='parent'")
		b.RequestID, b.AgentProfile = "explicit-concrete-without-pin", "override"
		explicit, err = reopened.Admit(ctx, f.origin, b, qualify)
		require.NoError(t, err)
		require.Equal(t, "override", explicit.Logical)
		require.Equal(t, "override", explicit.Effective)
	})
}

// Pre-binding rows retain their recorded concrete profile through schema upgrade.
func TestErrandProfileUpgradeKeepsPreviousSelection(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		ctx := t.Context()
		a, _, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
		require.NoError(t, err)
		_, err = f.pool.Writer().Exec("ALTER TABLE errands DROP COLUMN logical_profile_id")
		require.NoError(t, err)
		upgraded, err := errands.NewStore(f.reopen())
		require.NoError(t, err)
		again, err := upgraded.Admit(ctx, f.origin, f.brief, nil)
		require.NoError(t, err)
		require.True(t, again.Replayed)
		require.Equal(t, a.ErrandID, again.ID)
		require.Equal(t, f.profile.ID, again.Logical)
		require.Equal(t, f.profile.ID, again.Effective)
		require.Equal(t, f.profile.Model, again.Model)
	})
}

// @covers AC-TASKS-ERRANDS-001.2
func TestErrandProfileRejectsReplayAcrossQualificationIncarnations(t *testing.T) {
	withDatabases(t, func(t *testing.T, f *fixture) {
		qualify := func(ctx context.Context, _, _ string, _ errands.Profile) (errands.Profile, error) {
			f.pool.Writer().MustExec("UPDATE task_sessions SET queue_incarnation_id='replacement' WHERE id='parent'")
			_, replay, err := f.store.Reserve(ctx, f.origin, f.brief, f.profile)
			require.NoError(t, err)
			require.False(t, replay)
			return f.profile, nil
		}
		admission, err := f.store.Admit(t.Context(), f.origin, f.brief, qualify)
		require.ErrorIs(t, err, errands.ErrConflict)
		require.Empty(t, admission.ID)
	})
}
