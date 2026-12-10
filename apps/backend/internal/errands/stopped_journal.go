package errands

import (
	"context"
	"encoding/json"
	"math"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types/streams"
	"github.com/kandev/kandev/internal/errands/metrics"
)

func (s *Store) projectStoppedJournal(ctx context.Context, control WriterControl, a Attempt, b Boundary) (uint64, error) {
	cursor, err := s.FrameCursor(ctx, a)
	if err != nil {
		return 0, err
	}
	var frontier uint64
	for first := true; ; first = false {
		page, err := control.ReadStoppedJournal(ctx, a, b, cursor)
		if err != nil {
			return 0, err
		}
		stream := page.Stream
		if !validStoppedStream(a, stream, cursor) {
			return 0, ErrUnconfirmed
		}
		if first {
			frontier = stream.HighWater
		} else if frontier != stream.HighWater {
			return 0, ErrUnconfirmed
		}
		if cursor == frontier && len(page.Events) == 0 {
			return frontier, nil
		}
		event, err := nextStoppedFrame(page, cursor, frontier)
		if err != nil {
			return 0, err
		}
		if err := s.projectStoppedFrame(ctx, a, stream, event); err != nil {
			return 0, err
		}
		cursor = event.Sequence
		if cursor == frontier {
			return frontier, nil
		}
	}
}

func nextStoppedFrame(page journal.ReplayPage, cursor, frontier uint64) (journal.Event, error) {
	if len(page.Events) != 1 {
		if len(page.Events) == 0 && cursor < frontier {
			metrics.ProjectionGap()
		}
		return journal.Event{}, ErrUnconfirmed
	}
	event := page.Events[0]
	if event.Sequence > cursor+1 {
		metrics.ProjectionGap()
	}
	if event.Sequence != cursor+1 || event.Sequence > frontier {
		return journal.Event{}, ErrUnconfirmed
	}
	return event, nil
}

func validStoppedStream(a Attempt, stream journal.Stream, cursor uint64) bool {
	if stream.StreamID != a.StreamID || stream.SessionID != "errand:"+a.ErrandID+":"+a.ID || stream.IncarnationID != a.ID || stream.HarnessGeneration != 1 {
		return false
	}
	if stream.FirstRetained > cursor+1 {
		metrics.ProjectionGap()
		return false
	}
	return stream.HighWater <= math.MaxInt64 && cursor <= stream.HighWater && stream.Acknowledged <= cursor
}

func (s *Store) projectStoppedFrame(ctx context.Context, a Attempt, stream journal.Stream, entry journal.Event) error {
	if entry.SessionID != stream.SessionID || entry.StreamID != stream.StreamID || entry.IncarnationID != stream.IncarnationID || entry.HarnessGeneration != stream.HarnessGeneration {
		return ErrUnconfirmed
	}
	var frame streams.AgentEvent
	if err := json.Unmarshal(entry.Payload, &frame); err != nil {
		return err
	}
	if entry.Type == "" || (frame.Type != "" && frame.Type != entry.Type) {
		return ErrUnconfirmed
	}
	frame.Type = entry.Type
	frame.DeliveryStreamID = entry.StreamID
	frame.DeliveryIncarnationID = entry.IncarnationID
	frame.DeliveryHarnessGeneration = entry.HarnessGeneration
	frame.DeliverySequence = entry.Sequence
	frame.DeliverySubmissionID = entry.SubmissionID
	return s.RecordFrame(ctx, a, frame)
}
