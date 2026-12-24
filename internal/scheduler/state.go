package scheduler

import (
	"strings"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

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
	if _, ok := s.(*Donau); ok && strings.EqualFold(raw, "FAILED") {
		state, _ := donauStatus(jobinfo.JobInfo{JobID: jobID}, raw, StateFailed)
		return state
	}
	return s.NormalizeState(raw)
}

// StatusDetails returns the normalized state and start evidence for structured
// output. Donau can answer both questions from a single job detail query.
func StatusDetails(s Scheduler, info jobinfo.JobInfo, raw string) (JobState, *bool) {
	state := s.NormalizeState(raw)
	if state == StateUnknown {
		return state, nil
	}
	if _, ok := s.(*Donau); ok {
		return donauStatus(info, raw, state)
	}
	if reporter, ok := s.(StartReporter); ok {
		return state, reporter.Started(info, state)
	}
	return state, nil
}

// IsTerminal reports whether the job has reached a final state.
func (s JobState) IsTerminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCancelled, StateTimeout:
		return true
	}
	return false
}
