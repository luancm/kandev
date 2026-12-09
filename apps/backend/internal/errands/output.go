package errands

import (
	"context"

	"github.com/jmoiron/sqlx"
)

type Frame struct {
	Sequence int64  `json:"sequence"`
	Frame    string `json:"frame"`
}

type Page struct {
	Detail
	Output []Frame `json:"output"`
	Next   int64   `json:"next_cursor,omitempty"`
}

func (s *Store) Read(ctx context.Context, o Origin, id string, after int64, limit int) (Page, error) {
	var p Page
	if limit == 0 {
		limit = 20
	}
	if after < 0 || limit < 1 || limit > 50 {
		return p, ErrConflict
	}
	err := s.parent(ctx, o, id, func(tx *sqlx.Tx, r record) error {
		var err error
		p.Detail, err = r.detail()
		if err != nil {
			return err
		}
		p.Output = []Frame{}
		if err = tx.SelectContext(ctx, &p.Output, tx.Rebind("SELECT sequence,frame FROM errand_events WHERE attempt_id=? AND stream_id=? AND sequence>? ORDER BY sequence LIMIT ?"), r.ID, r.StreamID, after, limit+1); err != nil {
			return err
		}
		if len(p.Output) > limit {
			p.Output = p.Output[:limit]
			p.Next = p.Output[limit-1].Sequence
		}
		return nil
	})
	return p, err
}
