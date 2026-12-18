package cmd

import (
	"os"
	"testing"

	"github.com/cemc-oper/orvix/internal/jobinfo"
	"github.com/stretchr/testify/require"
)

func TestDirectiveErrorsStopBeforeExecution(t *testing.T) {
	calls := stubCommands(t, map[string]string{"sbatch": "exit 99", "dsub": "exit 99"})
	for _, tc := range []struct {
		input, want string
	}{
		{"#ORVIX scheduler=slurm\n#ORVIX memory", "line 3: memory requires a value"},
		{"#ORVIX scheduler=donau\n#ORVIX dependency=", "line 3: dependency cannot be empty"},
		{"#ORVIX scheduler=", "line 2: scheduler cannot be empty"},
		{"#ORVIX requeue=off", "line 2: requeue must be true or false"},
	} {
		script := jobScript(t, tc.input+"\necho executed > \"$0.ran\"")
		for _, args := range [][]string{{"generate"}, {"submit", "--dry-run"}, {"submit"}} {
			out, diag := runCLI(t, 1, append(args, script)...)
			require.Empty(t, out)
			require.Contains(t, diag, tc.want)
			require.NoFileExists(t, script+".submit")
			require.NoFileExists(t, script+".submit.ran")
			require.NoFileExists(t, script+".info.yaml")
		}
	}
	for _, command := range []string{"generate", "submit"} {
		_, diag := runCLI(t, 1, command, "--scheduler=", jobScript(t, "true"))
		require.Contains(t, diag, "--scheduler cannot be empty")
	}
	require.Empty(t, calls())
}

func TestDirectiveTranslationAcrossCommands(t *testing.T) {
	calls := stubCommands(t, map[string]string{"sbatch": "echo '42;demo'"})
	script := jobScript(t, `#ORVIX scheduler=slurm
#ORVIX memory=8G
#ORVIX [scheduler=slurm] memory=
#ORVIX project=""
#ORVIX exclusive
true`)
	want := "#!/bin/bash\n#SBATCH --exclusive\n#SBATCH --mem=8G\n\ntrue\n"
	dry, diag := runCLI(t, 0, "submit", "--dry-run", script)
	require.Empty(t, diag)
	require.Equal(t, want, dry)
	require.NoFileExists(t, script+".submit")
	require.NoFileExists(t, script+".info.yaml")

	for _, command := range []string{"generate", "submit"} {
		out, diag := runCLI(t, 0, command, script)
		require.Empty(t, diag)
		generated, err := os.ReadFile(script + ".submit")
		require.NoError(t, err)
		require.Equal(t, want, string(generated))
		if command == "generate" {
			require.Equal(t, "Generated: "+script+".submit\n", out)
			require.NoFileExists(t, script+".info.yaml")
			require.Empty(t, calls())
			require.NoError(t, os.Remove(script+".submit"))
		} else {
			require.Equal(t, "42\n", out)
		}
	}
	require.Equal(t, []string{"sbatch --parsable " + script + ".submit"}, calls())
	info, err := jobinfo.Read(script + ".info.yaml")
	require.NoError(t, err)
	require.Equal(t, []jobinfo.DirectiveKV{
		{Key: "scheduler", Value: "slurm"}, {Key: "memory", Value: "8G"}, {Key: "exclusive"},
	}, info.Directives)
}
