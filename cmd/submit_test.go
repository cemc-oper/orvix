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
	for _, tc := range []struct {
		name, receipt, directive, env, probe, cluster string
	}{
		{"receipt", "42;cmb", "", "", "", "cmb"},
		{"selected by sbatch", "42;cmb", "#SBATCH --clusters=cma,cmb", "SLURM_CLUSTERS", "", "cmb"},
		{"local", "42", "", "", "echo ClusterName=cma", "cma"},
		{"probe failure", "42", "", "", "echo denied >&2; exit 1", ""},
		{"script selected", "42", "#SBATCH -M cmb", "", "", ""},
		{"sbatch target", "42", "", "SBATCH_CLUSTERS", "", ""},
		{"slurm target", "42", "", "SLURM_CLUSTERS", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := stubCommands(t, map[string]string{"sbatch": "echo '" + tc.receipt + "'", "scontrol": tc.probe})
			if tc.env != "" {
				t.Setenv(tc.env, "cma,cmb")
			}
			script := jobScript(t, "#ORVIX scheduler=slurm\n"+tc.directive+"\ntrue")
			path := filepath.Join(t.TempDir(), "custom.info.yaml")
			out, stderr := runCLI(t, 0, "submit", "--output-info", path, script)
			assert.Equal(t, "42\n", out)
			if tc.cluster == "" {
				assert.Contains(t, stderr, "job 42 was submitted")
				assert.Contains(t, stderr, "cluster could not be verified")
			} else {
				assert.Empty(t, stderr)
			}
			want := []string{"sbatch --parsable " + script + ".submit"}
			if tc.probe != "" {
				want = append(want, "scontrol show config")
			}
			assert.Equal(t, want, calls())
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
