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
		name, queue, accounting, text, state, raw string
	}{
		{"in queue", "echo PENDING", "exit 99", "PENDING\n", "PENDING", "PENDING"},
		{"queue failed and no record", "echo 'invalid job' >&2; exit 1", "exit 0", "\n", "UNKNOWN", ""},
		{"both empty", "exit 0", "echo '  '", "\n", "UNKNOWN", ""},
		{"unknown nonempty state", "echo SUSPENDED", "exit 99", "SUSPENDED\n", "UNKNOWN", "SUSPENDED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubCommands(t, map[string]string{"squeue": tc.queue, "sacct": tc.accounting})
			out, stderr := runCLI(t, 0, "status", info)
			assert.Equal(t, tc.text, out)
			assert.Empty(t, stderr)

			out, stderr = runCLI(t, 0, "status", info, "--debug", "--format", "json")
			assert.Contains(t, stderr, "[slurm] squeue -j 42 -h -o %T")
			want, err := json.Marshal(statusJSON{JobID: "42", Scheduler: "slurm", State: tc.state, RawState: tc.raw})
			require.NoError(t, err)
			assert.JSONEq(t, string(want), out)
		})
	}

	t.Run("query failed", func(t *testing.T) {
		stubCommands(t, map[string]string{"squeue": "exit 1", "sacct": "exit 2"})
		out, stderr := runCLI(t, 1, "status", info)
		assert.Empty(t, out)
		assert.Contains(t, stderr, "squeue")
		assert.Contains(t, stderr, "sacct")
	})
}
