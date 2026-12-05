package recommend

import (
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/metrics"
)

// series returns constant samples every step over the last d.
func series(now time.Time, d time.Duration, v float64) []metrics.Sample {
	var out []metrics.Sample
	for ts := now.Add(-d); !ts.After(now); ts = ts.Add(5 * time.Minute) {
		out = append(out, metrics.Sample{Time: ts, Value: v})
	}
	return out
}

func requests(cpu, mem string) corev1.ResourceRequirements {
	return corev1.ResourceRequirements{Requests: corev1.ResourceList{
		corev1.ResourceCPU:    resource.MustParse(cpu),
		corev1.ResourceMemory: resource.MustParse(mem),
	}}
}

func assertQty(t *testing.T, rl corev1.ResourceList, name corev1.ResourceName, want string) {
	t.Helper()
	got := rl[name]
	w := resource.MustParse(want)
	if got.Cmp(w) != 0 {
		t.Errorf("%s = %s, want %s", name, got.String(), want)
	}
}

// baseInput: one container using a steady 0.3 cores and 600Mi for 3 days.
func baseInput(now time.Time) Input {
	return Input{
		Containers: []corev1.Container{{Name: "app", Image: "nginx:1.27", Resources: requests("1", "2Gi")}},
		CPU:        metrics.Usage{"app": series(now, 72*time.Hour, 0.3)},
		Memory:     metrics.Usage{"app": series(now, 72*time.Hour, 600*mi)},
		Now:        now,
	}
}

func TestComputeDefaults(t *testing.T) {
	res, err := Compute(baseInput(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 {
		t.Fatalf("containers = %d, want 1", len(res.Containers))
	}
	rec := res.Containers[0]

	assertQty(t, rec.Target, corev1.ResourceCPU, "345m")     // p95 0.3 + 15%
	assertQty(t, rec.Target, corev1.ResourceMemory, "720Mi") // max 600Mi + 20%
	assertQty(t, rec.Current, corev1.ResourceCPU, "1")       // copied from requests
	assertQty(t, rec.Current, corev1.ResourceMemory, "2Gi")

	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		lo, tgt, hi := rec.LowerBound[name], rec.Target[name], rec.UpperBound[name]
		if lo.Cmp(tgt) > 0 || tgt.Cmp(hi) > 0 {
			t.Errorf("%s bounds out of order: lower %s, target %s, upper %s", name, lo.String(), tgt.String(), hi.String())
		}
	}
	if res.Confidence != 100 {
		t.Errorf("confidence = %d, want 100 after 3 days", res.Confidence)
	}
	if res.Inputs["app.cpu.p95"] != "300m" {
		t.Errorf("inputs = %v, want app.cpu.p95 = 300m", res.Inputs)
	}
}

func TestComputeAppliesJVMFloor(t *testing.T) {
	in := baseInput(time.Now())
	in.Containers[0].Image = "eclipse-temurin:21"
	in.Containers[0].Args = []string{"-Xmx1g", "-jar", "app.jar"}

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertQty(t, res.Containers[0].Target, corev1.ResourceMemory, "1408Mi")
	if !strings.Contains(res.Reasons[0], "runtime floor") {
		t.Errorf("reason %q should mention the runtime floor", res.Reasons[0])
	}
}

func TestComputeRespectsMinMax(t *testing.T) {
	in := baseInput(time.Now())
	maxCPU := resource.MustParse("200m")
	minMem := resource.MustParse("1Gi")
	in.Spec.CPU.Max = &maxCPU
	in.Spec.Memory.Min = &minMem

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertQty(t, res.Containers[0].Target, corev1.ResourceCPU, "200m")
	assertQty(t, res.Containers[0].Target, corev1.ResourceMemory, "1Gi")
}

func TestComputeCustomPercentileAndHeadroom(t *testing.T) {
	in := baseInput(time.Now())
	zero := int32(0)
	in.Spec.Memory = autoscalingv1alpha1.ResourcePolicy{Percentile: autoscalingv1alpha1.P95, HeadroomPercent: &zero}

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertQty(t, res.Containers[0].Target, corev1.ResourceMemory, "600Mi")
}

func TestComputeSkipsContainersWithoutData(t *testing.T) {
	in := baseInput(time.Now())
	in.Containers = append(in.Containers, corev1.Container{Name: "sidecar", Image: "envoy"})

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 || res.Containers[0].Name != "app" {
		t.Fatalf("containers = %+v, want only app", res.Containers)
	}
	if !strings.Contains(strings.Join(res.Reasons, "; "), "sidecar: no usage samples yet") {
		t.Errorf("reasons %v should mention the sidecar", res.Reasons)
	}
}

func TestComputeContainerFilter(t *testing.T) {
	now := time.Now()
	in := baseInput(now)
	in.Containers = append(in.Containers, corev1.Container{Name: "sidecar", Image: "envoy"})
	in.CPU["sidecar"] = series(now, 72*time.Hour, 0.05)
	in.Memory["sidecar"] = series(now, 72*time.Hour, 50*mi)
	in.Spec.Containers = []string{"app"}

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 || res.Containers[0].Name != "app" {
		t.Fatalf("containers = %+v, want only app", res.Containers)
	}
}

func TestComputeNoDataAtAll(t *testing.T) {
	now := time.Now()
	in := baseInput(now)
	in.CPU, in.Memory = metrics.Usage{}, metrics.Usage{}

	res, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 0 || res.Confidence != 0 {
		t.Errorf("got %d containers, confidence %d; want 0 and 0", len(res.Containers), res.Confidence)
	}
}

func TestSignificantChange(t *testing.T) {
	rec := func(name, cpu, mem string) autoscalingv1alpha1.ContainerRecommendation {
		return autoscalingv1alpha1.ContainerRecommendation{Name: name, Target: requests(cpu, mem).Requests}
	}
	base := []autoscalingv1alpha1.ContainerRecommendation{rec("app", "345m", "720Mi")}

	cases := []struct {
		name string
		next []autoscalingv1alpha1.ContainerRecommendation
		want bool
	}{
		{"same", []autoscalingv1alpha1.ContainerRecommendation{rec("app", "345m", "720Mi")}, false},
		{"small CPU move, 4%", []autoscalingv1alpha1.ContainerRecommendation{rec("app", "360m", "720Mi")}, false},
		{"big CPU move, 16%", []autoscalingv1alpha1.ContainerRecommendation{rec("app", "400m", "720Mi")}, true},
		{"big memory move", []autoscalingv1alpha1.ContainerRecommendation{rec("app", "345m", "1Gi")}, true},
		{"container added", append(base, rec("sidecar", "10m", "32Mi")), true},
		{"container renamed", []autoscalingv1alpha1.ContainerRecommendation{rec("web", "345m", "720Mi")}, true},
	}
	for _, c := range cases {
		if got := SignificantChange(base, c.next, 0.10); got != c.want {
			t.Errorf("%s: SignificantChange = %v, want %v", c.name, got, c.want)
		}
	}
}
