package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/jobinfo"
)

func slurmInfo(t *testing.T, cluster *string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job.info.yaml")
	require.NoError(t, jobinfo.Write(path, jobinfo.JobInfo{Scheduler: "slurm", JobID: "42", Cluster: cluster}))
	return path
}

func TestSlurmClusterGuard(t *testing.T) {
	for _, tc := range []struct {
		name, cluster, config, target, diagnostic string
		mismatch, probe                           bool
	}{
		{"same ID on another cluster", "cmb", "echo ClusterName=cma", "", `job 42 belongs to cluster "cmb", current cluster is "cma"`, true, true},
		{"unknown submission", "", "echo ClusterName=cma", "", "submission cluster", false, false},
		{"controller unavailable", "cma", "echo offline >&2; exit 1", "", "offline", false, true},
		{"multiple targets", "cma", "echo ClusterName=cma", "cma,cmb", "SLURM_CLUSTERS", false, false},
		{"redirected target", "cmb", "echo ClusterName=cma", "cmb", "differs from local cluster", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := slurmInfo(t, &tc.cluster)
			for _, op := range []struct {
				name string
				args []string
			}{
				{"text", []string{"status", path}},
				{"json", []string{"status", "--format", "json", path}},
				{"tsv", []string{"status", "--format", "tsv", path}},
				{"watch", []string{"watch", path}},
				{"cancel", []string{"kill", path}},
				{"signal", []string{"kill", "-s", "TERM", path}},
			} {
				t.Run(op.name, func(t *testing.T) {
					// Simulate a different job with the same ID on cma. An
					// accidental lookup would falsely report it as completed.
					calls := stubCommands(t, map[string]string{
						"scontrol": tc.config, "squeue": "echo COMPLETED", "sacct": "echo COMPLETED", "scancel": "exit 0",
					})
					t.Setenv("SLURM_CLUSTERS", tc.target)
					wantExit := 1
					if tc.mismatch && op.args[0] == "status" {
						wantExit = 0
					}
					out, stderr := runCLI(t, wantExit, op.args...)
					assert.Contains(t, stderr, tc.diagnostic)
					if wantExit == 0 {
						assert.Contains(t, stderr, `Run orvix status on "cmb"`)
						if op.name == "json" {
							assert.JSONEq(t, `{"job_id":"42","scheduler":"slurm","state":"UNKNOWN","raw_state":"","terminal":false,"started":null}`, out)
						} else if op.name == "tsv" {
							assert.Equal(t, "42\tslurm\tUNKNOWN\tfalse\tnull\n", out)
						} else {
							assert.Equal(t, "UNKNOWN\n", out)
						}
					} else {
						assert.Empty(t, out)
					}
					if tc.probe {
						assert.Equal(t, []string{"scontrol show config"}, calls())
					} else {
						assert.Empty(t, calls())
					}
				})
			}
		})
	}
}

func TestSlurmVerifiedAndLegacyOperations(t *testing.T) {
	local := "cmb"
	for _, cluster := range []*string{&local, nil} {
		name := "verified"
		var probe []string
		if cluster == nil {
			name = "legacy"
		} else {
			probe = []string{"scontrol show config"}
		}
		t.Run(name, func(t *testing.T) {
			path := slurmInfo(t, cluster)
			const queue = "squeue -j 42 -h -o %T"
			const term = "scancel --full --signal=TERM 42"
			for _, tc := range []struct {
				name          string
				args          []string
				state, output string
				want          []string
			}{
				{"status", []string{"status", path}, "RUNNING", "RUNNING\n", []string{queue}},
				{"pending", []string{"kill", path}, "PENDING", "", []string{queue, "scancel 42"}},
				{"running", []string{"kill", path}, "RUNNING", "", []string{queue, term, queue}},
				{"signal", []string{"kill", "-s", "TERM", path}, "RUNNING", "", []string{"scancel --full --signal=15 42"}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					calls := stubCommands(t, map[string]string{
						"scontrol": "echo ClusterName=cmb",
						"squeue":   `if [[ -f "$ORVIX_TEST_CALLS.done" ]]; then echo COMPLETED; else echo ` + tc.state + "; fi",
						"scancel":  `: > "$ORVIX_TEST_CALLS.done"`,
					})
					out, stderr := runCLI(t, 0, tc.args...)
					assert.Equal(t, tc.output, out)
					if cluster == nil && tc.args[0] == "kill" {
						assert.Contains(t, stderr, "without cluster verification")
					} else {
						assert.Empty(t, stderr)
					}
					assert.Equal(t, append(probe, tc.want...), calls())
				})
			}

			t.Run("watch", func(t *testing.T) {
				calls := stubCommands(t, map[string]string{
					"scontrol": "echo ClusterName=cmb",
					"squeue":   `if [[ -f "$ORVIX_TEST_CALLS.next" ]]; then echo COMPLETED; fi`,
					"sacct":    `: > "$ORVIX_TEST_CALLS.next"`,
				})
				out, stderr := runCLI(t, 0, "watch", "-i", "1ms", path)
				assert.Empty(t, stderr)
				assert.Contains(t, out, "] UNKNOWN\n")
				assert.Contains(t, out, "] COMPLETED\n")
				assert.Equal(t, append(probe, queue, "sacct -j 42 -n -X -o State", queue), calls())
			})
		})
	}
}

func TestSubmitWatchSlurmCluster(t *testing.T) {
	for _, tc := range []struct {
		name, receipt, probe, cluster string
		wantExit                      int
	}{
		{"reuse local probe", "42", "echo ClusterName=cmb", "cmb", 0},
		{"verify receipt", "42;cmb", "echo ClusterName=cmb", "cmb", 0},
		{"remote receipt", "42;cmb", "echo ClusterName=cma", "cmb", 1},
		{"unknown on submit", "42", "exit 1", "", 1},
		{"probe failed before watch", "42;cmb", "exit 1", "cmb", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := jobScript(t, "#ORVIX scheduler=slurm\ntrue")
			calls := stubCommands(t, map[string]string{
				"sbatch": "echo '" + tc.receipt + "'", "scontrol": tc.probe, "squeue": "echo COMPLETED", "sacct": "exit 1",
			})
			out, stderr := runCLI(t, tc.wantExit, "submit", "--watch", script)
			want := []string{"sbatch --parsable " + script + ".submit", "scontrol show config"}
			if tc.wantExit == 0 {
				want = append(want, "squeue -j 42 -h -o %T")
				assert.Contains(t, out, "42\n[")
				assert.Contains(t, out, "] COMPLETED\n")
				assert.Empty(t, stderr)
			} else {
				assert.Equal(t, "42\n", out)
				assert.Contains(t, stderr, "job 42 was submitted, but monitoring failed")
			}
			assert.Equal(t, want, calls())
			info, err := jobinfo.Read(script + ".info.yaml")
			require.NoError(t, err)
			require.NotNil(t, info.Cluster)
			assert.Equal(t, tc.cluster, *info.Cluster)
			log, err := os.ReadFile(script + ".submit.log")
			require.NoError(t, err)
			assert.Contains(t, string(log), "status: SUCCESS")
		})
	}
}
