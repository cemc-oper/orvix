//go:build unix

package cmd

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

// Anonymized job-level djob -L output. No original script or task file exists.
const queuedDonau = `JOB_ID   42
USER   demo
JOB_STATE   FAILED
JOB_CURRENT_OPERATION EMPTY
JOB_CURRENT_RETRY_TIMES 0
TRACE_MESSAGE:
    2026/12/23 10:27:16    :    [JOB_ADD] Job 42 is submitted by demo, job state is WAITING.
    2026/12/23 10:27:17    :    [JOB_CTRL] demo terminate job 42 for the 1st time.
    2026/12/23 10:27:17    :    [JOB_FINISH] Job 42 state is from WAITING to FAILED, reason: job terminated by user.
JOB_CREATE_TIME  2026/12/23 10:27:16
JOB_START_TIME   -
JOB_END_TIME     2026/12/23 10:27:17
JOB_TYPE COSCHED
TASK_EXEC_NODES -
EXEC_NODE_CNT 0
TASK_WAITING_CNT 0
TASK_PENDING_CNT 0
TASK_RUNNING_CNT 0
TASK_STOPPED_CNT 0
TASK_SSTOPPED_CNT 0
TASK_SUCCEEDED_CNT 0
TASK_FAILED_CNT 1
EXEC_PATH /scratch/test run
CMD /scratch/test run/task.job1.submit
`

func donauInfo(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "info.yaml")
	require.NoError(t, jobinfo.Write(path, jobinfo.JobInfo{
		Scheduler: "donau", JobID: "42", User: "demo",
		SubmittedAt: time.Date(2026, 12, 23, 10, 27, 16, 900000000, time.UTC),
		SubmitDir:   "/scratch/test run", ScriptGenerated: "/scratch/test run/task.job1.submit",
	}))
	return path
}

func TestDonauStructuredStatus(t *testing.T) {
	path := donauInfo(t)
	ran := strings.NewReplacer(
		"WAITING.", "PENDING.", "from WAITING", "from RUNNING",
		"[JOB_CTRL]", "[JOB_EXECUTION] Job 42 state is from PENDING to RUNNING, execution path: /scratch/test run.\n    2026/12/23 10:27:17 : [JOB_CTRL]",
		"JOB_START_TIME   -", "JOB_START_TIME   2026/12/23 10:27:17",
		"EXEC_NODE_CNT 0", "EXEC_NODE_CNT 1", "TASK_EXEC_NODES -", "TASK_EXEC_NODES node1",
	).Replace(queuedDonau)
	for _, tc := range []struct {
		name, detail, state string
		started             *bool
	}{
		{"waiting cancellation", queuedDonau, "CANCELLED", new(false)},
		{"pending cancellation", strings.ReplaceAll(queuedDonau, " WAITING", " PENDING"), "CANCELLED", new(false)},
		{"running cancellation", ran, "CANCELLED", new(true)},
		{"timeout", strings.ReplaceAll(ran, "job terminated by user", "job time out"), "TIMEOUT", new(true)},
		{"business failure", strings.ReplaceAll(ran, "job terminated by user", "job failed"), "FAILED", new(true)},
		{"unrecognized reason", strings.ReplaceAll(ran, "job terminated by user", "job time out was requested"), "FAILED", new(true)},
		{"no details", "", "FAILED", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := stubNonSlurm(t, map[string]string{"djob": `case "$*" in
  42) echo 'JOB_ID JOB_STATE'; echo '42 FAILED' ;;
  "-L 42") [[ -n "$DETAIL" ]] || exit 1; echo "$DETAIL" ;;
  *) exit 1 ;;
esac`})
			t.Setenv("DETAIL", tc.detail)
			out, _ := runCLI(t, 0, "status", "--format", "json", path)
			var got statusJSON
			require.NoError(t, json.Unmarshal([]byte(out), &got))
			assert.Equal(t, statusJSON{JobID: "42", Scheduler: "donau", State: tc.state, RawState: "FAILED", Terminal: true, Started: tc.started}, got)
			out, _ = runCLI(t, 0, "status", "--format", "tsv", path)
			value, _ := json.Marshal(tc.started)
			assert.Equal(t, "42\tdonau\t"+tc.state+"\ttrue\t"+string(value)+"\n", out)
			out, _ = runCLI(t, 0, "watch", path)
			assert.Contains(t, out, " "+tc.state+"\n")
			out, _ = runCLI(t, 0, "status", path)
			assert.Equal(t, "FAILED\n", out)
			var want []string
			for range 3 {
				want = append(want, "djob 42", "djob -L 42")
				if tc.detail == "" {
					want = append(want, "djob -L 42.0")
				}
			}
			assert.Equal(t, append(want, "djob 42"), calls())
		})
	}
}

func TestDonauInconclusiveStart(t *testing.T) {
	path := donauInfo(t)
	stubNonSlurm(t, map[string]string{"djob": `case "$*" in
  42) echo "JOB_ID JOB_STATE"; echo "42 FAILED" ;;
  "-L 42") echo "$DETAIL" ;;
  *) exit 1 ;;
esac`})
	for _, tc := range []struct{ name, old, replacement string }{
		{"different id", "JOB_ID   42", "JOB_ID   420"},
		{"different owner", "USER   demo", "USER   other"},
		{"different command", "CMD /scratch", "CMD /other"},
		{"different directory", "EXEC_PATH /scratch", "EXEC_PATH /other"},
		{"reused id", "2026/12/23", "2026/12/24"},
		{"invalid timestamp", "10:27:16", "10:67:16"},
		{"summary changed", "JOB_STATE   FAILED", "JOB_STATE   RUNNING"},
		{"missing add", "[JOB_ADD]", "[OTHER]"},
		{"retry", "RETRY_TIMES 0", "RETRY_TIMES 1"},
		{"dispatch only", "[JOB_CTRL]", "[JOB_START] Job 42"},
		{"another owner cancelled", "[JOB_CTRL] demo", "[JOB_CTRL] other"},
		{"invalid control order", "10:27:17    :    [JOB_CTRL]", "10:28:17    :    [JOB_CTRL]"},
		{"partial control message", "1st time.", "1st t"},
		{"new attempt", "[JOB_CTRL]", "[JOB_RETRY] Job 42"},
		{"previous allocation", "EXEC_NODE_CNT 0", "EXEC_NODE_CNT 1"},
		{"assigned nodes", "EXEC_NODES -", "EXEC_NODES node1"},
		{"missing start field", "JOB_START_TIME", "OTHER_TIME"},
		{"reported start", "JOB_START_TIME   -", "JOB_START_TIME   2026/12/23 10:27:17"},
		{"unfinished", "JOB_END_TIME     2026/12/23 10:27:17", "JOB_END_TIME -"},
		{"another active task", "TASK_RUNNING_CNT 0", "TASK_RUNNING_CNT 1"},
		{"missing task count", "TASK_STOPPED_CNT", "OTHER_CNT"},
		{"unsupported node count", "EXEC_NODE_CNT 0", "EXEC_NODE_CNT 2"},
		{"multiple tasks", "TASK_FAILED_CNT 1", "TASK_FAILED_CNT 2"},
		{"another trace", "TRACE_MESSAGE:", "TRACE_MESSAGE:\nTRACE_MESSAGE:"},
		{"multiple jobs", "JOB_ID   42", "JOB_ID   42\nJOB_ID   42"},
		{"inconsistent transition", "from WAITING", "from RUNNING"},
		{"wrong job in trace", "[JOB_FINISH] Job 42", "[JOB_FINISH] Job 420"},
		{"malformed trace", "[JOB_CTRL]", "truncated"},
		{"unrelated exit text", "[JOB_FINISH]", "[TASK_FINISH]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			detail := strings.ReplaceAll(queuedDonau, tc.old, tc.replacement)
			require.NotEqual(t, queuedDonau, detail)
			t.Setenv("DETAIL", detail)
			out, _ := runCLI(t, 0, "status", "--format", "tsv", path)
			assert.True(t, strings.HasSuffix(out, "\ttrue\tnull\n"), out)
		})
	}
}

func TestDonauTaskFallbackCannotProveJobNeverRan(t *testing.T) {
	calls := stubNonSlurm(t, map[string]string{"djob": `case "$*" in
  42) echo "JOB_ID JOB_STATE"; echo "42 FAILED" ;;
  "-L 42") exit 1 ;;
  "-L 42.0") echo "$DETAIL" ;;
  "-T 42") exit 0 ;;
  *) exit 1 ;;
esac`})
	path := donauInfo(t)
	t.Setenv("DETAIL", queuedDonau)
	out, _ := runCLI(t, 0, "status", "--format", "tsv", path)
	assert.Equal(t, "42\tdonau\tCANCELLED\ttrue\tnull\n", out)
	runCLI(t, 0, "kill", path)
	assert.Equal(t, []string{"djob 42", "djob -L 42", "djob -L 42.0", "djob -T 42"}, calls())
}

func TestDonauWaitingStatus(t *testing.T) {
	calls := stubNonSlurm(t, map[string]string{"djob": `case "$*" in
  42) echo "JOB_ID JOB_STATE"; echo "42 WAITING" ;;
  "-L 42") echo "$DETAIL" ;;
  *) exit 1 ;;
esac`})
	path := donauInfo(t)
	before, _, _ := strings.Cut(queuedDonau, "    2026/12/23 10:27:17")
	_, after, _ := strings.Cut(queuedDonau, "JOB_CREATE_TIME")
	detail := strings.NewReplacer("JOB_STATE   FAILED", "JOB_STATE   WAITING", "JOB_END_TIME     2026/12/23 10:27:17", "JOB_END_TIME -", "TASK_FAILED_CNT 1", "TASK_FAILED_CNT 0").Replace(before + "JOB_CREATE_TIME" + after)
	t.Setenv("DETAIL", detail)
	out, _ := runCLI(t, 0, "status", "--format", "tsv", path)
	assert.Equal(t, "42\tdonau\tPENDING\tfalse\tfalse\n", out)
	t.Setenv("DETAIL", queuedDonau)
	out, _ = runCLI(t, 0, "status", "--format", "tsv", path)
	assert.Equal(t, "42\tdonau\tPENDING\tfalse\tnull\n", out)
	assert.Equal(t, []string{"djob 42", "djob -L 42", "djob 42", "djob -L 42"}, calls())
}

// SC5 can report one node and an empty node list for a scheduled start.
// Only matching job and task histories can disambiguate that combination.
func TestDonauEmptyNodeListWithOneReportedNode(t *testing.T) {
	path := donauInfo(t)
	job := strings.Replace(queuedDonau, "EXEC_NODE_CNT 0", "EXEC_NODE_CNT 1", 1)
	trace := job[strings.Index(job, "TRACE_MESSAGE:"):strings.Index(job, "JOB_CREATE_TIME")]
	task := `JOB_ID 42
TASK_INDEX 0
PID -
EXEC_NODE -
TASK_STATE FAILED
TASK_CURRENT_RETRY_TIMES 0
` + trace + `USER demo
TASK_CREATE_TIME 2026/12/23 10:27:16
TASK_START_TIME -
TASK_END_TIME 2026/12/23 10:27:17
CMD /scratch/test run/task.job1.submit
`
	for _, tc := range []struct{ name, old, replacement string }{
		{"confirmed", "", ""},
		{"missing task", task, ""},
		{"other job", "JOB_ID 42", "JOB_ID 420"},
		{"other task", "TASK_INDEX 0", "TASK_INDEX 1"},
		{"stale command", "CMD /scratch", "CMD /other"},
		{"other owner", "USER demo", "USER other"},
		{"other attempt", "10:27:16", "10:27:15"},
		{"other end time", "TASK_END_TIME 2026/12/23 10:27:17", "TASK_END_TIME 2026/12/23 10:27:18"},
		{"task retried", "RETRY_TIMES 0", "RETRY_TIMES 1"},
		{"allocated node", "EXEC_NODE -", "EXEC_NODE node1"},
		{"task started", "TASK_START_TIME -", "TASK_START_TIME 2026/12/23 10:27:16"},
		{"task has pid", "PID -", "PID 12"},
		{"state changed", "TASK_STATE FAILED", "TASK_STATE RUNNING"},
		{"inconsistent trace", "[JOB_CTRL]", "[JOB_START]"},
		{"missing task start", "TASK_START_TIME", "OTHER_TIME"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := stubNonSlurm(t, map[string]string{"djob": `case "$*" in
  42) echo "JOB_ID JOB_STATE"; echo "42 FAILED" ;;
  "-L 42") echo "$JOB" ;;
  "-L 42.0") [[ -n "$DETAIL" ]] || exit 1; echo "$DETAIL" ;;
  *) exit 1 ;;
esac`})
			t.Setenv("JOB", job)
			detail := strings.ReplaceAll(task, tc.old, tc.replacement)
			want := "null"
			if tc.old == "" {
				want = "false"
			} else {
				require.NotEqual(t, task, detail)
			}
			t.Setenv("DETAIL", detail)
			out, _ := runCLI(t, 0, "status", "--format", "tsv", path)
			assert.Equal(t, "42\tdonau\tCANCELLED\ttrue\t"+want+"\n", out)
			assert.Equal(t, []string{"djob 42", "djob -L 42", "djob -L 42.0"}, calls())
		})
	}
}
