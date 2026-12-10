package errands_test

import (
	"expvar"
	"testing"

	"github.com/stretchr/testify/require"
)

// checkOutcome captures the process counter before exercising a store operation.
func checkOutcome(t *testing.T, metric, outcome string, delta int64) func() {
	t.Helper()
	read := func() int64 {
		v := expvar.Get(metric)
		require.NotNil(t, v, metric)
		if outcome == "" {
			return v.(*expvar.Int).Value()
		}
		entry := v.(*expvar.Map).Get(outcome)
		if entry == nil {
			return 0
		}
		return entry.(*expvar.Int).Value()
	}
	before := read()
	return func() {
		t.Helper()
		require.Equal(t, delta, read()-before, "%s/%s", metric, outcome)
		allowed := map[string][]string{
			"errand_start_total":  {"start", "replay", "conflict"},
			"errand_stop_total":   {"proof", "unconfirmed"},
			"errand_return_total": {"pending", "queued", "accepted", "unavailable", "uncertain"},
		}
		if labels, ok := allowed[metric]; ok {
			expvar.Get(metric).(*expvar.Map).Do(func(kv expvar.KeyValue) { require.Contains(t, labels, kv.Key) })
		}
	}
}
