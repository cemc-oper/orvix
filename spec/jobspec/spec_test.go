package jobspec_test

import (
	"testing"

	"github.com/cemc-oper/orvix/internal/directive"
	"github.com/cemc-oper/orvix/spec/jobspec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKnownDirectivesMatchSchema(t *testing.T) {
	keys := jobspec.DirectiveKeys()
	require.Len(t, directive.KnownDirectives, len(keys))
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			rule, ok := directive.KnownDirectives[key]
			require.True(t, ok, "missing parser rule")
			argument, empty := "required", "omit"
			switch key {
			case "exclusive":
				argument = "optional"
			case "dependency", "scheduler":
				empty = "error"
			}
			assert.Equal(t, argument, rule.Argument, "x-orvix-argument")
			assert.Equal(t, empty, rule.Empty, "x-orvix-empty")
		})
	}
	assert.ElementsMatch(t, []string{"local", "slurm", "donau"}, directive.KnownDirectives["scheduler"].Enum)
}

func TestVersionIsSet(t *testing.T) {
	assert.NotEmpty(t, jobspec.Version())
}
