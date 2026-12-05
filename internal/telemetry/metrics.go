package telemetry

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	corev1 "k8s.io/api/core/v1"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
)

const (
	labelNamespace = "namespace"
	labelPolicy    = "policy"
)

var (
	containerLabels = []string{labelNamespace, labelPolicy, "target_kind", "target", "container"}
	boundLabels     = append(append([]string{}, containerLabels...), "bound")
	policyLabels    = []string{labelNamespace, labelPolicy}

	recommendationCPU = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "recommendation_cpu_cores",
		Help:      "Recommended CPU request per container, in cores. bound is target, lower or upper.",
	}, boundLabels)

	recommendationMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "recommendation_memory_bytes",
		Help:      "Recommended memory request per container, in bytes. bound is target, lower or upper.",
	}, boundLabels)

	requestCPU = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "request_cpu_cores",
		Help:      "CPU request per container in the target's pod spec, in cores.",
	}, containerLabels)

	requestMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "request_memory_bytes",
		Help:      "Memory request per container in the target's pod spec, in bytes.",
	}, containerLabels)

	confidence = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "recommendation_confidence",
		Help:      "Confidence in the recommendation, 0 to 100.",
	}, []string{labelNamespace, labelPolicy, "container"})

	phase = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "policy_phase",
		Help:      "1 for the policy's current phase, 0 for the others.",
	}, []string{labelNamespace, labelPolicy, "phase"})

	savingsCPU = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "potential_savings_cpu_cores",
		Help:      "CPU request freed across all replicas if the recommendation were applied. Negative means under-provisioned.",
	}, policyLabels)

	savingsMemory = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "potential_savings_memory_bytes",
		Help:      "Memory request freed across all replicas if the recommendation were applied. Negative means under-provisioned.",
	}, policyLabels)

	eventsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "cast_events_total",
		Help:      "CastEvents created, by type.",
	}, []string{labelNamespace, "type"})

	queryDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: brand.MetricsNamespace,
		Name:      "metrics_query_duration_seconds",
		Help:      "Duration of usage history queries to the metrics backend.",
		Buckets:   prometheus.DefBuckets,
	}, []string{"query", "result"})

	// perPolicy are the gauges holding series for a single policy.
	perPolicy = []*prometheus.GaugeVec{
		recommendationCPU, recommendationMemory, requestCPU, requestMemory,
		confidence, phase, savingsCPU, savingsMemory,
	}

	phases = []autoscalingv1alpha1.PolicyPhase{
		autoscalingv1alpha1.PhasePending, autoscalingv1alpha1.PhaseCollecting,
		autoscalingv1alpha1.PhaseReady, autoscalingv1alpha1.PhaseFailed,
	}
)

func init() {
	ctrlmetrics.Registry.MustRegister(
		recommendationCPU, recommendationMemory, requestCPU, requestMemory,
		confidence, phase, savingsCPU, savingsMemory, eventsTotal, queryDuration,
	)
}

// Observe publishes a policy's status as metrics, replacing its old series,
// so containers that disappeared leave no stale data behind.
func Observe(p *autoscalingv1alpha1.CastPolicy) {
	Forget(p.Namespace, p.Name)
	ns, name := p.Namespace, p.Name

	for _, ph := range phases {
		v := 0.0
		if p.Status.Phase == ph {
			v = 1
		}
		phase.WithLabelValues(ns, name, string(ph)).Set(v)
	}

	rec := p.Status.Recommendation
	if rec == nil {
		return
	}
	replicas := 1.0
	if p.Status.TargetReplicas != nil {
		replicas = float64(*p.Status.TargetReplicas)
	}

	kind, target := p.Spec.TargetRef.Kind, p.Spec.TargetRef.Name
	var cpuSaved, memSaved float64
	for _, c := range rec.Containers {
		labels := []string{ns, name, kind, target, c.Name}
		setBounds(recommendationCPU, labels, c, corev1.ResourceCPU)
		setBounds(recommendationMemory, labels, c, corev1.ResourceMemory)
		confidence.WithLabelValues(ns, name, c.Name).Set(float64(c.Confidence))

		if req, ok := value(c.Current, corev1.ResourceCPU); ok {
			requestCPU.WithLabelValues(labels...).Set(req)
			if tgt, ok := value(c.Target, corev1.ResourceCPU); ok {
				cpuSaved += (req - tgt) * replicas
			}
		}
		if req, ok := value(c.Current, corev1.ResourceMemory); ok {
			requestMemory.WithLabelValues(labels...).Set(req)
			if tgt, ok := value(c.Target, corev1.ResourceMemory); ok {
				memSaved += (req - tgt) * replicas
			}
		}
	}
	savingsCPU.WithLabelValues(ns, name).Set(cpuSaved)
	savingsMemory.WithLabelValues(ns, name).Set(memSaved)
}

// Forget deletes every per-policy series, for example when a policy is deleted.
func Forget(namespace, policy string) {
	l := prometheus.Labels{labelNamespace: namespace, labelPolicy: policy}
	for _, g := range perPolicy {
		g.DeletePartialMatch(l)
	}
}

// EventRecorded counts a created CastEvent.
func EventRecorded(namespace string, t autoscalingv1alpha1.EventType) {
	eventsTotal.WithLabelValues(namespace, string(t)).Inc()
}

// ObserveQuery records how long a metrics query took and whether it failed.
func ObserveQuery(query string, d time.Duration, err error) {
	result := "success"
	if err != nil {
		result = "error"
	}
	queryDuration.WithLabelValues(query, result).Observe(d.Seconds())
}

func setBounds(g *prometheus.GaugeVec, labels []string, c autoscalingv1alpha1.ContainerRecommendation, r corev1.ResourceName) {
	bounds := map[string]corev1.ResourceList{"target": c.Target, "lower": c.LowerBound, "upper": c.UpperBound}
	for bound, rl := range bounds {
		if v, ok := value(rl, r); ok {
			g.WithLabelValues(append(append([]string{}, labels...), bound)...).Set(v)
		}
	}
}

func value(rl corev1.ResourceList, name corev1.ResourceName) (float64, bool) {
	q, ok := rl[name]
	if !ok {
		return 0, false
	}
	return q.AsApproximateFloat64(), true
}
