package scheduler

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProbeSlurmCluster(t *testing.T) {
	for _, tc := range []struct{ name, body, want, failure string }{
		{"normal", "echo 'ClusterName             = cmb'", "cmb", ""},
		{"only exact key", "printf 'OtherClusterName=cmb\\n  ClusterName\\t= cma \\r\\n'", "cma", ""},
		{"missing", "echo 'SlurmctldHost[0] = cma'", "", "missing ClusterName"},
		{"blank", "echo 'ClusterName =   '", "", "invalid"},
		{"unset", "echo 'ClusterName = (null)'", "", "invalid"},
		{"duplicate", "echo ClusterName=cma; echo ClusterName=cma", "", "repeated"},
		{"conflict", "echo ClusterName=cma; echo ClusterName=cmb", "", "repeated"},
		{"more than one", "echo 'ClusterName = cma,cmb'", "", "invalid"},
		{"failure after output", "echo ClusterName=cma; echo denied >&2; exit 2", "", "exit status 2: denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := newStubBin(t)
			stub.add(t, "scontrol", tc.body)
			got, err := probeSlurmCluster(time.Second)
			if tc.failure != "" {
				require.ErrorContains(t, err, tc.failure)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
			assert.Equal(t, []string{"scontrol show config"}, stub.calls(t))
		})
	}
	t.Run("not installed", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := probeSlurmCluster(time.Second)
		require.ErrorContains(t, err, "scontrol")
	})
	t.Run("timeout", func(t *testing.T) {
		stub := newStubBin(t)
		stub.add(t, "scontrol", "echo ClusterName=cma; exec /bin/sleep 10")
		start := time.Now()
		got, err := probeSlurmCluster(100 * time.Millisecond)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.Empty(t, got)
		assert.Less(t, time.Since(start), 2*time.Second)
	})
}

func TestCheckCluster(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "scontrol", `[[ ! -v SLURM_CLUSTERS && "$SLURM_CONF" == /site/slurm.conf ]] || exit 99
echo 'ClusterName = cma'`)
	t.Setenv("SLURM_CONF", "/site/slurm.conf")
	t.Setenv("SLURM_CLUSTERS", "cma")
	t.Setenv("SQUEUE_FEDERATION", "")
	t.Setenv("SQUEUE_SIBLING", "")
	t.Setenv("SACCT_FEDERATION", "")
	s := &SLURM{}
	local, other := "cma", "cmb"
	require.NoError(t, CheckCluster(s, "42", nil))
	require.NoError(t, CheckCluster(&Donau{}, "42", &other))
	require.NoError(t, CheckCluster(&Local{}, "42", &other))
	for _, invalid := range []string{"", " ", "cma,cmb", "all", "cma cmb"} {
		require.ErrorContains(t, CheckCluster(s, "42", &invalid), "submission cluster")
	}
	assert.Empty(t, stub.calls(t))

	require.NoError(t, CheckCluster(s, "42", &local))
	var mismatch *ClusterMismatchError
	require.ErrorAs(t, CheckCluster(s, "42", &other), &mismatch)
	assert.Equal(t, &ClusterMismatchError{JobID: "42", Submitted: other, Current: local}, mismatch)
	assert.Equal(t, "cma", os.Getenv("SLURM_CLUSTERS"))
	assert.Equal(t, []string{"scontrol show config"}, stub.calls(t))

	for _, target := range []string{"cmb", "all", "ALL", "cma,cmb"} {
		t.Setenv("SLURM_CLUSTERS", target)
		err := CheckCluster(s, "42", &other)
		require.ErrorContains(t, err, "SLURM_CLUSTERS")
		assert.NotErrorAs(t, err, &mismatch)
	}
	t.Setenv("SLURM_CLUSTERS", "")
	for _, key := range []string{"SQUEUE_FEDERATION", "SQUEUE_SIBLING", "SACCT_FEDERATION"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "1")
			require.ErrorContains(t, CheckCluster(s, "42", &local), key)
		})
	}
}

func TestSelectsSlurmCluster(t *testing.T) {
	for _, tc := range []struct {
		script string
		want   bool
	}{
		{"#!/bin/bash\n# comment\n\n#SBATCH -M cmb\ntrue", true},
		{"#SBATCH -Mcmb", true},
		{"#SBATCH -vMcmb", true},
		{"#SBATCH -JMCV", false},
		{"#SBATCH --clusters=cma,cmb", true},
		{"#SBATCH -N1\t--clusters 'cmb'", true},
		{"#SBATCH \"--clusters=cmb\"", true},
		{"#SLURM --clusters=cmb", true},
		{"#SBATCH --comment=\"test -M cma\" --clusters=cmb", true},
		{"#SBATCH --comment=\"test -M cma\" # --clusters=cmb", false},
		{"#SBATCH --job-name=MCV --cluster-constraint=test", false},
		{"# no selection here\ntrue\n#SBATCH --clusters=cmb", false},
		{"echo '#SBATCH -M cmb'", false},
	} {
		assert.Equal(t, tc.want, selectsSlurmCluster([]byte(tc.script)), "%q", tc.script)
	}
}
