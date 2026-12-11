package types

import "errors"

var ErrWriterIdentityUnverified = errors.New("protected writer identity is unverified")

// WriterBoundary identifies a manager-held Linux service and retained slice.
type WriterBoundary struct {
	Manager, Boot, SliceInvocation, ServiceInvocation string
	Device, DirectoryInode, EventsInode               uint64
}

func (b WriterBoundary) Valid() bool {
	return b.Manager != "" && b.Boot != "" && b.SliceInvocation != "" && b.ServiceInvocation != "" && b.Device != 0 && b.DirectoryInode != 0 && b.EventsInode != 0
}

const WriterBoundaryStop = "stop-boundary"

const WriterAllocationHeader = "X-Kandev-Writer-Allocation"

type WriterStatus struct {
	ExecutionID     string         `json:"execution_id"`
	AllocationToken string         `json:"allocation_token"`
	AttemptID       string         `json:"attempt_id,omitempty"`
	PlacementClosed bool           `json:"placement_closed"`
	StartsDrained   bool           `json:"starts_drained"`
	Empty           bool           `json:"empty"`
	Boundary        WriterBoundary `json:"boundary"`
	Stopped         bool           `json:"stopped"`
}

const WriterJournalReplay = "stopped-journal"

type WriterJournalRequest struct {
	ExecutionID       string         `json:"execution_id"`
	SessionID         string         `json:"session_id"`
	AttemptID         string         `json:"attempt_id"`
	SubmissionID      string         `json:"submission_id"`
	StreamID          string         `json:"stream_id"`
	HarnessGeneration uint64         `json:"harness_generation"`
	Boundary          WriterBoundary `json:"boundary"`
	After             uint64         `json:"after"`
}
