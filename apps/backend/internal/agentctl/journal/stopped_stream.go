package journal

import (
	"context"
	"errors"
	"os"

	bolt "go.etcd.io/bbolt"
)

// StoppedStream pins the storage object and stream frontier while closing the last writer.
type StoppedStream struct {
	reader *Journal
	path   string
	file   os.FileInfo
	stream Stream
	empty  bool
}

type ReplayPage struct {
	Stream Stream  `json:"stream"`
	Events []Event `json:"events"`
}

func (j *Journal) CloseForReplay(owner Stream) (*StoppedStream, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	db, err := j.dbLocked()
	if err != nil {
		return nil, err
	}
	snapshot := &StoppedStream{path: j.config.Path, stream: owner}
	snapshot.file, err = j.file.Stat()
	if err == nil && (!snapshot.file.Mode().IsRegular() || !snapshot.sameFile()) {
		err = ErrOwnerMismatch
	}
	if err == nil {
		err = db.View(func(tx *bolt.Tx) error {
			stream, err := decodeStream(tx.Bucket(bucketStreamMeta).Get([]byte(owner.StreamID)))
			if err != nil {
				return err
			}
			if stream.StreamID == "" {
				snapshot.empty = true
				return nil
			}
			if stream.StreamID != owner.StreamID || stream.SessionID != owner.SessionID || stream.IncarnationID != owner.IncarnationID || stream.HarnessGeneration != owner.HarnessGeneration {
				return ErrOwnerMismatch
			}
			snapshot.stream = stream
			return nil
		})
	}
	if err != nil {
		return nil, err
	}
	// Move the open database under a replay-only owner. Every existing producer
	// still references j and observes a closed journal after this transfer.
	snapshot.reader = &Journal{db: db, pageSize: j.pageSize, config: j.config}
	j.db = nil
	return snapshot, nil
}

func (s *StoppedStream) Replay(ctx context.Context, after uint64) (ReplayPage, error) {
	if s == nil || after > s.stream.HighWater || after < s.stream.Acknowledged {
		return ReplayPage{}, ErrSequenceConflict
	}
	if !s.sameFile() {
		return ReplayPage{}, ErrOwnerMismatch
	}
	events, stream, err := s.reader.Replay(ctx, s.stream.StreamID, after, 1)
	if s.empty && errors.Is(err, ErrStreamNotFound) {
		return ReplayPage{Stream: s.stream}, nil
	}
	if err != nil {
		return ReplayPage{}, err
	}
	if stream != s.stream || (after < stream.HighWater && (len(events) != 1 || events[0].Sequence != after+1)) {
		return ReplayPage{}, ErrSequenceConflict
	}
	return ReplayPage{Stream: stream, Events: events}, nil
}

func (s *StoppedStream) sameFile() bool {
	file, err := os.Lstat(s.path)
	return err == nil && os.SameFile(file, s.file)
}

func (s *StoppedStream) Close() error {
	if s == nil {
		return nil
	}
	return s.reader.Close()
}
