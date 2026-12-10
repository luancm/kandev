package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/kandev/kandev/internal/agentctl/journal"
	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/kandev/kandev/internal/agentctl/types/deliverylimits"
)

func (c *ControlClient) WriterStatus(ctx context.Context, id, token string) (types.WriterStatus, error) {
	return c.writerRequest(ctx, id, token, "status", nil)
}

func (c *ControlClient) StopWriter(ctx context.Context, id, token string, expected types.WriterBoundary) (types.WriterStatus, error) {
	return c.writerRequest(ctx, id, token, types.WriterBoundaryStop, &expected)
}

func (c *ControlClient) ReleaseWriter(ctx context.Context, id, token string, b types.WriterBoundary) error {
	_, err := c.writerRequest(ctx, id, token, "release", &b)
	return err
}

func (c *ControlClient) writerRequest(ctx context.Context, id, token, op string, b *types.WriterBoundary) (types.WriterStatus, error) {
	var out types.WriterStatus
	if id == "" || token == "" {
		return out, errors.New("protected writer requires an allocation identity")
	}
	resp, err := c.writerResponse(ctx, id, token, op, b)
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, err
	}
	return out, validateWriterStatus(out, id, token, op)
}

func (c *ControlClient) writerResponse(ctx context.Context, id, token, op string, b any) (*http.Response, error) {
	var body bytes.Buffer
	if b != nil {
		if err := json.NewEncoder(&body).Encode(b); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/instances/"+url.PathEscape(id)+"/writer/"+op, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set(types.WriterAllocationHeader, token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		if op == "status" && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusConflict) {
			return nil, fmt.Errorf("%w (HTTP %d)", types.ErrWriterIdentityUnverified, resp.StatusCode)
		}
		return nil, fmt.Errorf("protected writer %s unconfirmed (HTTP %d)", op, resp.StatusCode)
	}
	return resp, nil
}

func (c *ControlClient) ReadStoppedJournal(ctx context.Context, token string, req types.WriterJournalRequest) (journal.ReplayPage, error) {
	var page journal.ReplayPage
	resp, err := c.writerResponse(ctx, req.ExecutionID, token, types.WriterJournalReplay, req)
	if err != nil {
		return page, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := readLimitedResponseBody(resp, deliverylimits.ReplayResponseBytes)
	if err != nil {
		return page, err
	}
	err = json.Unmarshal(body, &page)
	return page, err
}

func validateWriterStatus(s types.WriterStatus, id, token, op string) error {
	if op == "release" {
		return nil
	}
	if !s.Boundary.Valid() || s.ExecutionID != id || s.AllocationToken != token {
		return types.ErrWriterIdentityUnverified
	}
	if op == types.WriterBoundaryStop && (!s.Stopped || !s.PlacementClosed || !s.StartsDrained || !s.Empty) {
		return errors.New("protected writer response lacks stop evidence")
	}
	return nil
}

// QualifyWriter requires this authenticated peer to recognize the protected
// launch contract before creating any instance on it.
func (c *ControlClient) QualifyWriter(ctx context.Context, command string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/writers/qualify", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var profile struct {
		Command          string
		Qualified        bool
		JournalOperation string `json:"journal_operation"`
		StopOperation    string `json:"stop_operation"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&profile) != nil || profile.Command != command || command == "" || !profile.Qualified || profile.StopOperation != types.WriterBoundaryStop || profile.JournalOperation != types.WriterJournalReplay {
		return errors.New("standalone peer could not qualify the protected writer")
	}
	return nil
}
