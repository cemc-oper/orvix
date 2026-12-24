//go:build unix

package cmd

import (
	"encoding/json"
	"os/exec"
	"strconv"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

// Record even a failed probe so a silent fallback cannot hide a dependency
// on Slurm in the other backends.
func stubNonSlurm(t *testing.T, commands map[string]string) func() []string {
	t.Helper()
	for _, name := range []string{"sbatch", "scontrol", "squeue", "sacct", "scancel"} {
		commands[name] = "exit 99"
	}
	return stubCommands(t, commands)
}

func TestDonauClusterIsolation(t *testing.T) {
	calls := stubNonSlurm(t, map[string]string{
		"dsub": "echo 'JOBID MESSAGE'; echo '42 Submitted'",
		"djob": `case "$*" in
  42) echo "JOB_ID JOB_STATE"; echo "42 $DONAU_STATE" ;;
  "-T 42") exit 0 ;;
  "-L 42")
    echo "TRACE_MESSAGE:"
    echo "  2026/12/08 07:10:09 : [JOB_FINISH] Job 42 state is from RUNNING to FAILED, reason: $DONAU_REASON."
    ;;
  *) exit 1 ;;
esac`,
	})
	t.Setenv("DONAU_STATE", "SUCCEEDED")
	script := jobScript(t, "#ORVIX scheduler=donau\ntrue")
	out, stderr := runCLI(t, 0, "submit", "--watch", script)
	assert.Regexp(t, "^42\\n.+ COMPLETED\\n$", out)
	assert.Empty(t, stderr)
	path := script + ".info.yaml"
	info, err := jobinfo.Read(path)
	require.NoError(t, err)
	assert.Nil(t, info.Cluster)
	// Stray Slurm metadata must not affect any Donau operation.
	cluster := "cmb"
	info.Cluster = &cluster
	require.NoError(t, jobinfo.Write(path, info))
	out, _ = runCLI(t, 0, "status", path, "--debug")
	assert.Equal(t, "SUCCEEDED\n", out)
	_, stderr = runCLI(t, 0, "kill", path)
	assert.Empty(t, stderr)
	want := []string{"dsub -s " + script + ".submit", "djob 42", "djob 42", "djob -T 42"}
	assert.Equal(t, want, calls())

	t.Setenv("DONAU_STATE", "FAILED")
	for _, tc := range []struct{ reason, state string }{
		{"job terminated by user", "CANCELLED"},
		{"job build failed", "FAILED"},
		{"job time out", "TIMEOUT"},
	} {
		t.Setenv("DONAU_REASON", tc.reason)
		out, _ = runCLI(t, 0, "status", "--format", "json", path)
		var got statusJSON
		require.NoError(t, json.Unmarshal([]byte(out), &got))
		assert.Equal(t, statusJSON{JobID: "42", Scheduler: "donau", RawState: "FAILED", State: tc.state, Terminal: true}, got)
		out, _ = runCLI(t, 0, "status", "--format", "tsv", path)
		assert.Equal(t, "42\tdonau\t"+tc.state+"\ttrue\tnull\n", out)
		out, _ = runCLI(t, 0, "watch", path)
		assert.Contains(t, out, " "+tc.state+"\n")
		// JSON, TSV and watch each normalize the failed job exactly once.
		for range 3 {
			want = append(want, "djob 42", "djob -L 42")
		}
		assert.Equal(t, want, calls())
	}
}

func TestLocalClusterIsolation(t *testing.T) {
	calls := stubNonSlurm(t, map[string]string{})
	script := jobScript(t, "#ORVIX scheduler=local\ntrue")
	out, stderr := runCLI(t, 0, "submit", "--watch", "--watch-interval=10ms", script)
	assert.Contains(t, out, " COMPLETED\n")
	assert.Empty(t, stderr)
	path := script + ".info.yaml"
	info, err := jobinfo.Read(path)
	require.NoError(t, err)
	assert.Nil(t, info.Cluster)

	// Keep ownership of the process group so the test can reap it even if
	// the CLI fails before signalling it.
	child := exec.Command("/bin/sleep", "15")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	require.NoError(t, child.Start())
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	info.JobID = strconv.Itoa(child.Process.Pid)
	info.Cluster = new(string)
	require.NoError(t, jobinfo.Write(path, info))
	out, _ = runCLI(t, 0, "status", path, "--debug")
	assert.Equal(t, "RUNNING\n", out)
	_, stderr = runCLI(t, 0, "kill", path)
	assert.Empty(t, stderr)
	require.Error(t, child.Wait())
	assert.Equal(t, syscall.SIGTERM, child.ProcessState.Sys().(syscall.WaitStatus).Signal())
	out, _ = runCLI(t, 0, "watch", path)
	assert.Contains(t, out, " COMPLETED\n")
	assert.Empty(t, calls())
}
