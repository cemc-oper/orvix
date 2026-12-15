package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
	"github.com/cemc-oper/orvix/internal/scheduler"
)

func TestNewStatusJSON(t *testing.T) {
	info := &jobinfo.JobInfo{Scheduler: "fake", JobID: "42"}

	out := newStatusJSON(info, "DONE", scheduler.StateCompleted)
	assert.Equal(t, "42", out.JobID)
	assert.Equal(t, "fake", out.Scheduler)
	assert.Equal(t, "COMPLETED", out.State)
	assert.Equal(t, "DONE", out.RawState)
	assert.True(t, out.Terminal)

	out = newStatusJSON(info, "RUNNING", scheduler.StateRunning)
	assert.Equal(t, "RUNNING", out.State)
	assert.False(t, out.Terminal)
}

func TestStatusJSONEncoding(t *testing.T) {
	info := &jobinfo.JobInfo{Scheduler: "slurm", JobID: "123"}
	var buf bytes.Buffer
	require.NoError(t, json.NewEncoder(&buf).Encode(
		newStatusJSON(info, "CANCELLED by 30255", scheduler.StateCancelled)))

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
	assert.Equal(t, "123", decoded["job_id"])
	assert.Equal(t, "slurm", decoded["scheduler"])
	assert.Equal(t, "CANCELLED", decoded["state"])
	assert.Equal(t, "CANCELLED by 30255", decoded["raw_state"])
	assert.Equal(t, true, decoded["terminal"])
}

// TestStatusCmdJSONLocal runs the real command against the local backend
// using this test process as the "job", so no scheduler tools are needed.
func TestStatusCmdJSONLocal(t *testing.T) {
	dir := t.TempDir()
	infoPath := filepath.Join(dir, "job.info.yaml")
	require.NoError(t, jobinfo.Write(infoPath, jobinfo.JobInfo{
		Scheduler: "local",
		JobID:     strconv.Itoa(os.Getpid()),
	}))

	var buf bytes.Buffer
	cmd := statusCmd
	cmd.SetOut(&buf)
	require.NoError(t, cmd.Flags().Set("format", "json"))
	defer func() {
		require.NoError(t, cmd.Flags().Set("format", "text"))
	}()

	require.NoError(t, cmd.RunE(cmd, []string{infoPath}))

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded))
	assert.Equal(t, strconv.Itoa(os.Getpid()), decoded["job_id"])
	assert.Equal(t, "local", decoded["scheduler"])
	assert.Equal(t, "RUNNING", decoded["state"])
	assert.Equal(t, "RUNNING", decoded["raw_state"])
	assert.Equal(t, false, decoded["terminal"])
}

func TestStatusCmdRejectsUnknownFormat(t *testing.T) {
	cmd := statusCmd
	require.NoError(t, cmd.Flags().Set("format", "yaml"))
	defer func() {
		require.NoError(t, cmd.Flags().Set("format", "text"))
	}()
	err := cmd.RunE(cmd, []string{"whatever.info.yaml"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown --format")
}

func TestStatusSlurmCLI(t *testing.T) {
	info := filepath.Join(t.TempDir(), "job.info.yaml")
	require.NoError(t, jobinfo.Write(info, jobinfo.JobInfo{
		Scheduler: "slurm", JobID: "42", Hostname: "login_b11", User: "operator",
	}))
	for _, tc := range []struct {
		name, queue, accounting, text, state, raw, diagnostic string
		terminal                                              bool
	}{
		{"in queue", "echo PENDING", "exit 99", "PENDING\n", "PENDING", "PENDING", `squeue state: "PENDING"`, false},
		{"queue failed and no record", "echo 'invalid job' >&2; exit 1", "exit 0", "UNKNOWN\n", "UNKNOWN", "", "exit status 1: invalid job", false},
		{"both empty", "exit 0", "echo '  '", "UNKNOWN\n", "UNKNOWN", "", "squeue returned empty", false},
		{"unknown nonempty state", "echo SUSPENDED", "exit 99", "SUSPENDED\n", "UNKNOWN", "SUSPENDED", `squeue state: "SUSPENDED"`, false},
		{"accounting suffix", "exit 1", "echo CANCELLED+", "CANCELLED+\n", "CANCELLED", "CANCELLED+", `sacct state: "CANCELLED+"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubCommands(t, map[string]string{"squeue": tc.queue, "sacct": tc.accounting})
			out, stderr := runCLI(t, 0, "status", info)
			assert.Equal(t, tc.text, out)
			assert.Empty(t, stderr)

			out, stderr = runCLI(t, 0, "status", info, "--debug")
			assert.Equal(t, tc.text, out)
			assert.Contains(t, stderr, "[slurm] squeue -j 42 -h -o %T")
			assert.Contains(t, stderr, "submit_host=login_b11 submit_user=operator")
			assert.Contains(t, stderr, "query_host=")
			assert.Contains(t, stderr, "query_user=")
			assert.Contains(t, stderr, tc.diagnostic)
			if tc.raw == "" {
				assert.Contains(t, stderr, "falling back to sacct")
				assert.Contains(t, stderr, `sacct state: ""`)
			}

			out, _ = runCLI(t, 0, "status", info, "--debug", "--format", "json")
			want, err := json.Marshal(statusJSON{JobID: "42", Scheduler: "slurm", State: tc.state, RawState: tc.raw, Terminal: tc.terminal})
			require.NoError(t, err)
			assert.JSONEq(t, string(want), out)
		})
	}

	t.Run("query failed", func(t *testing.T) {
		stubCommands(t, map[string]string{"squeue": "echo denied >&2; exit 1", "sacct": "echo unavailable >&2; exit 2"})
		out, stderr := runCLI(t, 1, "status", info)
		assert.Empty(t, out)
		assert.Contains(t, stderr, "squeue: exit status 1: denied")
		assert.Contains(t, stderr, "sacct: exit status 2: unavailable")
	})

	t.Run("missing squeue", func(t *testing.T) {
		stubCommands(t, map[string]string{"sacct": "echo COMPLETED"})
		out, stderr := runCLI(t, 0, "status", info, "--debug")
		assert.Equal(t, "COMPLETED\n", out)
		assert.Contains(t, stderr, "executable file not found")
	})
}

func TestStatusDonauText(t *testing.T) {
	info := filepath.Join(t.TempDir(), "job.info.yaml")
	require.NoError(t, jobinfo.Write(info, jobinfo.JobInfo{Scheduler: "donau", JobID: "42"}))
	t.Run("no extra detail query for debug", func(t *testing.T) {
		stubCommands(t, map[string]string{"djob": "echo 'JOB_ID JOB_STATE'; echo '42 FAILED'"})
		out, stderr := runCLI(t, 0, "status", info, "--debug")
		assert.Equal(t, "FAILED\n", out)
		assert.NotContains(t, stderr, "djob -L")
	})
	t.Run("query error", func(t *testing.T) {
		stubCommands(t, map[string]string{"djob": "echo denied >&2; exit 1"})
		out, stderr := runCLI(t, 1, "status", info)
		assert.Empty(t, out)
		assert.Contains(t, stderr, "denied")
	})
}
