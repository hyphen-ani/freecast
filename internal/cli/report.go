package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
)

type reportOptions struct {
	minConfidence int32
	since         string
	output        string
	top           int
}

func newReportCommand(g *globalOptions) *cobra.Command {
	o := &reportOptions{}
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Summarise how much CPU and memory is requested but not needed",
		Long: "Writes a report you can paste into an issue, a doc or a chat: totals,\n" +
			"the biggest opportunities, under-provisioned workloads and policies that\n" +
			"are not ready yet.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			since, err := parseSince(o.since)
			if err != nil {
				return err
			}
			if o.output != "markdown" && o.output != "json" {
				return fmt.Errorf("unknown output %q: use markdown or json", o.output)
			}
			s, err := g.connect()
			if err != nil {
				return err
			}
			policies, err := s.policies(cmd.Context())
			if err != nil {
				return err
			}
			events, err := s.events(cmd.Context())
			if err != nil {
				return err
			}

			now := time.Now()
			r := report{
				Scope:        s.scope(),
				GeneratedAt:  now.UTC(),
				Summary:      summarize(policies, o.minConfidence),
				RecentEvents: countSince(events, now.Add(-since)),
				Since:        humanSince(since),
			}
			if o.output == "json" {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(r)
			}
			return writeReportMarkdown(cmd.OutOrStdout(), r, o.top)
		},
	}
	f := cmd.Flags()
	f.Int32Var(&o.minConfidence, "min-confidence", 50, "Leave out recommendations below this confidence (0-100)")
	f.StringVar(&o.since, "since", "7d", "Window for the activity section, like 7d or 36h")
	f.StringVarP(&o.output, "output", "o", "markdown", "Output format: markdown or json")
	f.IntVar(&o.top, "top", 10, "How many workloads to list as biggest opportunities")
	return cmd
}

type report struct {
	Scope        string    `json:"scope"`
	GeneratedAt  time.Time `json:"generatedAt"`
	Summary      summary   `json:"summary"`
	RecentEvents int       `json:"recentEvents"`
	Since        string    `json:"since"`
}

func countSince(events []autoscalingv1alpha1.CastEvent, from time.Time) int {
	n := 0
	for _, e := range events {
		if !e.CreationTimestamp.Time.Before(from) {
			n++
		}
	}
	return n
}

func mdEscape(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

func writeReportMarkdown(w io.Writer, r report, top int) error {
	s := r.Summary
	var b strings.Builder

	fmt.Fprintf(&b, "# %s waste report\n\n", brand.DisplayName)
	fmt.Fprintf(&b, "Scope: %s. Generated %s. %d workloads with confident recommendations (%d pods).\n\n",
		r.Scope, r.GeneratedAt.Format("2006-01-02 15:04 UTC"), len(s.Trusted), s.pods())

	if len(s.Trusted) == 0 {
		fmt.Fprintf(&b, "No recommendations are ready yet (minimum confidence %d). "+
			"Give %s more time to collect data, or lower --min-confidence.\n\n", s.MinConfidence, brand.DisplayName)
	} else {
		b.WriteString("## Summary\n\n")
		b.WriteString("| | Requested | Recommended | Could free |\n| --- | ---: | ---: | ---: |\n")
		fmt.Fprintf(&b, "| CPU (cores) | %s | %s | %s (%.0f%%) |\n",
			cores(s.CPURequest), cores(s.CPUTarget), cores(s.CPUSavings()), percent(s.CPUSavings(), s.CPURequest))
		fmt.Fprintf(&b, "| Memory | %s | %s | %s (%.0f%%) |\n\n",
			formatBytes(s.MemRequest), formatBytes(s.MemTarget), formatBytes(s.MemSavings()), percent(s.MemSavings(), s.MemRequest))

		var over, under []workload
		for _, wl := range s.Trusted {
			if wl.CPUSavings() > 0 || wl.MemSavings() > 0 {
				over = append(over, wl)
			}
			if wl.CPUSavings() < 0 || wl.MemSavings() < 0 {
				under = append(under, wl)
			}
		}

		if len(over) > 0 {
			b.WriteString("## Biggest opportunities\n\n")
			b.WriteString("| Workload | Pods | CPU per pod | Memory per pod | Confidence |\n| --- | ---: | --- | --- | ---: |\n")
			for i, wl := range over {
				if i == top {
					break
				}
				fmt.Fprintf(&b, "| %s (%s) | %d | %s | %s | %d |\n", wl.Name(), wl.Kind, wl.Replicas,
					arrow(formatCPU(wl.PodCPURequest), formatCPU(wl.PodCPUTarget)),
					arrow(formatBytes(wl.PodMemRequest), formatBytes(wl.PodMemTarget)), wl.Confidence)
			}
			b.WriteString("\n")
		}

		if len(under) > 0 {
			b.WriteString("## Under-provisioned\n\n")
			b.WriteString("These workloads use more than they request. Raising their requests makes scheduling and eviction safer.\n\n")
			b.WriteString("| Workload | CPU per pod | Memory per pod |\n| --- | --- | --- |\n")
			for _, wl := range under {
				fmt.Fprintf(&b, "| %s (%s) | %s | %s |\n", wl.Name(), wl.Kind,
					arrow(formatCPU(wl.PodCPURequest), formatCPU(wl.PodCPUTarget)),
					arrow(formatBytes(wl.PodMemRequest), formatBytes(wl.PodMemTarget)))
			}
			b.WriteString("\n")
		}
	}

	if len(s.Pending) > 0 {
		b.WriteString("## Not ready yet\n\n")
		b.WriteString("| Workload | Phase | Confidence | Note |\n| --- | --- | ---: | --- |\n")
		for _, wl := range s.Pending {
			phase, conf := string(wl.Phase), "-"
			if phase == "" {
				phase = string(autoscalingv1alpha1.PhasePending)
			}
			if wl.HasRecommendation {
				conf = fmt.Sprint(wl.Confidence)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", wl.Name(), phase, conf, mdEscape(wl.Note))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Activity\n\n")
	fmt.Fprintf(&b, "%d recommendation changes recorded in the last %s.\n\n", r.RecentEvents, r.Since)

	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "Totals are requests summed across all replicas. Recommendations use p95 CPU and peak memory "+
		"with headroom by default, and never go below a container's JVM or Go memory floor. "+
		"This version of %s only recommends: nothing was changed.\n", brand.DisplayName)

	_, err := io.WriteString(w, b.String())
	return err
}
