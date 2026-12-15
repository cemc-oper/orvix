package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

func jobScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job.sh")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/bash\n"+body+"\n"), 0o755))
	return path
}

func TestSubmitSlurmClusterReceipt(t *testing.T) {
	for _, tc := range []struct{ receipt, cluster string }{
		{"42;cmb", "cmb"},
		{"42", ""},
	} {
		t.Run(tc.receipt, func(t *testing.T) {
			calls := stubCommands(t, map[string]string{"sbatch": "echo '" + tc.receipt + "'"})
			script := jobScript(t, "#ORVIX scheduler=slurm\ntrue")
			path := filepath.Join(t.TempDir(), "custom.info.yaml")
			out, _ := runCLI(t, 0, "submit", "--output-info", path, script)
			assert.Equal(t, "42\n", out)
			assert.Equal(t, []string{"sbatch --parsable " + script + ".submit"}, calls())
			info, err := jobinfo.Read(path)
			require.NoError(t, err)
			assert.Equal(t, "42", info.JobID)
			require.NotNil(t, info.Cluster)
			assert.Equal(t, tc.cluster, *info.Cluster)
			log, err := os.ReadFile(script + ".submit.log")
			require.NoError(t, err)
			assert.Contains(t, string(log), "[output]\n42\n")
		})
	}
}

func TestNoClusterProbeWithoutSubmission(t *testing.T) {
	calls := stubCommands(t, map[string]string{"sbatch": "exit 1", "scontrol": "exit 99"})
	script := jobScript(t, "#ORVIX scheduler=slurm\ntrue")
	runCLI(t, 0, "generate", script)
	runCLI(t, 0, "submit", "--dry-run", script)
	assert.Empty(t, calls())
	runCLI(t, 1, "submit", script)
	assert.Equal(t, []string{"sbatch --parsable " + script + ".submit"}, calls())
	assert.NoFileExists(t, script+".info.yaml")
}
