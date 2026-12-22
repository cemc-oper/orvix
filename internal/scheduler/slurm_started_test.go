package scheduler

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

func startInfo() jobinfo.JobInfo {
	cluster := "site"
	return jobinfo.JobInfo{
		Scheduler: "slurm", Cluster: &cluster, JobID: "42", User: "op",
		SubmitDir: "/work", ScriptGenerated: "/work/a.submit",
		SubmittedAt: time.Date(2026, 12, 21, 7, 48, 1, 500000000, time.UTC),
	}
}

// The controller may use the cancellation time as Start on a pending job.
const neverRan = "42|site|op|/work|2026-12-21T07:48:01|CANCELLED by 123|2026-12-21T07:48:02|2026-12-21T07:48:02|0|0|None assigned"
const firstRun = "42|site|op|/work|2026-12-21T07:48:01|REQUEUED|2026-12-21T07:48:01|2026-12-21T07:48:02|1|1|node1"
const step = "42.batch|site|||2026-12-21T07:48:01|FAILED|2026-12-21T07:48:01|2026-12-21T07:48:02|1|1|node1"

func TestSlurmStartEvidence(t *testing.T) {
	later := strings.Replace(neverRan, "07:48:01", "07:48:02", 1)
	for _, tc := range []struct {
		name, rows string
		state      JobState
		want       any
	}{
		{"held", neverRan, StateCancelled, false},
		{"unknown start", strings.Replace(neverRan, "2026-12-21T07:48:02", "Unknown", 1), StateCancelled, false},
		{"allocated within a second", strings.Replace(neverRan, "|0|None assigned", "|1|node1", 1), StateCancelled, nil},
		{"started and cancelled", strings.Replace(firstRun, "REQUEUED", "CANCELLED+", 1) + "\n" + step, StateCancelled, true},
		{"started and timed out", strings.Replace(firstRun, "REQUEUED", "TIMEOUT", 1) + "\n" + step, StateTimeout, true},
		{"requeued then cancelled pending", firstRun + "\n" + step + "\n" + later, StateCancelled, true},
		{"requeued earlier run", firstRun + "\n" + step, StatePending, true},
		{"no rows", "", StateCancelled, nil},
		{"only step", step, StateCancelled, nil},
		{"incomplete", neverRan[:65], StateCancelled, nil},
		{"inconsistent state", neverRan, StateFailed, nil},
		{"foreign id", "1" + neverRan, StateCancelled, nil},
		{"foreign cluster", strings.Replace(neverRan, "site", "other", 1), StateCancelled, nil},
		{"foreign user", strings.Replace(neverRan, "op", "user", 1), StateCancelled, nil},
		{"wrong cwd", strings.Replace(neverRan, "work", "tmp", 1), StateCancelled, nil},
		{"different submission", strings.Replace(neverRan, "07:48:01", "07:44:01", 1), StateCancelled, nil},
		{"ambiguous id", neverRan + "\n" + later, StateCancelled, nil},
		{"unknown step", neverRan + "\n" + strings.Replace(step, ".batch", ".extern", 1), StateCancelled, nil},
		{"inconsistent allocation", neverRan + "\n" + step, StateCancelled, nil},
		{"allocation pending", strings.Replace(neverRan, "None assigned", "node1", 1), StateCancelled, nil},
		{"unexpected duration", strings.Replace(neverRan, "|0|0|", "|1|0|", 1), StateCancelled, nil},
		{"no end", strings.ReplaceAll(neverRan, "2026-12-21T07:48:02", "Unknown"), StateCancelled, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := slurmStartEvidence(startInfo(), tc.state, tc.rows)
			if tc.want == nil {
				assert.Nil(t, answer)
			} else {
				require.NotNil(t, answer)
				assert.Equal(t, tc.want, *answer)
			}
		})
	}
}

func TestSlurmStarted(t *testing.T) {
	for _, tc := range []struct {
		name, queue, rows string
		known             bool
	}{
		{"stable", "exit 0", "echo '" + neverRan + "'", true},
		{"still visible", "echo 42", "echo '" + neverRan + "'", false},
		{"queue unavailable", "exit 1", "echo '" + neverRan + "'", false},
		{"accounting unavailable", "exit 0", "exit 1", false},
		{"moving", "exit 0", "if [[ -e $STUB_LOG.seen ]]; then exit 0; fi; touch \"$STUB_LOG.seen\"; echo '" + neverRan + "'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStubBin(t)
			s.add(t, "squeue", tc.queue)
			s.add(t, "sacct", tc.rows)
			answer := new(SLURM).Started(startInfo(), StateCancelled)
			if tc.known {
				require.NotNil(t, answer)
				assert.False(t, *answer)
			} else {
				assert.Nil(t, answer)
			}
		})
	}
}
