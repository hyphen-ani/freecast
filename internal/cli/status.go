package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
)

func newStatusCommand(g *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "status [policy]",
		Short: "Show policies and their recommendations",
		Long: "Lists every CastPolicy with its phase, confidence and CPU and memory per pod.\n" +
			"With a policy name, shows each container's recommendation, the conditions\n" +
			"and the reason behind the latest recommendation.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := g.connect()
			if err != nil {
				return err
			}
			if len(args) == 1 {
				if s.namespace == "" {
					return fmt.Errorf("choose a namespace with -n to show a single policy")
				}
				return showPolicy(cmd.Context(), cmd.OutOrStdout(), s, args[0], time.Now())
			}
			policies, err := s.policies(cmd.Context())
			if err != nil {
				return err
			}
			return writeStatusTable(cmd.OutOrStdout(), policies, s.namespace == "", time.Now())
		},
	}
}

func writeStatusTable(w io.Writer, policies []autoscalingv1alpha1.CastPolicy, allNamespaces bool, now time.Time) error {
	if len(policies) == 0 {
		_, err := fmt.Fprintln(w, "No CastPolicies found.")
		return err
	}
	tw := newTable(w)
	if allNamespaces {
		fmt.Fprint(tw, "NAMESPACE\t")
	}
	fmt.Fprintln(tw, "NAME\tTARGET\tPHASE\tCONFIDENCE\tCPU PER POD\tMEMORY PER POD\tUPDATED")

	for _, p := range policies {
		wl := toWorkload(p)
		phase := string(p.Status.Phase)
		if phase == "" {
			phase = string(autoscalingv1alpha1.PhasePending)
		}
		if p.Annotations[brand.AnnotationPaused] == "true" {
			phase += " (paused)"
		}
		conf, cpu, mem := "-", "-", "-"
		if wl.HasRecommendation {
			conf = fmt.Sprint(wl.Confidence)
			cpu, mem = "no requests", "no requests"
			if wl.PodCPURequest > 0 {
				cpu = arrow(formatCPU(wl.PodCPURequest), formatCPU(wl.PodCPUTarget))
			}
			if wl.PodMemRequest > 0 {
				mem = arrow(formatBytes(wl.PodMemRequest), formatBytes(wl.PodMemTarget))
			}
		}
		if allNamespaces {
			fmt.Fprintf(tw, "%s\t", p.Namespace)
		}
		fmt.Fprintf(tw, "%s\t%s/%s\t%s\t%s\t%s\t%s\t%s\n",
			p.Name, wl.Kind, wl.Target, phase, conf, cpu, mem, age(p.Status.LastRecommendationTime, now))
	}
	return tw.Flush()
}

func showPolicy(ctx context.Context, w io.Writer, s *session, name string, now time.Time) error {
	var p autoscalingv1alpha1.CastPolicy
	if err := s.client.Get(ctx, client.ObjectKey{Namespace: s.namespace, Name: name}, &p); err != nil {
		return friendly(err)
	}
	wl := toWorkload(p)

	phase := string(p.Status.Phase)
	if wl.HasRecommendation {
		phase += fmt.Sprintf(" (confidence %d)", wl.Confidence)
	}
	fmt.Fprintf(w, "Policy:   %s/%s\n", p.Namespace, p.Name)
	fmt.Fprintf(w, "Target:   %s/%s (%d replicas)\n", wl.Kind, wl.Target, wl.Replicas)
	fmt.Fprintf(w, "Mode:     %s\n", p.Spec.Mode)
	fmt.Fprintf(w, "Phase:    %s\n", phase)
	if p.Annotations[brand.AnnotationPaused] == "true" {
		fmt.Fprintf(w, "Paused:   yes (%s)\n", brand.AnnotationPaused)
	}
	fmt.Fprintf(w, "Updated:  %s ago\n", age(p.Status.LastRecommendationTime, now))

	if rec := p.Status.Recommendation; rec != nil && len(rec.Containers) > 0 {
		fmt.Fprintln(w)
		tw := newTable(w)
		fmt.Fprintln(tw, "CONTAINER\tCPU NOW\tCPU TARGET\tCPU RANGE\tMEMORY NOW\tMEMORY TARGET\tMEMORY RANGE\tCONFIDENCE")
		for _, c := range rec.Containers {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s to %s\t%s\t%s\t%s to %s\t%d\n",
				c.Name,
				qstr(c.Current, corev1.ResourceCPU), qstr(c.Target, corev1.ResourceCPU),
				qstr(c.LowerBound, corev1.ResourceCPU), qstr(c.UpperBound, corev1.ResourceCPU),
				qstr(c.Current, corev1.ResourceMemory), qstr(c.Target, corev1.ResourceMemory),
				qstr(c.LowerBound, corev1.ResourceMemory), qstr(c.UpperBound, corev1.ResourceMemory),
				c.Confidence)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	if len(p.Status.Conditions) > 0 {
		fmt.Fprintln(w, "\nConditions:")
		tw := newTable(w)
		for _, c := range p.Status.Conditions {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", c.Type, c.Status, c.Reason, c.Message)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}

	events, err := s.events(ctx)
	if err != nil {
		return err
	}
	var last *autoscalingv1alpha1.CastEvent
	for i := range events {
		e := &events[i]
		if e.Spec.PolicyRef != p.Name {
			continue
		}
		if last == nil || e.CreationTimestamp.After(last.CreationTimestamp.Time) {
			last = e
		}
	}
	if last != nil {
		fmt.Fprintf(w, "\nLast event: %s (%s ago)\n  %s\n",
			last.Name, age(&last.CreationTimestamp, now), last.Spec.Reason)
	}
	return nil
}
