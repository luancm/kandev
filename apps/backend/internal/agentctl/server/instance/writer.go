package instance

import (
	"context"
	"crypto/subtle"
	"errors"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
)

var ErrWriterUnavailable = errors.New("protected writer allocation unavailable")

type writerProcess interface {
	WriterBoundary(string) (types.WriterBoundary, bool, error)
	ReleaseWriter(context.Context, string, types.WriterBoundary) error
}

func (inst *Instance) matchesWriter(token string) bool {
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(inst.writerToken)) == 1
}

func (inst *Instance) WriterBoundary(token string) (types.WriterBoundary, bool, error) {
	pm, ok := inst.manager.(writerProcess)
	if !ok || !inst.matchesWriter(token) {
		return types.WriterBoundary{}, false, ErrWriterUnavailable
	}
	return pm.WriterBoundary(token)
}

func (m *Manager) stopWriter(ctx context.Context, inst *Instance, token string) error {
	if !inst.matchesWriter(token) {
		return ErrWriterUnavailable
	}
	return m.stopInstance(ctx, inst.ID, inst)
}

func (m *Manager) StopWriter(ctx context.Context, id, token string, expected types.WriterBoundary) (types.WriterBoundary, error) {
	inst, ok := m.GetInstance(id)
	if !ok {
		return types.WriterBoundary{}, ErrWriterUnavailable
	}
	b, _, err := inst.WriterBoundary(token)
	if err != nil || !expected.Valid() || expected != b {
		return types.WriterBoundary{}, errors.Join(err, ErrWriterUnavailable)
	}
	if err := m.stopWriter(ctx, inst, token); err != nil {
		return types.WriterBoundary{}, err
	}
	b, stopped, err := inst.WriterBoundary(token)
	if err != nil || !stopped {
		return types.WriterBoundary{}, errors.Join(err, ErrWriterUnavailable)
	}
	return b, nil
}

func (m *Manager) ReleaseWriter(ctx context.Context, id, token string, b types.WriterBoundary) error {
	inst, ok := m.GetInstance(id)
	if !ok {
		return ErrWriterUnavailable
	}
	return m.releaseWriter(ctx, inst, token, b)
}

func (m *Manager) releaseWriter(ctx context.Context, inst *Instance, token string, b types.WriterBoundary) error {
	inst.stopMu.Lock()
	defer inst.stopMu.Unlock()
	pm, ok := inst.manager.(writerProcess)
	if !ok || !inst.matchesWriter(token) || !inst.portReleased {
		return ErrWriterUnavailable
	}
	if err := pm.ReleaseWriter(ctx, token, b); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.instances[inst.ID] == inst {
		delete(m.instances, inst.ID)
	}
	return nil
}

func (inst *Instance) HasProtectedWriter() bool { return inst.writerToken != "" }

func (inst *Instance) WriterAttempt() string { return inst.writerAttempt }

func (m *Manager) ReadStoppedJournal(ctx context.Context, id, token string, req types.WriterJournalRequest) (journal.ReplayPage, error) {
	inst, ok := m.GetInstance(id)
	if !ok {
		return journal.ReplayPage{}, ErrWriterUnavailable
	}
	inst.stopMu.Lock()
	defer inst.stopMu.Unlock()
	current, ok := m.GetInstance(id)
	if !ok || current != inst || !inst.portReleased || req.ExecutionID != id || !req.Boundary.Valid() {
		return journal.ReplayPage{}, ErrWriterUnavailable
	}
	b, stopped, err := inst.WriterBoundary(token)
	if err != nil || !stopped || b != req.Boundary {
		return journal.ReplayPage{}, ErrWriterUnavailable
	}
	reader, ok := inst.manager.(interface {
		ReadStoppedJournal(context.Context, types.WriterJournalRequest) (journal.ReplayPage, error)
	})
	if !ok {
		return journal.ReplayPage{}, ErrWriterUnavailable
	}
	return reader.ReadStoppedJournal(ctx, req)
}
