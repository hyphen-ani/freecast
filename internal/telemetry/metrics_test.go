package telemetry

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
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

// policy mirrors the demo's web Deployment: 2 replicas, 500m/512Mi requested.
func policy() *autoscalingv1alpha1.CastPolicy {
	replicas := int32(2)
	return &autoscalingv1alpha1.CastPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "demo", Name: "web"},
		Spec: autoscalingv1alpha1.CastPolicySpec{
			TargetRef: autoscalingv1alpha1.TargetRef{Kind: "Deployment", Name: "web"},
		},
		Status: autoscalingv1alpha1.CastPolicyStatus{
			Phase:          autoscalingv1alpha1.PhaseReady,
			TargetReplicas: &replicas,
			Recommendation: &autoscalingv1alpha1.Recommendation{Containers: []autoscalingv1alpha1.ContainerRecommendation{{
				Name:       "app",
				Current:    rl("500m", "512Mi"),
				Target:     rl("43m", "93Mi"),
				LowerBound: rl("30m", "80Mi"),
				UpperBound: rl("60m", "110Mi"),
				Confidence: 87,
			}}},
		},
	}
}

func near(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

func TestObserve(t *testing.T) {
	Observe(policy())
	defer Forget("demo", "web")

	labels := []string{"demo", "web", "Deployment", "web", "app"}
	checks := []struct {
		name string
		got  float64
		want float64
	}{
		{"cpu target", testutil.ToFloat64(recommendationCPU.WithLabelValues(append(labels, "target")...)), 0.043},
		{"cpu upper", testutil.ToFloat64(recommendationCPU.WithLabelValues(append(labels, "upper")...)), 0.060},
		{"memory target", testutil.ToFloat64(recommendationMemory.WithLabelValues(append(labels, "target")...)), 93 * 1024 * 1024},
		{"cpu request", testutil.ToFloat64(requestCPU.WithLabelValues(labels...)), 0.5},
		{"confidence", testutil.ToFloat64(confidence.WithLabelValues("demo", "web", "app")), 87},
		{"phase Ready", testutil.ToFloat64(phase.WithLabelValues("demo", "web", "Ready")), 1},
		{"phase Collecting", testutil.ToFloat64(phase.WithLabelValues("demo", "web", "Collecting")), 0},
		// (0.5 - 0.043) cores x 2 replicas
		{"cpu savings", testutil.ToFloat64(savingsCPU.WithLabelValues("demo", "web")), 0.914},
		// (512 - 93) MiB x 2 replicas
		{"memory savings", testutil.ToFloat64(savingsMemory.WithLabelValues("demo", "web")), 419 * 2 * 1024 * 1024},
	}
	for _, c := range checks {
		if !near(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestForgetRemovesAllSeries(t *testing.T) {
	Observe(policy())
	Forget("demo", "web")
	for _, g := range perPolicy {
		if n := testutil.CollectAndCount(g); n != 0 {
			t.Errorf("%d series left after Forget", n)
		}
	}
}

func TestNoRecommendationOnlyPublishesPhase(t *testing.T) {
	p := policy()
	p.Status.Phase = autoscalingv1alpha1.PhaseCollecting
	p.Status.Recommendation = nil
	Observe(p)
	defer Forget("demo", "web")

	if n := testutil.CollectAndCount(recommendationCPU); n != 0 {
		t.Errorf("recommendation series = %d, want 0", n)
	}
	if got := testutil.ToFloat64(phase.WithLabelValues("demo", "web", "Collecting")); got != 1 {
		t.Errorf("Collecting = %v, want 1", got)
	}
}

func TestObserveQuery(t *testing.T) {
	ObserveQuery("cpu", 120*time.Millisecond, nil)
	ObserveQuery("cpu", 30*time.Second, errors.New("timeout"))
	if n := testutil.CollectAndCount(queryDuration); n < 2 {
		t.Errorf("query series = %d, want at least 2 (success and error)", n)
	}
}
