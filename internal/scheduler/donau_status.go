package scheduler

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

// Use the job, not task zero, to decide whether the submission ever ran.
// Older clients may expose a job finish event only in the task trace.
func donauStatus(info jobinfo.JobInfo, raw string, state JobState) (JobState, *bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	detail, err := queryDjob(ctx, "-L", info.JobID)
	failed := strings.EqualFold(raw, "FAILED")
	legacy := err != nil || strings.TrimSpace(detail) == ""
	if legacy && failed {
		detail, err = queryDjob(ctx, "-L", info.JobID+".0")
	}
	if err != nil {
		return state, nil
	}

	fields, events := parseDonauDetail(detail)
	if len(events) == 0 || (fields["JOB_ID"] != "" && fields["JOB_ID"] != info.JobID) ||
		(fields["JOB_STATE"] != "" && !strings.EqualFold(raw, fields["JOB_STATE"])) {
		return state, nil
	}
	if failed {
		state = donauFailure(info.JobID, events[len(events)-1].message)
	}
	if legacy {
		return state, nil
	}
	return state, donauStarted(ctx, info, raw, state, fields, events)
}

type donauEvent struct {
	stamp, message string
}

// Keep the indented trace separate from user-provided fields such as CMD.
// Preserve internal whitespace in paths. Repeated headers are ambiguous.
func parseDonauDetail(detail string) (map[string]string, []donauEvent) {
	fields := make(map[string]string)
	var events []donauEvent
	inTrace := false
	for line := range strings.Lines(detail) {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if inTrace {
				if len(words) < 4 || words[2] != ":" {
					return nil, nil
				}
				events = append(events, donauEvent{words[0] + " " + words[1], strings.Join(words[3:], " ")})
			}
			continue
		}
		key := words[0]
		inTrace = key == "TRACE_MESSAGE:"
		switch key {
		case "JOB_ID", "USER", "CMD", "EXEC_PATH", "JOB_STATE", "JOB_CURRENT_RETRY_TIMES", "TRACE_MESSAGE:",
			"JOB_CREATE_TIME", "JOB_START_TIME", "JOB_END_TIME", "JOB_TYPE", "JOB_CURRENT_OPERATION",
			"EXEC_NODE_CNT", "TASK_EXEC_NODES", "TASK_SUCCEEDED_CNT", "TASK_FAILED_CNT",
			"TASK_WAITING_CNT", "TASK_PENDING_CNT", "TASK_RUNNING_CNT", "TASK_STOPPED_CNT", "TASK_SSTOPPED_CNT",
			"TASK_INDEX", "PID", "EXEC_NODE", "TASK_STATE", "TASK_CURRENT_RETRY_TIMES",
			"TASK_CREATE_TIME", "TASK_START_TIME", "TASK_END_TIME":
			if _, exists := fields[key]; exists {
				return nil, nil
			}
			fields[key] = strings.TrimSpace(line[len(key):])
		}
	}
	return fields, events
}

// Only the final job transition explains FAILED. A control request, a task
// exit code or a finish event before a retry is not the outcome of this job.
func donauFailure(id, message string) JobState {
	transition, reason, _ := strings.Cut(message, ", reason: ")
	if strings.HasPrefix(transition, "[JOB_FINISH] Job "+id+" state is from ") && strings.HasSuffix(transition, " to FAILED") {
		switch strings.TrimSuffix(reason, ".") {
		case "job terminated by user":
			return StateCancelled
		case "job time out":
			return StateTimeout
		}
	}
	return StateFailed
}

const donauStamp = "2006/01/02 15:04:05"

func donauStarted(ctx context.Context, info jobinfo.JobInfo, raw string, state JobState, f map[string]string, events []donauEvent) *bool {
	if info.User == "" || info.SubmitDir == "" || info.ScriptGenerated == "" || info.SubmittedAt.IsZero() ||
		f["JOB_ID"] != info.JobID || f["USER"] != info.User || f["EXEC_PATH"] != info.SubmitDir ||
		f["CMD"] != info.ScriptGenerated || f["JOB_STATE"] != raw || f["JOB_CURRENT_RETRY_TIMES"] != "0" {
		return nil
	}
	created, err := time.ParseInLocation(donauStamp, f["JOB_CREATE_TIME"], info.SubmittedAt.Location())
	delta := created.Sub(info.SubmittedAt)
	if err != nil || delta < -2*time.Second || delta > 30*time.Second || events[0].stamp != f["JOB_CREATE_TIME"] {
		return nil
	}
	job := "Job " + info.JobID
	initial, ok := strings.CutPrefix(events[0].message, "[JOB_ADD] "+job+" is submitted by "+info.User+", job state is ")
	initial = strings.TrimSuffix(initial, ".")
	if !ok || (initial != "WAITING" && initial != "PENDING") {
		return nil
	}

	if f["JOB_START_TIME"] != "-" {
		start, err := time.ParseInLocation(donauStamp, f["JOB_START_TIME"], created.Location())
		if err != nil || start.Before(created) {
			return nil
		}
		nodes, err := strconv.Atoi(f["EXEC_NODE_CNT"])
		if err != nil || nodes <= 0 || f["TASK_EXEC_NODES"] == "" || f["TASK_EXEC_NODES"] == "-" {
			return nil
		}
		for _, e := range events {
			if e.stamp == f["JOB_START_TIME"] && strings.HasPrefix(e.message, "[JOB_EXECUTION] "+job+" state is from ") &&
				strings.Contains(e.message, " to RUNNING,") {
				return new(true)
			}
		}
		return nil
	}

	// A missing launch by itself is inconclusive. Require the original
	// unallocated job, with no intervening dispatch, retry or unknown event.
	if f["JOB_TYPE"] != "COSCHED" || f["JOB_CURRENT_OPERATION"] != "EMPTY" ||
		f["TASK_EXEC_NODES"] != "-" || f["TASK_SUCCEEDED_CNT"] != "0" {
		return nil
	}
	if state == StatePending && f["EXEC_NODE_CNT"] == "0" && len(events) == 1 &&
		initial == raw && f["JOB_END_TIME"] == "-" && f["TASK_FAILED_CNT"] == "0" {
		return new(false)
	}
	last := events[len(events)-1]
	ended, err := time.ParseInLocation(donauStamp, f["JOB_END_TIME"], created.Location())
	if raw != "FAILED" || state != StateCancelled || f["TASK_FAILED_CNT"] != "1" ||
		f["TASK_WAITING_CNT"] != "0" || f["TASK_PENDING_CNT"] != "0" || f["TASK_RUNNING_CNT"] != "0" ||
		f["TASK_STOPPED_CNT"] != "0" || f["TASK_SSTOPPED_CNT"] != "0" || err != nil || ended.Before(created) ||
		last.stamp != f["JOB_END_TIME"] || !strings.HasPrefix(last.message, "[JOB_FINISH] "+job+" state is from "+initial+" to FAILED,") {
		return nil
	}
	for _, e := range events[1 : len(events)-1] {
		if e.stamp < f["JOB_CREATE_TIME"] || e.stamp > f["JOB_END_TIME"] ||
			!strings.HasPrefix(e.message, "[JOB_CTRL] "+info.User+" terminate job "+info.JobID+" for the ") || !strings.HasSuffix(e.message, " time.") {
			return nil
		}
	}
	switch f["EXEC_NODE_CNT"] {
	case "0":
		return new(false)
	case "1":
		// A scheduled SC5 job can report one node despite an empty node
		// list. Only this single failed task can resolve that discrepancy.
		return donauCheckSingleTask(ctx, info, f, events)
	}
	return nil
}

func donauCheckSingleTask(ctx context.Context, info jobinfo.JobInfo, f map[string]string, events []donauEvent) *bool {
	detail, err := queryDjob(ctx, "-L", info.JobID+".0")
	if err != nil {
		return nil
	}
	task, trace := parseDonauDetail(detail)
	if task["JOB_ID"] == info.JobID && task["TASK_INDEX"] == "0" &&
		task["USER"] == info.User && task["CMD"] == info.ScriptGenerated &&
		task["TASK_CREATE_TIME"] == f["JOB_CREATE_TIME"] && task["TASK_END_TIME"] == f["JOB_END_TIME"] &&
		task["TASK_STATE"] == "FAILED" && task["TASK_CURRENT_RETRY_TIMES"] == "0" &&
		task["TASK_START_TIME"] == "-" && task["EXEC_NODE"] == "-" && task["PID"] == "-" &&
		slices.Equal(trace, events) {
		return new(false)
	}
	return nil
}
