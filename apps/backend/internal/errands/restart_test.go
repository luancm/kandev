package errands_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/kandev/kandev/internal/db"
	"github.com/kandev/kandev/internal/errands"
	"github.com/stretchr/testify/require"
)

type receiptFixture struct {
	Driver string
	Target string
	Origin errands.Origin
	Stop   errands.StopReceipt
}

func verifyReceiptAcrossProcesses(t *testing.T, f *fixture, stop errands.StopReceipt) {
	t.Helper()
	executable, err := os.Executable()
	require.NoError(t, err)
	data, err := json.Marshal(receiptFixture{Driver: f.pool.Reader().DriverName(), Target: f.target, Origin: f.origin, Stop: stop})
	require.NoError(t, err)
	for _, mode := range []string{"commit", "reopen"} {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		cmd := exec.CommandContext(ctx, executable, "-test.run=^TestErrandCancelDuringAllocation$")
		cmd.Env = append(os.Environ(), "KANDEV_TEST_ERRAND_RECEIPT_CHILD="+mode)
		cmd.Stdin = bytes.NewReader(data)
		output, err := cmd.CombinedOutput()
		cancel()
		require.NoErrorf(t, err, "%s receipt subprocess: %s", mode, output)
	}
}

func runReceiptChild(t *testing.T, mode string) {
	var f receiptFixture
	require.NoError(t, json.NewDecoder(os.Stdin).Decode(&f))
	var raw *sql.DB
	var err error
	if f.Driver == "pgx" {
		raw, err = db.OpenPostgres(f.Target, 1, 1)
	} else {
		raw, err = db.OpenSQLite(f.Target)
	}
	pool := reopenedPool(t, raw, err, f.Driver)
	store, err := errands.NewStore(pool)
	require.NoError(t, err)
	ctx := t.Context()
	if mode == "commit" {
		require.NoError(t, store.ConfirmStop(ctx, f.Stop))
		return
	}
	require.Equal(t, "reopen", mode)
	d, err := store.Get(ctx, f.Origin, f.Stop.ErrandID)
	require.NoError(t, err)
	require.Equal(t, "cancelled", d.State)
	require.Equal(t, &f.Stop, d.Stop)
	require.NoError(t, store.ConfirmStop(ctx, f.Stop))
	changed := f.Stop
	changed.Boundary.EventsInode++
	require.ErrorIs(t, store.ConfirmStop(ctx, changed), errands.ErrUnconfirmed)
}
