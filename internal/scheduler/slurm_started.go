package scheduler

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cemc-oper/orvix/internal/jobinfo"
	"github.com/cemc-oper/orvix/internal/log"
)

// Preserve all incarnations and steps. A cancelled allocation alone cannot
// distinguish a held job from one cancelled just after the batch step started.
const startFields = "JobIDRaw,Cluster,User,WorkDir,Submit,State,Start,End,ElapsedRaw,AllocNodes,NodeList"

// Started augments structured status only. A failed secondary lookup must never turn
// an otherwise valid scheduler state into a failure or prove a negative.
func (s *SLURM) Started(info jobinfo.JobInfo, state JobState) *bool {
	if info.Cluster == nil || *info.Cluster == "" || info.User == "" || info.SubmitDir == "" || info.SubmittedAt.IsZero() {
		return nil
	}
	if _, err := strconv.ParseUint(info.JobID, 10, 64); err != nil {
		return nil // Only single batch jobs have a supported history layout.
	}
	if state == StateRunning {
		return new(true)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if state == StatePending {
		// A pending job may be waiting to restart. A forecast StartTime is
		// not evidence that the job actually ran.
		record, ok := startQuery(ctx, "scontrol", "show", "job", info.JobID, "-o")
		if !ok {
			return nil
		}
		fields := make(map[string]string)
		for _, item := range strings.Fields(record) {
			if key, value, found := strings.Cut(item, "="); found {
				fields[key] = value
			}
		}
		if fields["JobState"] != "PENDING" || fields["JobId"] != info.JobID ||
			!strings.HasPrefix(fields["UserId"], info.User+"(") || info.ScriptGenerated == "" ||
			!strings.Contains(" "+record+" ", " Command="+info.ScriptGenerated+" ") {
			return nil
		}
		if fields["Restarts"] == "0" && sameSubmission(info, fields["SubmitTime"]) &&
			fields["NodeList"] == "(null)" && fields["RunTime"] == "00:00:00" {
			return new(false)
		}
	}

	history := func() (string, bool) {
		return startQuery(ctx, "sacct", "-D", "-n", "-P", "-j", info.JobID, "-o", startFields)
	}
	rows, ok := history()
	if !ok {
		return nil
	}
	started := slurmStartEvidence(info, state, rows)
	if started == nil || *started {
		return started
	}
	// The main row may precede steps and final allocation data. Only recheck
	// candidates for "never ran", and require a successful queue query too.
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(500 * time.Millisecond):
	}
	if again, ok := history(); !ok || again != rows {
		return nil
	}
	queue, ok := startQuery(ctx, "squeue", "-h", "-u", info.User, "-o", "%i")
	if !ok || slices.Contains(strings.Fields(queue), info.JobID) {
		return nil
	}
	return started
}

func startQuery(ctx context.Context, name string, args ...string) (string, bool) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 250 * time.Millisecond
	// Do not let display or filtering defaults hide step records.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(item string) bool {
		return strings.HasPrefix(item, "SACCT_") || strings.HasPrefix(item, "SQUEUE_") ||
			strings.HasPrefix(item, "SLURM_TIME_FORMAT=")
	})
	cmd.Env = append(cmd.Env, "LC_ALL=C", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		log.Debugf("[slurm] %s start evidence unavailable: %v", name, err)
	}
	return strings.TrimSpace(string(out)), err == nil
}

const slurmStamp = "2006-01-02T15:04:05"

// Orvix timestamps the submission just before sbatch. Slurm uses seconds.
func sameSubmission(info jobinfo.JobInfo, stamp string) bool {
	t, err := time.Parse(slurmStamp, stamp)
	delta := t.Sub(info.SubmittedAt)
	return err == nil && delta >= -2*time.Second && delta <= 30*time.Second
}

func slurmStartEvidence(info jobinfo.JobInfo, state JobState, rows string) *bool {
	var mainState, lastEnd string
	var allocated, ran, neverRan bool
	for line := range strings.SplitSeq(rows, "\n") {
		f := strings.Split(line, "|")
		if len(f) != 11 || f[1] != *info.Cluster {
			return nil
		}
		id, step, isStep := strings.Cut(f[0], ".")
		if id != info.JobID {
			return nil
		}
		submit, raw, start, end := f[4], f[5], f[6], f[7]
		if isStep {
			if !allocated {
				return nil
			}
			if step == "batch" {
				if _, err := time.Parse(slurmStamp, start); err != nil {
					return nil
				}
				ran = true
			}
			continue
		}
		if f[2] != info.User || f[3] != info.SubmitDir {
			return nil
		}
		if mainState == "" {
			if !sameSubmission(info, submit) {
				return nil
			}
		} else if (mainState != "REQUEUED" && mainState != "PREEMPTED") || lastEnd > submit {
			return nil // An unrelated job may have reused this ID.
		}
		mainState, _, _ = strings.Cut(raw, " ")
		mainState = strings.TrimRight(mainState, "+~")
		lastEnd = end
		nodes, err := strconv.Atoi(f[9])
		if err != nil || nodes < 0 {
			return nil
		}
		allocated = nodes > 0
		_, endErr := time.Parse(slurmStamp, end)
		neverRan = !strings.Contains(rows, "\n") && mainState == "CANCELLED" &&
			state == StateCancelled && nodes == 0 && f[10] == "None assigned" &&
			f[8] == "0" && endErr == nil && end >= submit &&
			(start == "Unknown" || start == "" || start == end)
	}
	if ran {
		return new(true)
	}
	if neverRan {
		return new(false)
	}
	return nil
}
