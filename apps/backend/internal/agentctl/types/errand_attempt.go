package types

// ErrandAttempt identifies the allocation authorized to own one worker.
type ErrandAttempt struct {
	ErrandID        string `json:"errand_id"`
	AttemptID       string `json:"attempt_id"`
	SubmissionID    string `json:"submission_id"`
	AllocationToken string `json:"allocation_token"`
}

func (a ErrandAttempt) Valid() bool {
	return a.AllocationToken != "" && a.SubmissionID != "" && a.ErrandID != "" && a.AttemptID != ""
}
