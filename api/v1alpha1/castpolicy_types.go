package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// PolicyMode controls what FreeCast may do with the target.
// v0.1 supports Off and Recommend; the Auto modes arrive in v0.2.
// +kubebuilder:validation:Enum=Off;Recommend
type PolicyMode string

const (
	// ModeOff keeps the policy but stops all work on the target.
	ModeOff PolicyMode = "Off"
	// ModeRecommend computes recommendations and writes them to status only.
	ModeRecommend PolicyMode = "Recommend"
)

// Percentile selects the point of the usage distribution that sizes a resource.
// +kubebuilder:validation:Enum=p50;p90;p95;p99;max
type Percentile string

const (
	P50  Percentile = "p50"
	P90  Percentile = "p90"
	P95  Percentile = "p95"
	P99  Percentile = "p99"
	PMax Percentile = "max"
)

// Runtime tells FreeCast how a container manages memory, so a
// recommendation never cuts below what the runtime itself reserves.
// +kubebuilder:validation:Enum=auto;jvm;go;none
type Runtime string

const (
	RuntimeAuto Runtime = "auto"
	RuntimeJVM  Runtime = "jvm"
	RuntimeGo   Runtime = "go"
	RuntimeNone Runtime = "none"
)

// PolicyPhase is a one-word summary of where a policy stands.
// +kubebuilder:validation:Enum=Pending;Collecting;Ready;Failed
type PolicyPhase string

const (
	PhasePending    PolicyPhase = "Pending"
	PhaseCollecting PolicyPhase = "Collecting"
	PhaseReady      PolicyPhase = "Ready"
	PhaseFailed     PolicyPhase = "Failed"
)

// Condition types set on CastPolicy.status.conditions.
const (
	ConditionReady            = "Ready"
	ConditionTargetFound      = "TargetFound"
	ConditionMetricsAvailable = "MetricsAvailable"
)

// TargetRef identifies the workload a policy manages.
type TargetRef struct {
	// APIVersion of the target. Only apps/v1 is supported today.
	// +kubebuilder:default="apps/v1"
	// +kubebuilder:validation:Enum="apps/v1"
	// +optional
	APIVersion string `json:"apiVersion,omitempty"`

	// Kind of the target.
	// +kubebuilder:validation:Enum=Deployment;StatefulSet;DaemonSet
	Kind string `json:"kind"`

	// Name of the target, in the same namespace as the policy.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}

// ResourcePolicy sizes one resource (CPU or memory).
// Unset fields fall back to per-resource defaults in the controller:
// CPU p95 + 15% headroom, memory max + 20% headroom.
type ResourcePolicy struct {
	// Percentile of observed usage to size from.
	// +optional
	Percentile Percentile `json:"percentile,omitempty"`

	// HeadroomPercent is added on top of the chosen percentile.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=200
	// +optional
	HeadroomPercent *int32 `json:"headroomPercent,omitempty"`

	// Min is the lowest request FreeCast will ever recommend.
	// +optional
	Min *resource.Quantity `json:"min,omitempty"`

	// Max is the highest request FreeCast will ever recommend.
	// +optional
	Max *resource.Quantity `json:"max,omitempty"`
}

// RightsizingSpec configures CPU and memory recommendations.
type RightsizingSpec struct {
	// CPU sizing rules.
	// +optional
	CPU ResourcePolicy `json:"cpu,omitempty"`

	// Memory sizing rules.
	// +optional
	Memory ResourcePolicy `json:"memory,omitempty"`

	// Runtime memory model. auto detects it from the container's image and env.
	// +kubebuilder:default=auto
	// +optional
	Runtime Runtime `json:"runtime,omitempty"`

	// Containers to size. Empty means every container, sidecars included.
	// +listType=set
	// +optional
	Containers []string `json:"containers,omitempty"`

	// HistoryWindow is how far back usage is considered.
	// +kubebuilder:default="336h"
	// +optional
	HistoryWindow *metav1.Duration `json:"historyWindow,omitempty"`

	// HalfLife is how quickly older samples lose weight.
	// +kubebuilder:default="24h"
	// +optional
	HalfLife *metav1.Duration `json:"halfLife,omitempty"`
}

// CastPolicySpec is the desired behaviour for one workload.
type CastPolicySpec struct {
	// TargetRef points at the managed workload. It cannot be changed;
	// create a new policy to manage a different workload.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="targetRef is immutable"
	TargetRef TargetRef `json:"targetRef"`

	// Mode controls what FreeCast may do.
	// +kubebuilder:default=Recommend
	// +optional
	Mode PolicyMode `json:"mode,omitempty"`

	// Rightsizing configures CPU and memory recommendations.
	// The empty default makes the API server fill in nested defaults.
	// +kubebuilder:default={}
	// +optional
	Rightsizing RightsizingSpec `json:"rightsizing,omitempty"`
}

// ContainerRecommendation is the advice for one container.
type ContainerRecommendation struct {
	// Name of the container.
	Name string `json:"name"`

	// Current requests when the recommendation was made.
	// +optional
	Current corev1.ResourceList `json:"current,omitempty"`

	// Target is the recommended requests.
	Target corev1.ResourceList `json:"target"`

	// LowerBound: below this the container is likely to be starved.
	// +optional
	LowerBound corev1.ResourceList `json:"lowerBound,omitempty"`

	// UpperBound: above this resources are likely wasted.
	// +optional
	UpperBound corev1.ResourceList `json:"upperBound,omitempty"`

	// Confidence in Target from 0 to 100, based on sample count and variance.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	Confidence int32 `json:"confidence"`
}

// Recommendation groups per-container advice.
type Recommendation struct {
	// +listType=map
	// +listMapKey=name
	// +optional
	Containers []ContainerRecommendation `json:"containers,omitempty"`
}

// CastPolicyStatus is what FreeCast last observed and recommended.
type CastPolicyStatus struct {
	// ObservedGeneration is the spec generation the status reflects.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Phase summarises the policy's state.
	// +optional
	Phase PolicyPhase `json:"phase,omitempty"`

	// Recommendation is the latest advice; empty until enough data exists.
	// +optional
	Recommendation *Recommendation `json:"recommendation,omitempty"`

	// LastRecommendationTime is when Recommendation was last computed.
	// +optional
	LastRecommendationTime *metav1.Time `json:"lastRecommendationTime,omitempty"`

	// Conditions: Ready, TargetFound, MetricsAvailable.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// TargetReplicas is the target's desired replica count when the
	// recommendation was made. Used to total savings across pods.
	// +optional
	TargetReplicas *int32 `json:"targetReplicas,omitempty"`
}

// CastPolicy tells FreeCast how to size and scale one workload.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=castpol,categories=freecast
// +kubebuilder:printcolumn:name="Kind",type=string,JSONPath=`.spec.targetRef.kind`
// +kubebuilder:printcolumn:name="Target",type=string,JSONPath=`.spec.targetRef.name`
// +kubebuilder:printcolumn:name="Mode",type=string,JSONPath=`.spec.mode`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type CastPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   CastPolicySpec   `json:"spec"`
	Status CastPolicyStatus `json:"status,omitempty"`
}

// CastPolicyList contains a list of CastPolicy.
// +kubebuilder:object:root=true
type CastPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CastPolicy `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &CastPolicy{}, &CastPolicyList{})
		metav1.AddToGroupVersion(s, GroupVersion)
		return nil
	})
}
