package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/cemc-oper/orvix/internal/jobinfo"
	"github.com/cemc-oper/orvix/internal/log"
	"github.com/cemc-oper/orvix/internal/scheduler"
)

var statusFormat string

// statusJSON is the machine-readable output of `status --format json`.
// State is the normalized scheduler-agnostic state; RawState keeps the
// scheduler-native string for forensics.
type statusJSON struct {
	JobID     string `json:"job_id"`
	Scheduler string `json:"scheduler"`
	State     string `json:"state"`
	RawState  string `json:"raw_state"`
	Terminal  bool   `json:"terminal"`
	Started   *bool  `json:"started"` // nil means the submission history is inconclusive.
}

func newStatusJSON(info *jobinfo.JobInfo, raw string, normalized scheduler.JobState) statusJSON {
	return statusJSON{
		JobID:     info.JobID,
		Scheduler: info.Scheduler,
		State:     string(normalized),
		RawState:  raw,
		Terminal:  normalized.IsTerminal(),
	}
}

var statusCmd = &cobra.Command{
	Use:   "status <info.yaml>",
	Short: "Query job status from a submit-generated info.yaml",
	Long: `Query a job once. Empty states are displayed as UNKNOWN in text mode.
For Slurm jobs with cluster metadata, a different local cluster produces
UNKNOWN and a warning. If the cluster cannot be verified, the command fails.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if statusFormat != "text" && statusFormat != "json" {
			return fmt.Errorf("unknown --format %q (want text or json)", statusFormat)
		}

		p, err := filepath.Abs(args[0])
		if err != nil {
			return fmt.Errorf("resolve path: %w", err)
		}
		log.Debugf("[status] reading info file: %s", p)

		info, err := jobinfo.Read(p)
		if err != nil {
			return err
		}
		if info.JobID == "" {
			return fmt.Errorf("info %s missing job_id", p)
		}
		log.Debugf("[status] info: scheduler=%s job_id=%s", info.Scheduler, info.JobID)
		if debugEnabled {
			host, user := jobinfo.CurrentHostUser()
			log.Debugf("[status] submit_host=%s submit_user=%s query_host=%s query_user=%s", info.Hostname, info.User, host, user)
		}

		sched, err := scheduler.ByName(info.Scheduler)
		if err != nil {
			return err
		}
		var st string
		if err := scheduler.CheckCluster(sched, info.JobID, info.Cluster); err != nil {
			var mismatch *scheduler.ClusterMismatchError
			if !errors.As(err, &mismatch) {
				return err
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %v. Run orvix status on %q.\n", mismatch, mismatch.Submitted)
		} else {
			st, err = sched.Status(info.JobID)
			if err != nil {
				return err
			}
		}
		log.Debugf("[status] raw state: %q", st)

		if statusFormat == "json" {
			state := scheduler.NormalizeJobState(sched, info.JobID, st)
			out := newStatusJSON(&info, st, state)
			if backend, ok := sched.(scheduler.StartReporter); ok && state != scheduler.StateUnknown {
				out.Started = backend.Started(info, state)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
		}
		if strings.TrimSpace(st) == "" {
			st = string(scheduler.StateUnknown)
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), st)
		return err
	},
}

func init() {
	statusCmd.Flags().StringVar(&statusFormat, "format", "text",
		"output format: text (raw scheduler state or UNKNOWN if empty) or json (includes normalized state and nullable started)")
	rootCmd.AddCommand(statusCmd)
}
