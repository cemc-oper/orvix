package scheduler

import "strings"

// JobState is a scheduler-agnostic representation of a job's status.
type JobState string

const (
	StatePending   JobState = "PENDING"
	StateRunning   JobState = "RUNNING"
	StateCompleted JobState = "COMPLETED"
	StateFailed    JobState = "FAILED"
	StateCancelled JobState = "CANCELLED"
	StateTimeout   JobState = "TIMEOUT"
	StateUnknown   JobState = "UNKNOWN"
)

// NormalizeJobState resolves raw states whose meaning depends on the job's
// terminal reason. Status callers can still report the original raw value.
func NormalizeJobState(s Scheduler, jobID, raw string) JobState {
	if _, ok := s.(*Donau); ok && strings.EqualFold(raw, "FAILED") && donauJobCancelled(jobID) {
		return StateCancelled
	}
	return s.NormalizeState(raw)
}

// IsTerminal reports whether the job has reached a final state.
func (s JobState) IsTerminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCancelled, StateTimeout:
		return true
	}
	return false
}
