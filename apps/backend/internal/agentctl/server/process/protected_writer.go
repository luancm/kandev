package process

import (
	"context"
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/kandev/kandev/internal/agentctl/acpcompat"
	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/server/adapter"
	"github.com/kandev/kandev/internal/agentctl/server/workerdomain"
	"github.com/kandev/kandev/internal/agentctl/types"
)

// startMu protects the command, pinned identity and evidence until release.
type protectedWriter struct {
	launch   workerdomain.Launch
	identity types.WriterBoundary
	stopped  bool
}

func (m *Manager) startProtectedWriter(ctx context.Context) (uint64, error) {
	p, err := m.protectedProfile()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	l, err := workerdomain.PrepareCodex(ctx, p)
	if err != nil {
		return 0, err
	}
	m.writer.launch = l
	m.cmd, err = l.Command()
	if err != nil {
		return 0, err
	}
	setAgentProcGroup(m.cmd)
	generation, err := m.startManagedProcess()
	if err != nil {
		return 0, err
	}
	m.writer.identity, err = l.Bind(ctx)
	return generation, err
}

func (m *Manager) stopProtectedWriter(ctx context.Context) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	w := &m.writer
	if w.launch == nil {
		return nil
	}
	if err := w.launch.Stop(ctx, w.identity); err != nil {
		return err
	}
	w.stopped = true
	return nil
}

// WriterBoundary checks the allocation credential before disclosing evidence.
func (m *Manager) WriterBoundary(token string) (types.WriterBoundary, bool, error) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(m.cfg.WriterAllocationToken)) != 1 || !m.writer.identity.Valid() {
		return types.WriterBoundary{}, false, errors.New("protected writer identity unavailable")
	}
	return m.writer.identity, m.writer.stopped, nil
}

func (m *Manager) ReleaseWriter(ctx context.Context, token string, want types.WriterBoundary) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	w := &m.writer
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(m.cfg.WriterAllocationToken)) != 1 || w.launch == nil || !w.stopped || w.identity != want {
		return errors.New("protected writer release is unconfirmed")
	}
	if err := w.launch.Release(ctx); err != nil {
		return err
	}
	m.deliveryJournalMu.Lock()
	defer m.deliveryJournalMu.Unlock()
	return m.stoppedJournal.Close()
}

func (m *Manager) protectedProfile() (workerdomain.CodexProfile, error) {
	c := m.cfg
	if m.writer.launch != nil || !c.QualifiedCodexReceiver() {
		return workerdomain.CodexProfile{}, workerdomain.ErrProfile
	}
	home := acpcompat.EnvValue(c.AgentEnv, "CODEX_HOME")
	if home == "" {
		userHome := acpcompat.EnvValue(c.AgentEnv, "HOME")
		if userHome == "" {
			var err error
			userHome, err = os.UserHomeDir()
			if err != nil {
				return workerdomain.CodexProfile{}, err
			}
		}
		home = filepath.Join(userHome, ".codex")
	}
	p := workerdomain.CodexProfile{Command: c.AgentArgs, Checkout: c.WorkDir, CredentialHome: home}
	if c.ErrandAttempt != nil {
		report, err := c.ErrandReportServer()
		if err != nil {
			return workerdomain.CodexProfile{}, err
		}
		p.ReportURL = report.URL
	}
	return p, nil
}

// A pending provider interaction belongs to the worker allocation. Closing
// admission cancels its response and drains the handler before writer teardown.
func (m *Manager) handleErrandPermissionRequest(ctx context.Context, req *adapter.PermissionRequest) (*adapter.PermissionResponse, error) {
	ctx, release, err := m.BeginOwnedOperation(ctx)
	if err != nil {
		return &adapter.PermissionResponse{Cancelled: true}, nil
	}
	defer release()
	return m.handlePermissionRequest(ctx, req)
}

func (m *Manager) ReadStoppedJournal(ctx context.Context, req types.WriterJournalRequest) (journal.ReplayPage, error) {
	cfg := m.cfg
	a := cfg.ErrandAttempt
	if a == nil || req.ExecutionID != cfg.InstanceID || req.SessionID != cfg.SessionID || req.AttemptID != a.AttemptID || req.AttemptID != cfg.DeliveryIncarnationID || req.StreamID != cfg.DeliveryStreamID || req.HarnessGeneration != cfg.DeliveryHarnessGeneration || req.SubmissionID != a.SubmissionID {
		return journal.ReplayPage{}, journal.ErrOwnerMismatch
	}
	m.deliveryJournalMu.RLock()
	snapshot := m.stoppedJournal
	m.deliveryJournalMu.RUnlock()
	return snapshot.Replay(ctx, req.After)
}

func (m *Manager) closeStoppedErrandJournal(ctx context.Context) error {
	m.errandDrain.Do(func() {
		m.errandDrained = make(chan struct{})
		go func() { m.wg.Wait(); close(m.errandDrained) }()
	})
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-m.errandDrained:
	}
	_, stopped, err := m.WriterBoundary(m.cfg.WriterAllocationToken)
	return m.finishDeliveryJournal(err == nil && stopped)
}
