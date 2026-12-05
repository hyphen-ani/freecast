package cli

import (
	"bytes"
	"math"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
)

func rl(cpu, mem string) corev1.ResourceList {
	return corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse(cpu),
		corev1.ResourceMemory: resource.MustParse(mem),
	}
}

func policy(name string, phase autoscalingv1alpha1.PolicyPhase, replicas, confidence int32, current, target corev1.ResourceList) autoscalingv1alpha1.CastPolicy {
	r := replicas
	return autoscalingv1alpha1.CastPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "demo", Name: name},
		Spec: autoscalingv1alpha1.CastPolicySpec{
			TargetRef: autoscalingv1alpha1.TargetRef{Kind: "Deployment", Name: name},
			Mode:      autoscalingv1alpha1.ModeRecommend,
		},
		Status: autoscalingv1alpha1.CastPolicyStatus{
			Phase:          phase,
			TargetReplicas: &r,
			Recommendation: &autoscalingv1alpha1.Recommendation{Containers: []autoscalingv1alpha1.ContainerRecommendation{{
				Name: "app", Current: current, Target: target, LowerBound: target, UpperBound: target, Confidence: confidence,
			}}},
		},
	}
}

// demo: two over-provisioned services, one under-provisioned, one still collecting.
func demo() []autoscalingv1alpha1.CastPolicy {
	return []autoscalingv1alpha1.CastPolicy{
		policy("web", autoscalingv1alpha1.PhaseReady, 2, 87, rl("500m", "512Mi"), rl("43m", "93Mi")),
		policy("jvm-api", autoscalingv1alpha1.PhaseReady, 1, 90, rl("500m", "1Gi"), rl("25m", "768Mi")),
		policy("api", autoscalingv1alpha1.PhaseReady, 1, 80, rl("100m", "128Mi"), rl("250m", "256Mi")),
		policy("cache", autoscalingv1alpha1.PhaseCollecting, 1, 20, rl("1", "1Gi"), rl("100m", "200Mi")),
	}
}

func near(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

func TestSummarize(t *testing.T) {
	s := summarize(demo(), 50)

	if len(s.Trusted) != 3 || len(s.Pending) != 1 {
		t.Fatalf("trusted %d, pending %d; want 3 and 1", len(s.Trusted), len(s.Pending))
	}
	// 500m x 2 + 500m + 100m
	if !near(s.CPURequest, 1.6) {
		t.Errorf("CPU request = %v, want 1.6", s.CPURequest)
	}
	// 43m x 2 + 25m + 250m
	if !near(s.CPUTarget, 0.361) {
		t.Errorf("CPU target = %v, want 0.361", s.CPUTarget)
	}
	order := []string{s.Trusted[0].Policy, s.Trusted[1].Policy, s.Trusted[2].Policy}
	if strings.Join(order, ",") != "web,jvm-api,api" {
		t.Errorf("order = %v, want web, jvm-api, api (largest CPU savings first)", order)
	}
	if s.pods() != 4 {
		t.Errorf("pods = %d, want 4", s.pods())
	}
}

func TestMinConfidenceMovesWorkloadsToPending(t *testing.T) {
	s := summarize(demo(), 88) // only jvm-api (90) passes
	if len(s.Trusted) != 1 || s.Trusted[0].Policy != "jvm-api" {
		t.Errorf("trusted = %+v, want only jvm-api", s.Trusted)
	}
}

func TestReportMarkdown(t *testing.T) {
	r := report{
		Scope:        "namespace demo",
		GeneratedAt:  time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC),
		Summary:      summarize(demo(), 50),
		RecentEvents: 3,
		Since:        "7d",
	}
	var buf bytes.Buffer
	if err := writeReportMarkdown(&buf, r, 10); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"# FreeCast waste report",
		"| CPU (cores) | 1.60 | 0.36 | 1.24 (77%) |",
		"| demo/web (Deployment) | 2 | 500m → 43m | 512Mi → 93Mi | 87 |",
		"## Under-provisioned",
		"| demo/api (Deployment) | 100m → 250m | 128Mi → 256Mi |",
		"## Not ready yet",
		"| demo/cache | Collecting | 20 |",
		"3 recommendation changes recorded in the last 7d.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q\n---\n%s", want, out)
		}
	}
}

func TestPatchCommand(t *testing.T) {
	got, err := patchCommand(demo()[0])
	if err != nil {
		t.Fatal(err)
	}
	want := `kubectl -n demo patch deployment web --type=strategic -p '{"spec":{"template":{"spec":{"containers":[{"name":"app","resources":{"requests":{"cpu":"43m","memory":"93Mi"}}}]}}}}'`
	if got != want {
		t.Errorf("patch =\n%s\nwant\n%s", got, want)
	}
}

func TestStatusTable(t *testing.T) {
	var buf bytes.Buffer
	if err := writeStatusTable(&buf, demo(), false, time.Now()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"NAME", "web", "Deployment/web", "500m → 43m", "512Mi → 93Mi", "Collecting"} {
		if !strings.Contains(out, want) {
			t.Errorf("status table is missing %q\n%s", want, out)
		}
	}
}

func TestSimulationTotalsAndSkipped(t *testing.T) {
	var buf bytes.Buffer
	if err := writeSimulation(&buf, demo(), summarize(demo(), 50)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"Across 3 workloads (4 pods): CPU requests 1.60 → 0.36 cores (-77%)",
		"demo/cache: Collecting, confidence 20",
		"Nothing was changed.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("simulation is missing %q\n%s", want, out)
		}
	}
}

func TestFormatting(t *testing.T) {
	cases := map[string]string{
		formatCPU(0.043):            "43m",
		formatCPU(1.6):              "1.60",
		formatCPU(-0.15):            "-150m",
		formatBytes(768 * mib):      "768Mi",
		formatBytes(1.5 * gib):      "1.50Gi",
		formatBytes(-128 * mib):     "-128Mi",
		change(0.5, 0.043):          " (-91%)",
		change(0, 1):                "",
		humanSince(168 * time.Hour): "7d",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestParseSince(t *testing.T) {
	good := map[string]time.Duration{"7d": 168 * time.Hour, "36h": 36 * time.Hour, "90m": 90 * time.Minute}
	for in, want := range good {
		if got, err := parseSince(in); err != nil || got != want {
			t.Errorf("parseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "0d", "-3h", "1.5d"} {
		if _, err := parseSince(bad); err == nil {
			t.Errorf("parseSince(%q): want an error", bad)
		}
	}
}
