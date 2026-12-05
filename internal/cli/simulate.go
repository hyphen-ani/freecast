package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
)

type simulateOptions struct {
	minConfidence int32
	output        string
}

func newSimulateCommand(g *globalOptions) *cobra.Command {
	o := &simulateOptions{}
	cmd := &cobra.Command{
		Use:   "simulate",
		Short: "Show what would change if every recommendation were applied now",
		Long: "Compares today's requests with the recommendations, per container and in total.\n" +
			"Nothing is changed in the cluster. Use -o patch to print kubectl commands\n" +
			"you can review and apply yourself.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if o.output != "table" && o.output != "patch" {
				return fmt.Errorf("unknown output %q: use table or patch", o.output)
			}
			s, err := g.connect()
			if err != nil {
				return err
			}
			policies, err := s.policies(cmd.Context())
			if err != nil {
				return err
			}
			sum := summarize(policies, o.minConfidence)
			if o.output == "patch" {
				return writePatches(cmd.OutOrStdout(), policies, sum)
			}
			return writeSimulation(cmd.OutOrStdout(), policies, sum)
		},
	}
	cmd.Flags().Int32Var(&o.minConfidence, "min-confidence", 50, "Skip recommendations below this confidence (0-100)")
	cmd.Flags().StringVarP(&o.output, "output", "o", "table", "Output format: table or patch")
	return cmd
}

func trustedSet(s summary) map[string]bool {
	set := make(map[string]bool, len(s.Trusted))
	for _, w := range s.Trusted {
		set[w.Name()] = true
	}
	return set
}

func writeSimulation(w io.Writer, policies []autoscalingv1alpha1.CastPolicy, s summary) error {
	if len(s.Trusted) == 0 {
		fmt.Fprintf(w, "No recommendations are ready yet (minimum confidence %d).\n", s.MinConfidence)
	} else {
		trusted := trustedSet(s)
		tw := newTable(w)
		fmt.Fprintln(tw, "WORKLOAD\tCONTAINER\tPODS\tCPU REQUEST\tMEMORY REQUEST")
		for _, p := range policies {
			if !trusted[p.Namespace+"/"+p.Name] {
				continue
			}
			wl := toWorkload(p)
			for _, c := range p.Status.Recommendation.Containers {
				fmt.Fprintf(tw, "%s/%s\t%s\t%d\t%s\t%s\n",
					p.Namespace, wl.Target, c.Name, wl.Replicas,
					containerChange(c, corev1.ResourceCPU, formatCPU),
					containerChange(c, corev1.ResourceMemory, formatBytes))
			}
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		fmt.Fprintf(w, "\nAcross %d workloads (%d pods): CPU requests %s cores%s, memory requests %s%s.\n",
			len(s.Trusted), s.pods(),
			arrow(cores(s.CPURequest), cores(s.CPUTarget)), change(s.CPURequest, s.CPUTarget),
			arrow(formatBytes(s.MemRequest), formatBytes(s.MemTarget)), change(s.MemRequest, s.MemTarget))
	}

	if len(s.Pending) > 0 {
		fmt.Fprintf(w, "\nSkipped (not ready, or confidence below %d):\n", s.MinConfidence)
		for _, wl := range s.Pending {
			fmt.Fprintln(w, "  "+pendingLine(wl))
		}
	}
	fmt.Fprintln(w, "\nNothing was changed. Use -o patch to get kubectl commands you can review and apply yourself.")
	return nil
}

func pendingLine(wl workload) string {
	state := string(wl.Phase)
	if state == "" {
		state = string(autoscalingv1alpha1.PhasePending)
	}
	if wl.HasRecommendation {
		state += fmt.Sprintf(", confidence %d", wl.Confidence)
	}
	line := wl.Name() + ": " + state
	if wl.Note != "" {
		line += " (" + wl.Note + ")"
	}
	return line
}

func containerChange(c autoscalingv1alpha1.ContainerRecommendation, name corev1.ResourceName, format func(float64) string) string {
	tgt, _ := quantity(c.Target, name)
	cur, ok := quantity(c.Current, name)
	if !ok {
		return arrow("none", format(tgt))
	}
	return arrow(format(cur), format(tgt)) + change(cur, tgt)
}

func writePatches(w io.Writer, policies []autoscalingv1alpha1.CastPolicy, s summary) error {
	fmt.Fprintln(w, "# Review before applying. Each patch restarts the workload's pods,")
	fmt.Fprintln(w, "# and a request above a container's limit will be rejected.")
	trusted := trustedSet(s)
	n := 0
	for _, p := range policies {
		if !trusted[p.Namespace+"/"+p.Name] {
			continue
		}
		line, err := patchCommand(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "\n# %s/%s\n%s\n", p.Namespace, p.Name, line)
		n++
	}
	if n == 0 {
		fmt.Fprintf(w, "\n# No recommendations are ready yet (minimum confidence %d).\n", s.MinConfidence)
	}
	return nil
}

// patchCommand builds a kubectl strategic-merge patch that sets each
// container's requests to the recommended target.
func patchCommand(p autoscalingv1alpha1.CastPolicy) (string, error) {
	containers := make([]map[string]any, 0, len(p.Status.Recommendation.Containers))
	for _, c := range p.Status.Recommendation.Containers {
		requests := map[string]string{}
		for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
			if q, ok := c.Target[name]; ok {
				requests[string(name)] = q.String()
			}
		}
		containers = append(containers, map[string]any{
			"name":      c.Name,
			"resources": map[string]any{"requests": requests},
		})
	}
	body := map[string]any{"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": containers}}}}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("kubectl -n %s patch %s %s --type=strategic -p '%s'",
		p.Namespace, strings.ToLower(p.Spec.TargetRef.Kind), p.Spec.TargetRef.Name, raw), nil
}
