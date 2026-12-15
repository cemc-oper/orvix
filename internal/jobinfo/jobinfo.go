// Package jobinfo records submitted-job metadata as a YAML sidecar next to the
// generated script.
package jobinfo

import (
	"fmt"
	"os"
	"os/user"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/cemc-oper/orvix/internal/directive"
)

// JobInfo is the on-disk record of a submitted orvix job.
type JobInfo struct {
	Version         string        `yaml:"version,omitempty"`
	Scheduler       string        `yaml:"scheduler"`
	Cluster         *string       `yaml:"cluster,omitempty"` // nil for legacy files, empty for an unverified submission
	JobID           string        `yaml:"job_id"`
	SubmittedAt     time.Time     `yaml:"submitted_at"`
	ScriptSource    string        `yaml:"script_source"`
	ScriptGenerated string        `yaml:"script_generated"`
	SubmitDir       string        `yaml:"submit_dir,omitempty"`
	Hostname        string        `yaml:"hostname,omitempty"`
	User            string        `yaml:"user,omitempty"`
	SubmitCommand   string        `yaml:"submit_command,omitempty"`
	Directives      []DirectiveKV `yaml:"directives,omitempty"`
}

// UnmarshalYAML keeps an explicitly empty YAML key (cluster: null) distinct
// from a legacy file. Only an absent cluster may skip the Slurm check.
func (info *JobInfo) UnmarshalYAML(node *yaml.Node) error {
	type record JobInfo
	if err := node.Decode((*record)(info)); err != nil {
		return err
	}
	if info.Scheduler == "slurm" && info.Cluster == nil {
		var fields map[string]yaml.Node
		if err := node.Decode(&fields); err != nil {
			return err
		}
		if _, present := fields["cluster"]; present {
			info.Cluster = new(string)
		}
	}
	return nil
}

// CurrentHostUser returns the local identity for submission records and diagnostics.
func CurrentHostUser() (hostname, username string) {
	hostname, _ = os.Hostname()
	if u, err := user.Current(); err == nil {
		username = u.Username
	}
	return hostname, username
}

// DirectiveKV is one parsed `#ORVIX key=value` line, recorded for traceability.
type DirectiveKV struct {
	Key       string `yaml:"key"`
	Value     string `yaml:"value,omitempty"`
	Condition string `yaml:"condition,omitempty"` // e.g. "scheduler=slurm"; empty means unconditional
}

// FromDirectives copies a directive.Set into the YAML-friendly slice form.
func FromDirectives(d *directive.Set) []DirectiveKV {
	if d == nil {
		return nil
	}
	out := make([]DirectiveKV, 0, len(d.Items))
	for _, item := range d.Items {
		dkv := DirectiveKV{Key: item.Key, Value: item.Value}
		if item.ConditionKey != "" {
			dkv.Condition = item.ConditionKey + "=" + item.ConditionValue
		}
		out = append(out, dkv)
	}
	return out
}

// Write serializes info as YAML to path (mode 0644).
func Write(path string, info JobInfo) error {
	data, err := yaml.Marshal(info)
	if err != nil {
		return fmt.Errorf("marshal job info: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Read parses the YAML at path into a JobInfo.
func Read(path string) (JobInfo, error) {
	var info JobInfo
	data, err := os.ReadFile(path)
	if err != nil {
		return info, fmt.Errorf("read %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &info); err != nil {
		return info, fmt.Errorf("parse %s: %w", path, err)
	}
	return info, nil
}
