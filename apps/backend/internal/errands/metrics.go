package errands

import (
	"expvar"

	"github.com/kandev/kandev/internal/errands/metrics"
)

var starts = expvar.NewMap("errand_start_total")
var stops = expvar.NewMap("errand_stop_total")

func countReservation(replay bool) {
	if replay {
		starts.Add("replay", 1)
		return
	}
	starts.Add("start", 1)
}

type stopChanges struct{ proof, unconfirmed int64 }

func (s *stopChanges) publish() {
	if s.proof > 0 {
		stops.Add("proof", s.proof)
		metrics.Pending(s.proof)
	}
	if s.unconfirmed > 0 {
		stops.Add("unconfirmed", s.unconfirmed)
	}
}

func (s *stopChanges) transition(from, to string) {
	if from != to && to == stateStopUnconfirmed {
		s.unconfirmed++
	}
}
