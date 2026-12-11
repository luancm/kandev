// Package metrics publishes bounded errand outcome counters.
package metrics

import "expvar"

var returns = expvar.NewMap("errand_return_total")
var gaps = expvar.NewInt("errand_projection_gaps_total")

func ProjectionGap()  { gaps.Add(1) }
func Pending(n int64) { returns.Add("pending", n) }
func Queued()         { returns.Add("queued", 1) }

// WakeChanges collects receipt transitions until their owning transaction commits.
type WakeChanges struct{ Accepted, Unavailable, Uncertain int64 }

func (w WakeChanges) Publish() {
	if w.Accepted > 0 {
		returns.Add("accepted", w.Accepted)
	}
	if w.Unavailable > 0 {
		returns.Add("unavailable", w.Unavailable)
	}
	if w.Uncertain > 0 {
		returns.Add("uncertain", w.Uncertain)
	}
}
