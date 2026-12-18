package scheduler

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cemc-oper/orvix/internal/directive"
)

func mustParse(t *testing.T, src string) *directive.Set {
	t.Helper()
	set, err := directive.ParseWithOverride([]byte(src), "donau")
	require.NoError(t, err, "parse error")
	return set
}

func TestDonauPreambleSimpleMappings(t *testing.T) {
	src := `#!/bin/bash
#ORVIX job-name=myjob
#ORVIX output=/tmp/out.log
#ORVIX error=/tmp/err.log
#ORVIX nodes=4
#ORVIX ntasks-per-node=8
#ORVIX queue=operation
#ORVIX account=operation
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)

	want := []string{
		"#DSUB -n myjob",
		"#DSUB -oo /tmp/out.log",
		"#DSUB -eo /tmp/err.log",
		"#DSUB -nn 4",
		"#DSUB -tpn 8",
		"#DSUB -q operation",
		"#DSUB -A operation",
	}
	assert.Equal(t, want, lines)
}

func TestDonauPreambleLogPaths(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"forecast.%j", "forecast.%J"},
		{"%j%j", "%J%J"},
		{"%%j", "%%j"},
		{"%%%j", "%%%J"},
		{"%%%%j", "%%%%j"},
		{"logs/%J.%04j.%A_%a.%I.%U.%G", "logs/%J.%04j.%A_%a.%I.%U.%G"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			set := mustParse(t, "#ORVIX output="+tc.path+".out\n#ORVIX error="+tc.path+".err\n")
			lines, err := (&Donau{}).PreambleFor(set)
			require.NoError(t, err)
			assert.Equal(t, []string{"#DSUB -oo " + tc.want + ".out", "#DSUB -eo " + tc.want + ".err"}, lines)
			assert.Equal(t, tc.path+".out", set.Get("output"))
			assert.Equal(t, tc.path+".err", set.Get("error"))
		})
	}
}

func TestDonauPreambleProjectApplicationCombined(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "both project and application",
			src: `#!/bin/bash
#ORVIX project=105-00-02
#ORVIX application=GRAPES
`,
			want: []string{`#DSUB -d "105-00-02:GRAPES"`},
		},
		{
			name: "only project",
			src: `#!/bin/bash
#ORVIX project=105-00-02
`,
			want: []string{`#DSUB -d "105-00-02"`},
		},
		{
			name: "only application",
			src: `#!/bin/bash
#ORVIX application=GRAPES
`,
			want: []string{`#DSUB -d "GRAPES"`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := mustParse(t, tc.src)
			d := &Donau{}
			got, err := d.PreambleFor(set)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDonauPreambleResourceLine(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "cpus-per-task only",
			src: `#!/bin/bash
#ORVIX cpus-per-task=2
`,
			want: []string{`#DSUB -R "cpu=2"`},
		},
		{
			name: "memory only",
			src: `#!/bin/bash
#ORVIX memory=256
`,
			want: []string{`#DSUB -R "mem=256"`},
		},
		{
			name: "both cpus-per-task and memory",
			src: `#!/bin/bash
#ORVIX cpus-per-task=2
#ORVIX memory=256
`,
			want: []string{`#DSUB -R "cpu=2;mem=256"`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := mustParse(t, tc.src)
			d := &Donau{}
			got, err := d.PreambleFor(set)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDonauPreambleExclusive(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "bare exclusive",
			src: `#!/bin/bash
#ORVIX exclusive
`,
			want: []string{"#DSUB --exclusive"},
		},
		{
			name: "exclusive with value",
			src: `#!/bin/bash
#ORVIX exclusive=job
`,
			want: []string{"#DSUB --exclusive job"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := mustParse(t, tc.src)
			d := &Donau{}
			got, err := d.PreambleFor(set)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDonauPreambleTime(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "pure seconds",
			src: `#!/bin/bash
#ORVIX time=88000
`,
			want: "#DSUB -T 88000",
		},
		{
			name: "HH:MM:SS",
			src: `#!/bin/bash
#ORVIX time=01:00:00
`,
			want: "#DSUB -T 3600",
		},
		{
			name: "MM:SS",
			src: `#!/bin/bash
#ORVIX time=05:30
`,
			want: "#DSUB -T 330",
		},
		{
			name: "duration string 8h",
			src: `#!/bin/bash
#ORVIX time=8h
`,
			want: "#DSUB -T 8h",
		},
		{
			name: "duration string 1h30m",
			src: `#!/bin/bash
#ORVIX time=1h30m
`,
			want: "#DSUB -T 1h30m",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := mustParse(t, tc.src)
			d := &Donau{}
			got, err := d.PreambleFor(set)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, tc.want, got[0])
		})
	}
}

func TestDonauPreambleSkipsNtasks(t *testing.T) {
	src := `#!/bin/bash
#ORVIX ntasks=64
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)
	assert.Empty(t, lines, "expected 0 lines for ntasks-only")
}

func TestDonauPreambleJobType(t *testing.T) {
	src := `#!/bin/bash
#ORVIX job-type=cosched
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)
	assert.Equal(t, []string{"#DSUB --job_type cosched"}, lines)
}

func TestDonauPreambleNodelistQuoted(t *testing.T) {
	src := `#!/bin/bash
#ORVIX nodelist=rp_cme001-418
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)
	assert.Equal(t, []string{"#DSUB -pn 'rp_cme001-418'"}, lines)
}

func TestDonauPreambleFullParallel(t *testing.T) {
	// Simulates the directives needed to reproduce parallel.sh preamble.
	src := `#!/bin/bash
#ORVIX scheduler=donau
#ORVIX job-name=fcst
#ORVIX output=/g1/u/op_meso/OPER/ECFOUT/cma_meso_1km_v6_0_am/cold/00/model/fcst.1
#ORVIX error=/g1/u/op_meso/OPER/ECFOUT/cma_meso_1km_v6_0_am/cold/00/model/fcst.1.err
#ORVIX nodes=192
#ORVIX ntasks-per-node=120
#ORVIX cpus-per-task=1
#ORVIX queue=operation
#ORVIX account=operation
#ORVIX exclusive=job
#ORVIX time=8h
#ORVIX job-type=cosched
#ORVIX nodelist=rp_cme001-418
#ORVIX project=105-00-02
#ORVIX application=GRAPES
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)

	// Build a set for quick membership checks.
	have := make(map[string]bool)
	for _, l := range lines {
		have[l] = true
	}

	mustHave := []string{
		"#DSUB -n fcst",
		"#DSUB -oo /g1/u/op_meso/OPER/ECFOUT/cma_meso_1km_v6_0_am/cold/00/model/fcst.1",
		"#DSUB -eo /g1/u/op_meso/OPER/ECFOUT/cma_meso_1km_v6_0_am/cold/00/model/fcst.1.err",
		"#DSUB -nn 192",
		"#DSUB -tpn 120",
		`#DSUB -R "cpu=1"`,
		"#DSUB -q operation",
		"#DSUB -A operation",
		"#DSUB --exclusive job",
		"#DSUB -T 8h",
		"#DSUB --job_type cosched",
		"#DSUB -pn 'rp_cme001-418'",
		`#DSUB -d "105-00-02:GRAPES"`,
	}
	for _, w := range mustHave {
		assert.True(t, have[w], "missing expected line: %s", w)
	}

	// Ensure ntasks is NOT present (it has no Donau equivalent).
	for _, l := range lines {
		assert.NotContains(t, l, "ntasks", "unexpected ntasks line: %s", l)
	}
}

func TestDonauPreambleSerial(t *testing.T) {
	// Simulates the directives needed to reproduce serial.sh preamble.
	src := `#!/bin/bash
#ORVIX scheduler=donau
#ORVIX job-name=radqc_9002
#ORVIX output=/g3/op_meso/OPER/ECFOUT/obs_1h_am/02/get_RADAR/mosaic/mosaic/radqc/part1/radqc_9002.1
#ORVIX error=/g3/op_meso/OPER/ECFOUT/obs_1h_am/02/get_RADAR/mosaic/mosaic/radqc/part1/radqc_9002.1.err
#ORVIX nodes=1
#ORVIX cpus-per-task=1
#ORVIX queue=root.largemem_op
#ORVIX account=root.largemem
#ORVIX time=88000
#ORVIX job-type=cosched
#ORVIX project=105-00-02
#ORVIX application=GRAPES
`
	set := mustParse(t, src)
	d := &Donau{}
	lines, err := d.PreambleFor(set)
	require.NoError(t, err)

	have := make(map[string]bool)
	for _, l := range lines {
		have[l] = true
	}

	mustHave := []string{
		"#DSUB -n radqc_9002",
		"#DSUB -nn 1",
		`#DSUB -R "cpu=1"`,
		"#DSUB -q root.largemem_op",
		"#DSUB -A root.largemem",
		"#DSUB -T 88000",
		"#DSUB --job_type cosched",
		`#DSUB -d "105-00-02:GRAPES"`,
	}
	for _, w := range mustHave {
		assert.True(t, have[w], "missing expected line: %s", w)
	}
}

func TestDonauStatusReadJobSummary(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", `[[ $# == 1 && "$1" == 15214152 ]] || exit 255
printf '%s\n' "$JOB_SUMMARY"`)
	const header = "JOB_ID              JOB_NAME        USER            JOB_STATE       QUEUE           ACCOUNT         SUBMIT_NODE     JOB_CREATE_TIME"
	const row = "15214152            orvix-hpc-test* oper_xp         SUCCEEDED       root.normal     root.normal     login-e03       2026/12/08 05:18:28"
	for _, tc := range []struct{ name, summary, want string }{
		{"sc5", header + "\n" + row, "SUCCEEDED"},
		{"spaces in the job name", header + "\n" + strings.Replace(row, "orvix-hpc-test*", "forecast test  ", 1), "SUCCEEDED"},
		{"job running during retry", "JOB_ID JOB_STATE\n15214151 FAILED\n15214152 RUNNING", "RUNNING"},
		{"two projected columns", "JOB_ID  JOB_STATE\n15214152  PENDING", "PENDING"},
		{"alternate summary header", "ID\tNAME\tSTATE\n15214152\ttest\tFAILED", "FAILED"},
		{"unknown raw state", "JOB_ID JOB_STATE\n15214152 NEW_STATE", "NEW_STATE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JOB_SUMMARY", tc.summary)
			state, err := (&Donau{}).Status("15214152")
			require.NoError(t, err)
			assert.Equal(t, tc.want, state)
		})
	}
}

func TestDonauStatusLegacyState(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", `if [[ "$*" != "-L 42.0" ]]; then exit 1; fi
printf '%s\n' 'STATE_REASON pending resources' 'STATE WAITING'`)
	state, err := (&Donau{}).Status("42")
	require.NoError(t, err)
	assert.Equal(t, "WAITING", state)
}

func TestDonauStatusMissingJob(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", `if [[ "$*" == "-L 42.0" ]]; then
    printf '%s\n' 'TASK_STATE SUCCEEDED' 'EXIT_CODE 0' 'TRACE_MESSAGE:' '    STATE FAILED' '[JOB_FINISH] Job 42 state is from RUNNING to SUCCEEDED.'
else
    printf '%s\n' 'JOB_ID JOB_STATE' '421 SUCCEEDED' '42.0 SUCCEEDED' 'JOB_ID              JOB_NAME        USER            JOB_STATE' '42                  test run FAILED'
fi`)
	state, err := (&Donau{}).Status("42")
	require.ErrorContains(t, err, "42")
	assert.Empty(t, state)
}

func TestDonauStatusReportsCommandErrors(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", `echo 'Query denied' >&2; exit 255`)
	_, err := (&Donau{}).Status("42")
	require.ErrorContains(t, err, "djob 42")
	assert.ErrorContains(t, err, "Query denied")
	assert.ErrorContains(t, err, "exit status 255")
}

func TestDonauStatusRejectsOptionAsJobID(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", "exit 1")
	_, err := (&Donau{}).Status("-T42")
	require.Error(t, err)
	assert.Empty(t, stub.calls(t))
}

func TestDonauNormalizeState(t *testing.T) {
	cases := []struct {
		raw  string
		want JobState
	}{
		{"RUNNING", StateRunning},
		{"running", StateRunning},
		{"PENDING", StatePending},
		{"WAITING", StatePending},
		{"QUEUED", StatePending},
		{"COMPLETED", StateCompleted},
		{"SUCCEEDED", StateCompleted},
		{"DONE", StateCompleted},
		{"FINISHED", StateCompleted},
		{"FAILED", StateFailed},
		{"FAILURE", StateFailed},
		{"ABORTED", StateFailed},
		{"BOOT_FAIL", StateFailed},
		{"NODE_FAIL", StateFailed},
		{"OUT_OF_MEMORY", StateFailed},
		{"OOM", StateFailed},
		{"CANCELLED", StateCancelled},
		{"CANCELED", StateCancelled},
		{"TIMEOUT", StateTimeout},
		{"UNKNOWN", StateUnknown},
		{"whatever", StateUnknown},
	}

	d := &Donau{}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got := d.NormalizeState(tc.raw)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDonauJobFailureReason(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", `[[ "$*" == "-L 15217409.0" && -n "$DJOB_DETAIL" ]] || exit 255
printf '%s\n' "$DJOB_DETAIL"`)
	const trace = "TASK_STATE FAILED\nTRACE_MESSAGE:\n"
	const record = "      2026/12/08 07:10:09    :    "
	const killed = record + "[JOB_FINISH] Job 15217409 state is from RUNNING to FAILED, reason: job terminated by user.\n"
	const failed = record + "[JOB_FINISH] Job 15217409 state is from RUNNING to FAILED, reason: job build failed.\n"
	const control = record + "[JOB_CTRL] oper_xp terminate job 15217409 for the 1st time.\n"
	const exit = "EXIT_CODE 10003\nEXIT_MESSAGE Job was terminated by oper_xp\n"
	for _, tc := range []struct {
		name, detail string
		want         JobState
	}{
		{"SC5 user termination", trace + control + killed + exit, StateCancelled},
		{"application failure", trace + failed, StateFailed},
		{"only a terminate request", trace + control + exit, StateFailed},
		{"only task exit fields", exit, StateFailed},
		{"other job", trace + strings.ReplaceAll(killed, "15217409", "152174090"), StateFailed},
		{"previous attempt", trace + killed + failed, StateFailed},
		{"retry started", trace + killed + record + "[JOB_RETRY] Job 15217409 will retry", StateFailed},
		{"text outside trace", trace + failed + exit + killed, StateFailed},
		{"query unavailable", "", StateFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DJOB_DETAIL", tc.detail)
			assert.Equal(t, tc.want, NormalizeJobState(&Donau{}, "15217409", "FAILED"))
		})
	}
}

func TestDonauNonFailureSkipsDetailedQuery(t *testing.T) {
	stub := newStubBin(t)
	stub.add(t, "djob", "exit 1")
	assert.Equal(t, StateRunning, NormalizeJobState(&Donau{}, "42", "RUNNING"))
	assert.Equal(t, StateCompleted, NormalizeJobState(&Donau{}, "42", "SUCCEEDED"))
	assert.Empty(t, stub.calls(t))
}

func TestDonauPartialAndEmptyResources(t *testing.T) {
	for _, tc := range []struct {
		name, values string
		want         []string
	}{
		{"all blank", "", nil},
		{"cpu and project", "#ORVIX cpus-per-task=4\n#ORVIX project=demo\n",
			[]string{`#DSUB -R "cpu=4"`, `#DSUB -d "demo"`}},
		{"memory and application", "#ORVIX memory=0\n#ORVIX application=forecast\n",
			[]string{`#DSUB -R "mem=0"`, `#DSUB -d "forecast"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := mustParse(t, tc.values+`#ORVIX cpus-per-task=
#ORVIX memory=' '
#ORVIX project=
#ORVIX application=""
#ORVIX exclusive=
`)
			lines, err := (&Donau{}).PreambleFor(set)
			require.NoError(t, err)
			assert.Equal(t, tc.want, lines)
		})
	}
}
