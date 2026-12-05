package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
)

const (
	mib = 1 << 20
	gib = 1 << 30
)

func quantity(rl corev1.ResourceList, name corev1.ResourceName) (float64, bool) {
	q, ok := rl[name]
	if !ok {
		return 0, false
	}
	return q.AsApproximateFloat64(), true
}

// qstr prints a quantity the way Kubernetes would, or "-" when unset.
func qstr(rl corev1.ResourceList, name corev1.ResourceName) string {
	q, ok := rl[name]
	if !ok {
		return "-"
	}
	return q.String()
}

// formatCPU prints cores as millicores below 1 core: 0.043 -> 43m, 1.6 -> 1.60.
func formatCPU(cores float64) string {
	sign := ""
	if cores < 0 {
		sign, cores = "-", -cores
	}
	if cores < 1 {
		return fmt.Sprintf("%s%.0fm", sign, cores*1000)
	}
	return fmt.Sprintf("%s%.2f", sign, cores)
}

// cores prints a plain number of cores: 1.6 -> 1.60.
func cores(v float64) string { return fmt.Sprintf("%.2f", v) }

// formatBytes prints MiB below 1 GiB, GiB above: 768Mi, 1.50Gi.
func formatBytes(b float64) string {
	sign := ""
	if b < 0 {
		sign, b = "-", -b
	}
	if b >= gib {
		return fmt.Sprintf("%s%.2fGi", sign, b/gib)
	}
	return fmt.Sprintf("%s%.0fMi", sign, b/mib)
}

func arrow(from, to string) string { return from + " → " + to }

// change prints the relative change, e.g. " (-91%)". Empty when from is 0.
func change(from, to float64) string {
	if from == 0 {
		return ""
	}
	return fmt.Sprintf(" (%+.0f%%)", (to-from)/from*100)
}

func percent(part, whole float64) float64 {
	if whole == 0 {
		return 0
	}
	return 100 * part / whole
}

func age(t *metav1.Time, now time.Time) string {
	if t == nil {
		return "-"
	}
	return duration.HumanDuration(now.Sub(t.Time))
}

// parseSince accepts Go durations (36h, 90m) and whole days (7d).
func parseSince(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid duration %q: use values like 7d or 36h", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q: use values like 7d or 36h", s)
	}
	return d, nil
}

// humanSince prints 168h as 7d and anything else as Go does.
func humanSince(d time.Duration) string {
	if d%(24*time.Hour) == 0 {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	return d.String()
}

func newTable(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
}
