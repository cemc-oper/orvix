package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Re-enter the command in a separate process to exercise flag parsing, stderr
// (including the debug logger), and exit codes without sharing Cobra state.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--orvix-cli" {
		rootCmd.SetArgs(os.Args[2:])
		if err := Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "orvix:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runCLI(t *testing.T, wantExit int, args ...string) (string, string) {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"--orvix-cli"}, args...)...)
	cmd.Env = append(os.Environ(), "GORACE=atexit_sleep_ms=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	require.NoError(t, ctx.Err(), "%v timed out", args)
	require.NotNil(t, cmd.ProcessState, "start CLI: %v", err)
	require.Equal(t, wantExit, cmd.ProcessState.ExitCode(), "%v: stdout=%q stderr=%q", args, stdout.String(), stderr.String())
	return stdout.String(), stderr.String()
}

// Restrict PATH to the stubs so a missing stub can never invoke a real scheduler.
func stubCommands(t *testing.T, commands map[string]string) func() []string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, key := range []string{"SLURM_CLUSTERS", "SBATCH_CLUSTERS", "SQUEUE_FEDERATION", "SQUEUE_SIBLING", "SACCT_FEDERATION"} {
		t.Setenv(key, "")
	}
	log := filepath.Join(dir, "calls.log")
	t.Setenv("ORVIX_TEST_CALLS", log)
	for name, body := range commands {
		script := "#!/bin/bash\n" + `echo "${0##*/} $*" >> "$ORVIX_TEST_CALLS"` + "\n" + body + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755))
	}
	return func() []string {
		t.Helper()
		data, err := os.ReadFile(log)
		if os.IsNotExist(err) {
			return nil
		}
		require.NoError(t, err)
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
}
