package types

import (
	"encoding/json"
	"errors"
	"strings"
)

const ErrandReportLimit = 16 * 1024

type ErrandReport struct {
	Outcome        string   `json:"outcome"`
	Summary        string   `json:"summary"`
	Evidence       []string `json:"evidence,omitempty"`
	TouchedPaths   []string `json:"touched_paths,omitempty"`
	DecisionNeeded string   `json:"decision_needed,omitempty"`
}

func (r ErrandReport) Validate() error {
	switch r.Outcome {
	case "succeeded":
		if strings.TrimSpace(strings.Join(r.Evidence, " ")) == "" {
			return errors.New("a successful report requires evidence")
		}
	case "failed":
	case "blocked":
		if strings.TrimSpace(r.DecisionNeeded) == "" {
			return errors.New("a blocked report requires a decision")
		}
	default:
		return errors.New("unsupported errand outcome")
	}
	if strings.TrimSpace(r.Summary) == "" {
		return errors.New("report summary is required")
	}
	body, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(r.Evidence) > 50 || len(r.TouchedPaths) > 50 || len(body) > ErrandReportLimit {
		return errors.New("report exceeds its limit; reference paged output for details")
	}
	return nil
}
