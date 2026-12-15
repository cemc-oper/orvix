package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/cemc-oper/orvix/internal/jobinfo"
	"github.com/cemc-oper/orvix/internal/log"
	"github.com/cemc-oper/orvix/internal/scheduler"
)

var killSignal string

var killCmd = &cobra.Command{
	Use:   "kill <info.yaml>",
	Short: "Kill a running job referenced by a submit-generated info.yaml",
	Long: `Cancel a job using its scheduler and job ID. Slurm cancellation requires
a matching cluster when recorded. Legacy Slurm files without a cluster field
allow cancellation with a warning, so check the submission cluster first.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		p, err := filepath.Abs(args[0])
		if err != nil {
			return fmt.Errorf("resolve path: %w", err)
		}
		log.Debugf("[kill] reading info file: %s", p)

		info, err := jobinfo.Read(p)
		if err != nil {
			return err
		}
		if info.JobID == "" {
			return fmt.Errorf("info %s missing job_id", p)
		}
		log.Debugf("[kill] info: scheduler=%s job_id=%s", info.Scheduler, info.JobID)

		var sig os.Signal
		if killSignal != "" {
			sig, err = scheduler.ParseSignal(killSignal)
			if err != nil {
				return err
			}
			log.Debugf("[kill] using signal %v", sig)
		}

		sched, err := scheduler.ByName(info.Scheduler)
		if err != nil {
			return err
		}
		// Check before entering either the explicit signal or staged cancel path.
		if err := scheduler.CheckCluster(sched, info.JobID, info.Cluster); err != nil {
			return fmt.Errorf("refusing to cancel: %w", err)
		}
		if info.Scheduler == "slurm" && info.Cluster == nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "Warning: no cluster in legacy job info. Cancelling job %s without cluster verification.\n", info.JobID)
		}
		if err := sched.Kill(info.JobID, sig); err != nil {
			return err
		}
		log.Debugf("[kill] killed job %s", info.JobID)
		return nil
	},
}

func init() {
	killCmd.Flags().StringVarP(&killSignal, "signal", "s", "",
		"Signal to send to the job (name like TERM/KILL or number like 15). "+
			"Default: SIGTERM to the job's whole process group for local "+
			"(falls back to the single pid for pre-process-group jobs); "+
			"staged graceful kill for slurm "+
			"(scancel --full --signal=TERM, plain scancel after "+
			"ORVIX_SLURM_KILL_GRACE seconds, default 30; pending jobs "+
			"go straight to plain scancel); scheduler default for donau")
	rootCmd.AddCommand(killCmd)
}
