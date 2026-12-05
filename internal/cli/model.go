package cli

import (
	"cmp"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
)

// workload is one policy's recommendation, summed over its containers.
// Only containers with a request count, the same rule the
// potential_savings metrics use, so CLI and dashboard always agree.
type workload struct {
	Namespace         string                          `json:"namespace"`
	Policy            string                          `json:"policy"`
	Kind              string                          `json:"kind"`
	Target            string                          `json:"target"`
	Phase             autoscalingv1alpha1.PolicyPhase `json:"phase"`
	Replicas          int32                           `json:"replicas"`
	Confidence        int32                           `json:"confidence"`
	HasRecommendation bool                            `json:"hasRecommendation"`

	// Per pod.
	PodCPURequest float64 `json:"podCpuRequestCores"`
	PodCPUTarget  float64 `json:"podCpuRecommendedCores"`
	PodMemRequest float64 `json:"podMemoryRequestBytes"`
	PodMemTarget  float64 `json:"podMemoryRecommendedBytes"`

	// Across all replicas.
	CPURequest float64 `json:"cpuRequestCores"`
	CPUTarget  float64 `json:"cpuRecommendedCores"`
	MemRequest float64 `json:"memoryRequestBytes"`
	MemTarget  float64 `json:"memoryRecommendedBytes"`

	Unrequested []string `json:"containersWithoutRequests,omitempty"`
	Note        string   `json:"note,omitempty"`
}

func (w workload) Name() string        { return w.Namespace + "/" + w.Policy }
func (w workload) CPUSavings() float64 { return w.CPURequest - w.CPUTarget }
func (w workload) MemSavings() float64 { return w.MemRequest - w.MemTarget }

func toWorkload(p autoscalingv1alpha1.CastPolicy) workload {
	w := workload{
		Namespace: p.Namespace,
		Policy:    p.Name,
		Kind:      p.Spec.TargetRef.Kind,
		Target:    p.Spec.TargetRef.Name,
		Phase:     p.Status.Phase,
		Replicas:  1,
	}
	if p.Status.TargetReplicas != nil {
		w.Replicas = *p.Status.TargetReplicas
	}
	if c := meta.FindStatusCondition(p.Status.Conditions, autoscalingv1alpha1.ConditionReady); c != nil {
		w.Note = c.Message
	}

	rec := p.Status.Recommendation
	if rec == nil || len(rec.Containers) == 0 {
		return w
	}
	w.HasRecommendation = true
	w.Confidence = 100
	for _, c := range rec.Containers {
		w.Confidence = min(w.Confidence, c.Confidence)
		cpuReq, hasCPU := quantity(c.Current, corev1.ResourceCPU)
		memReq, hasMem := quantity(c.Current, corev1.ResourceMemory)
		cpuTgt, _ := quantity(c.Target, corev1.ResourceCPU)
		memTgt, _ := quantity(c.Target, corev1.ResourceMemory)
		if !hasCPU || !hasMem {
			w.Unrequested = append(w.Unrequested, c.Name)
		}
		if hasCPU {
			w.PodCPURequest += cpuReq
			w.PodCPUTarget += cpuTgt
		}
		if hasMem {
			w.PodMemRequest += memReq
			w.PodMemTarget += memTgt
		}
	}
	reps := float64(w.Replicas)
	w.CPURequest, w.CPUTarget = w.PodCPURequest*reps, w.PodCPUTarget*reps
	w.MemRequest, w.MemTarget = w.PodMemRequest*reps, w.PodMemTarget*reps
	return w
}

// summary splits workloads into trusted (counted) and pending (listed only).
type summary struct {
	Trusted       []workload `json:"workloads"`
	Pending       []workload `json:"notReady"`
	CPURequest    float64    `json:"cpuRequestCores"`
	CPUTarget     float64    `json:"cpuRecommendedCores"`
	MemRequest    float64    `json:"memoryRequestBytes"`
	MemTarget     float64    `json:"memoryRecommendedBytes"`
	MinConfidence int32      `json:"minConfidence"`
}

func (s summary) CPUSavings() float64 { return s.CPURequest - s.CPUTarget }
func (s summary) MemSavings() float64 { return s.MemRequest - s.MemTarget }

func (s summary) pods() int32 {
	var n int32
	for _, w := range s.Trusted {
		n += w.Replicas
	}
	return n
}

// summarize trusts a recommendation that exists, is not Failed and meets
// minConfidence. Trusted workloads are sorted by CPU savings, largest first.
func summarize(policies []autoscalingv1alpha1.CastPolicy, minConfidence int32) summary {
	s := summary{MinConfidence: minConfidence}
	for _, p := range policies {
		w := toWorkload(p)
		if !w.HasRecommendation || w.Phase == autoscalingv1alpha1.PhaseFailed || w.Confidence < minConfidence {
			s.Pending = append(s.Pending, w)
			continue
		}
		s.Trusted = append(s.Trusted, w)
		s.CPURequest += w.CPURequest
		s.CPUTarget += w.CPUTarget
		s.MemRequest += w.MemRequest
		s.MemTarget += w.MemTarget
	}
	slices.SortStableFunc(s.Trusted, func(a, b workload) int {
		return cmp.Compare(b.CPUSavings(), a.CPUSavings())
	})
	return s
}
