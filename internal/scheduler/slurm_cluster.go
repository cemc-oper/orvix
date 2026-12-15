package scheduler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/cemc-oper/orvix/internal/log"
)

// ClusterMismatchError distinguishes a confirmed mismatch from a failed
// probe. Only status can report the former as an unknown job state.
type ClusterMismatchError struct {
	JobID, Submitted, Current string
}

func (e *ClusterMismatchError) Error() string {
	return fmt.Sprintf("job %s belongs to cluster %q, current cluster is %q", e.JobID, e.Submitted, e.Current)
}

// CheckCluster runs before any lookup or cancellation by job ID.
// Legacy records and schedulers without cluster support keep their old paths.
func CheckCluster(s Scheduler, jobID string, expected *string) error {
	backend, ok := s.(interface{ ClusterName() (string, error) })
	if !ok || expected == nil {
		return nil
	}
	if !singleCluster(*expected) {
		return fmt.Errorf("cannot verify job %s: unknown or ambiguous submission cluster %q", jobID, *expected)
	}
	current, err := backend.ClusterName()
	if err != nil {
		return fmt.Errorf("cannot verify cluster %q for job %s: %w", *expected, jobID, err)
	}
	log.Debugf("[slurm] submit_cluster=%q current_cluster=%q", *expected, current)
	if current != *expected {
		return &ClusterMismatchError{JobID: jobID, Submitted: *expected, Current: current}
	}
	return nil
}

func singleCluster(name string) bool {
	return name != "" && !strings.EqualFold(name, "all") &&
		!strings.ContainsAny(name, ",;=()\"'") && strings.IndexFunc(name, unicode.IsSpace) < 0
}

// ClusterName checks the local controller and any explicit client targets.
// SLURM_CLUSTERS can redirect scontrol itself, so exclude it from the probe.
func (s *SLURM) ClusterName() (string, error) {
	target := os.Getenv("SLURM_CLUSTERS")
	if target != "" && !singleCluster(target) {
		return "", fmt.Errorf("ambiguous SLURM_CLUSTERS=%q", target)
	}
	for _, key := range []string{"SQUEUE_FEDERATION", "SQUEUE_SIBLING", "SACCT_FEDERATION"} {
		if os.Getenv(key) != "" {
			return "", fmt.Errorf("cannot verify a single local cluster with %s set", key)
		}
	}
	local, err := s.localCluster()
	if err != nil {
		return "", err
	}
	if target != "" && target != local {
		return "", fmt.Errorf("SLURM_CLUSTERS=%q differs from local cluster %q", target, local)
	}
	return local, nil
}

func (s *SLURM) localCluster() (string, error) {
	s.probeOnce.Do(func() {
		s.localName, s.probeErr = probeSlurmCluster(3 * time.Second)
	})
	return s.localName, s.probeErr
}

func probeSlurmCluster(timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	log.Debug("[slurm] scontrol show config")
	cmd := exec.CommandContext(ctx, "scontrol", "show", "config")
	cmd.Env = slices.DeleteFunc(cmd.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "SLURM_CLUSTERS=")
	})
	cmd.WaitDelay = 250 * time.Millisecond // Bound pipe waits if a wrapper leaves a child running.
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", fmt.Errorf("scontrol show config timed out after %s: %w", timeout, ctx.Err())
	}
	if err != nil {
		return "", slurmCommandError("scontrol show config", err)
	}
	var cluster string
	for line := range strings.Lines(string(out)) {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "ClusterName" {
			continue
		}
		value = strings.TrimSpace(value)
		if cluster != "" || !singleCluster(value) {
			return "", fmt.Errorf("scontrol show config: invalid or repeated ClusterName %q", value)
		}
		cluster = value
	}
	if cluster == "" {
		return "", fmt.Errorf("scontrol show config: missing ClusterName")
	}
	return cluster, nil
}

// LocalSubmissionCluster is a fallback only for a bare sbatch receipt.
// An explicit target can differ from the cluster serving this login node.
func (s *SLURM) LocalSubmissionCluster(script []byte) (string, error) {
	if os.Getenv("SBATCH_CLUSTERS") != "" || os.Getenv("SLURM_CLUSTERS") != "" || selectsSlurmCluster(script) {
		return "", fmt.Errorf("sbatch returned no cluster for an explicit cluster selection")
	}
	return s.localCluster()
}

func selectsSlurmCluster(script []byte) bool {
	for line := range bytes.Lines(script) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && trimmed[0] != '#' {
			break // sbatch stops reading directives at the first executable line.
		}
		args, ok := bytes.CutPrefix(line, []byte("#SBATCH"))
		if !ok {
			args, ok = bytes.CutPrefix(line, []byte("#SLURM"))
		}
		if ok && hasClusterOption(string(args)) {
			return true
		}
	}
	return false
}

// Inspect option tokens, ignoring comments and quoted text inside values
// such as --job-name="test -M cmb". No shell expansion is performed.
func hasClusterOption(line string) bool {
	var word strings.Builder
	var quote rune
	escaped := false
	for _, c := range line + " " {
		switch {
		case escaped:
			word.WriteRune(c)
			escaped = false
		case c == '\\':
			escaped = true
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case unicode.IsSpace(c) || c == '#':
			key, _, _ := strings.Cut(word.String(), "=")
			// Short flags can be grouped (-vM), and getopt accepts
			// unambiguous abbreviations of long options.
			short := strings.TrimLeft(strings.TrimPrefix(key, "-"), "vqsHkOWX")
			if strings.HasPrefix(key, "-") && strings.HasPrefix(short, "M") ||
				strings.HasPrefix(key, "--cl") && strings.HasPrefix("--clusters", key) {
				return true
			}
			if c == '#' {
				return false
			}
			word.Reset()
		default:
			word.WriteRune(c)
		}
	}
	return quote != 0 // Do not infer a local target from an ambiguous header.
}
