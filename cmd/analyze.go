package cmd

import (
	"github.com/spf13/cobra"

	"github.com/pgix/pgix/internal/advisor"
	"github.com/pgix/pgix/internal/collector"
	"github.com/pgix/pgix/internal/report"
)

var analyzeOpts struct {
	Source     string
	MaxIndexes int
	MinGain    float64
	Validate   string
	HotLimit   int
	Partial    bool
}

var analyzeCmd = &cobra.Command{
	Use:   "analyze",
	Short: "Recommend missing indexes",
	Long: `analyze reads the workload from pg_stat_statements (or a sampled workload
file), derives index candidates from query predicates, joins and ORDER BY
clauses, scores them with planner statistics and prints a ranked list.

Without pg_stat_statements and without --workload, analyze runs in
table-only mode and reports the tables with the most sequential-scan
pressure. No flag ever creates an index.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := validateFormat("table", "json", "markdown", "sql"); err != nil {
			return err
		}
		return runAnalyze(cmd)
	},
}

func init() {
	f := analyzeCmd.Flags()
	f.StringVar(&analyzeOpts.Source, "source", "auto", "workload source: auto|pss|table")
	f.IntVar(&analyzeOpts.MaxIndexes, "max-indexes", 10, "maximum number of recommendations")
	f.Float64Var(&analyzeOpts.MinGain, "min-gain", 0, "drop recommendations whose score is below this")
	f.StringVar(&analyzeOpts.Validate, "validate", "auto", "validate with hypopg: auto|hypopg|off")
	f.IntVar(&analyzeOpts.HotLimit, "hot-tables", 20, "number of hot tables to show")
	f.BoolVar(&analyzeOpts.Partial, "partial", false, "propose partial indexes when a query pins a column to a literal")
	rootCmd.AddCommand(analyzeCmd)
}

func runAnalyze(cmd *cobra.Command) error {
	if analyzeOpts.Source != "auto" && analyzeOpts.Source != "pss" && analyzeOpts.Source != "table" {
		return exitWith(exitUsage, "unsupported --source %q", analyzeOpts.Source)
	}
	snaps, err := collectAll(cmd.Context(), analyzeOpts.Source == "table")
	if err != nil {
		return err
	}
	r := newReport(report.KindAnalyze, snaps)
	statements := 0
	for _, s := range snaps {
		statements += len(s.Statements)
	}
	if analyzeOpts.Source == "pss" && statements == 0 {
		return exitWith(exitUnusable, "--source pss requested but no pg_stat_statements rows were readable")
	}
	if statements == 0 {
		tableOnlyReport(r, snaps)
		return writeReport(r)
	}
	if err := workloadReport(r, snaps); err != nil {
		return err
	}
	return writeReport(r)
}

// tableOnlyReport fills the report for the mode used when no workload is available.
func tableOnlyReport(r *report.Report, snaps []*collector.Snapshot) {
	r.Mode = "table-only"
	r.HotTables = advisor.HotTables(snaps, opts.MinRows, analyzeOpts.HotLimit)
	r.Warnings = append(r.Warnings, "no query workload available: showing tables with sequential-scan pressure only. Install pg_stat_statements or run `pgix sample` to get index recommendations.")
}

// workloadReport is the query-driven path: parse the workload, derive
// candidates, score them and rank. When the workload yields nothing usable it
// falls back to the table-only view rather than printing an empty report.
func workloadReport(r *report.Report, snaps []*collector.Snapshot) error {
	res := advisor.Missing(snaps, advisor.MissingOptions{
		MinRows:            opts.MinRows,
		MaxRecommendations: analyzeOpts.MaxIndexes,
		MinNet:             analyzeOpts.MinGain,
		Partial:            analyzeOpts.Partial,
		MaxTables:          opts.MaxTables,
	})
	r.Warnings = append(r.Warnings, res.Warnings...)

	if len(res.Recommendations) == 0 {
		r.Mode = "table-only"
		r.HotTables = advisor.HotTables(snaps, opts.MinRows, analyzeOpts.HotLimit)
		r.Warnings = append(r.Warnings,
			"no index candidates scored above the threshold; showing sequential-scan pressure instead")
		return nil
	}

	r.Mode = "heuristic"
	r.Recommendations = res.Recommendations
	// The hot-table list stays useful alongside recommendations: it shows
	// pressure that no candidate addressed.
	r.HotTables = advisor.HotTables(snaps, opts.MinRows, analyzeOpts.HotLimit)
	return nil
}
