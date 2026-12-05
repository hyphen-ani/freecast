package recommend

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/metrics"
)

// Defaults used when a policy leaves a field unset.
const (
	defaultCPUPercentile    = autoscalingv1alpha1.P95
	defaultCPUHeadroom      = 15
	defaultMemoryPercentile = autoscalingv1alpha1.PMax
	defaultMemoryHeadroom   = 20
	defaultHalfLife         = 24 * time.Hour
)

var quantiles = map[autoscalingv1alpha1.Percentile]float64{
	autoscalingv1alpha1.P50:  0.50,
	autoscalingv1alpha1.P90:  0.90,
	autoscalingv1alpha1.P95:  0.95,
	autoscalingv1alpha1.P99:  0.99,
	autoscalingv1alpha1.PMax: 1,
}

// Input is everything Compute needs. It holds no Kubernetes client,
// so the maths can be tested without a cluster.
type Input struct {
	Spec       autoscalingv1alpha1.RightsizingSpec
	Containers []corev1.Container
	CPU        metrics.Usage
	Memory     metrics.Usage
	Now        time.Time
}

// Result is a computed recommendation plus the facts behind it.
type Result struct {
	// Containers with enough data, in pod spec order.
	Containers []autoscalingv1alpha1.ContainerRecommendation
	// Inputs are the numbers used, for CastEvents. Example: "app.cpu.p95": "312m".
	Inputs map[string]string
	// Reasons holds one plain-language line per container.
	Reasons []string
	// Confidence is the lowest container confidence, 0 when none has data.
	Confidence int32
	// Samples is the total number of samples used.
	Samples int
}

// Compute turns usage into per-container recommendations.
func Compute(in Input) (Result, error) {
	halfLife := defaultHalfLife
	if in.Spec.HalfLife != nil && in.Spec.HalfLife.Duration > 0 {
		halfLife = in.Spec.HalfLife.Duration
	}
	cpu := settingsFor(in.Spec.CPU, defaultCPUPercentile, defaultCPUHeadroom)
	mem := settingsFor(in.Spec.Memory, defaultMemoryPercentile, defaultMemoryHeadroom)

	res := Result{Inputs: map[string]string{}, Confidence: 100}
	for _, c := range in.Containers {
		if len(in.Spec.Containers) > 0 && !slices.Contains(in.Spec.Containers, c.Name) {
			continue
		}
		cpuHist, err := fill(CPUHistogram, in.CPU[c.Name], in.Now, halfLife)
		if err != nil {
			return Result{}, err
		}
		memHist, err := fill(MemoryHistogram, in.Memory[c.Name], in.Now, halfLife)
		if err != nil {
			return Result{}, err
		}
		if cpuHist.IsEmpty() || memHist.IsEmpty() {
			res.Reasons = append(res.Reasons, fmt.Sprintf("%s: no usage samples yet", c.Name))
			continue
		}

		floor := MemoryFloorFor(c, in.Spec.Runtime)
		rec, reason := recommendContainer(c, cpuHist, memHist, cpu, mem, floor, res.Inputs)
		res.Containers = append(res.Containers, rec)
		res.Reasons = append(res.Reasons, reason)
		res.Confidence = min(res.Confidence, rec.Confidence)
		res.Samples += cpuHist.Count() + memHist.Count()
	}
	if len(res.Containers) == 0 {
		res.Confidence = 0
	}
	return res, nil
}

// SignificantChange reports whether any container's target moved by more
// than threshold (0.10 means 10%), or containers were added or removed.
func SignificantChange(prev, next []autoscalingv1alpha1.ContainerRecommendation, threshold float64) bool {
	if len(prev) != len(next) {
		return true
	}
	old := make(map[string]corev1.ResourceList, len(prev))
	for _, c := range prev {
		old[c.Name] = c.Target
	}
	for _, c := range next {
		before, ok := old[c.Name]
		if !ok {
			return true
		}
		for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
			a, b := before[name], c.Target[name]
			if relativeChange(a.AsApproximateFloat64(), b.AsApproximateFloat64()) > threshold {
				return true
			}
		}
	}
	return false
}

// resourceSettings is one ResourcePolicy with defaults applied.
type resourceSettings struct {
	label       autoscalingv1alpha1.Percentile
	quantile    float64 // 1 means the maximum
	headroomPct int32
	min, max    *resource.Quantity
}

func settingsFor(p autoscalingv1alpha1.ResourcePolicy, defPct autoscalingv1alpha1.Percentile, defHeadroom int32) resourceSettings {
	label := p.Percentile
	if label == "" {
		label = defPct
	}
	headroom := defHeadroom
	if p.HeadroomPercent != nil {
		headroom = *p.HeadroomPercent
	}
	return resourceSettings{label: label, quantile: quantiles[label], headroomPct: headroom, min: p.Min, max: p.Max}
}

func (s resourceSettings) base(h *Histogram) float64 {
	if s.quantile >= 1 {
		return h.Max()
	}
	return h.Percentile(s.quantile)
}

func (s resourceSettings) withHeadroom(v float64) float64 {
	return v * (1 + float64(s.headroomPct)/100)
}

func (s resourceSettings) clamp(v float64) float64 {
	if s.min != nil {
		v = math.Max(v, s.min.AsApproximateFloat64())
	}
	if s.max != nil {
		v = math.Min(v, s.max.AsApproximateFloat64())
	}
	return v
}

func recommendContainer(
	c corev1.Container, cpuH, memH *Histogram, cpu, mem resourceSettings,
	floor MemoryFloor, inputs map[string]string,
) (autoscalingv1alpha1.ContainerRecommendation, string) {
	cpuBase := cpu.base(cpuH)
	cpuTarget := cpu.clamp(cpu.withHeadroom(cpuBase))
	cpuLower := math.Min(cpu.clamp(cpuH.Percentile(0.5)), cpuTarget)
	cpuUpper := math.Max(cpu.clamp(cpu.withHeadroom(cpuH.Max())), cpuTarget)

	floorBytes := float64(floor.Bytes)
	memBase := mem.base(memH)
	memRaw := mem.withHeadroom(memBase)
	memTarget := mem.clamp(math.Max(memRaw, floorBytes))
	memLower := math.Min(mem.clamp(math.Max(memH.Percentile(0.5), floorBytes)), memTarget)
	memUpper := math.Max(mem.clamp(math.Max(mem.withHeadroom(memH.Max()), floorBytes)), memTarget)

	rec := autoscalingv1alpha1.ContainerRecommendation{
		Name:       c.Name,
		Current:    currentRequests(c),
		Target:     resources(cpuTarget, memTarget),
		LowerBound: resources(cpuLower, memLower),
		UpperBound: resources(cpuUpper, memUpper),
		Confidence: min(Confidence(cpuH), Confidence(memH)),
	}

	inputs[c.Name+".cpu."+string(cpu.label)] = milliString(cpuBase)
	inputs[c.Name+".memory."+string(mem.label)] = bytesString(memBase)
	inputs[c.Name+".samples"] = strconv.Itoa(cpuH.Count())
	inputs[c.Name+".runtime"] = string(floor.Runtime)

	reason := fmt.Sprintf("%s: CPU %s %s + %d%% = %s; memory %s %s + %d%% = %s",
		c.Name,
		cpu.label, milliString(cpuBase), cpu.headroomPct, milliString(cpuTarget),
		mem.label, bytesString(memBase), mem.headroomPct, bytesString(memRaw))
	if floorBytes > memRaw {
		reason += fmt.Sprintf(", raised to %s by the runtime floor (%s)", formatBytes(floor.Bytes), floor.Reason)
	}
	if mem.max != nil && floorBytes > mem.max.AsApproximateFloat64() {
		reason += fmt.Sprintf("; warning: memory max %s is below the runtime floor", mem.max.String())
	}
	return rec, reason
}

func fill(opts HistogramOptions, samples []metrics.Sample, now time.Time, halfLife time.Duration) (*Histogram, error) {
	h, err := NewHistogram(opts)
	if err != nil {
		return nil, err
	}
	for _, s := range samples {
		h.Add(s.Value, DecayWeight(s.Time, now, halfLife), s.Time)
	}
	return h, nil
}

func currentRequests(c corev1.Container) corev1.ResourceList {
	out := corev1.ResourceList{}
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		if q, ok := c.Resources.Requests[name]; ok {
			out[name] = q.DeepCopy()
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resources(cores, bytes float64) corev1.ResourceList {
	return corev1.ResourceList{
		corev1.ResourceCPU:    *resource.NewMilliQuantity(ceilMilli(cores), resource.DecimalSI),
		corev1.ResourceMemory: *resource.NewQuantity(ceilMiBFloat(bytes), resource.BinarySI),
	}
}

// ceilMilli rounds cores up to whole millicores. The small epsilon stops
// float noise (345.0000001) from rounding up a whole extra millicore.
func ceilMilli(cores float64) int64 { return int64(math.Ceil(cores*1000 - 1e-6)) }

// ceilMiBFloat rounds bytes up to whole MiB, with the same epsilon.
func ceilMiBFloat(b float64) int64 { return int64(math.Ceil(b/mi-1e-9)) * mi }

func milliString(cores float64) string {
	return resource.NewMilliQuantity(ceilMilli(cores), resource.DecimalSI).String()
}

func bytesString(b float64) string { return formatBytes(ceilMiBFloat(b)) }

func relativeChange(a, b float64) float64 {
	if a == 0 {
		if b == 0 {
			return 0
		}
		return math.Inf(1)
	}
	return math.Abs(b-a) / a
}
