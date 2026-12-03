/*
Copyright 2026 The FreeCast Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// EventType is the kind of decision or action a CastEvent records.
// v0.1 only creates Recommendation; the others arrive with v0.2+.
// +kubebuilder:validation:Enum=Recommendation;Resize;Scale;Drain;Rollback
type EventType string

const (
	EventRecommendation EventType = "Recommendation"
	EventResize         EventType = "Resize"
	EventScale          EventType = "Scale"
	EventDrain          EventType = "Drain"
	EventRollback       EventType = "Rollback"
)

// EventResult is the outcome of the recorded decision or action.
// +kubebuilder:validation:Enum=Recorded;Pending;Applied;Verifying;Verified;RolledBack;Skipped;Failed
type EventResult string

const (
	// ResultRecorded: a recommendation was stored; nothing was changed.
	ResultRecorded EventResult = "Recorded"
	// ResultPending: an action is queued but not applied yet.
	ResultPending EventResult = "Pending"
	// ResultApplied: the change was written to the cluster.
	ResultApplied EventResult = "Applied"
	// ResultVerifying: the SLO Guard is watching the change.
	ResultVerifying EventResult = "Verifying"
	// ResultVerified: the change passed verification.
	ResultVerified EventResult = "Verified"
	// ResultRolledBack: the change was reverted.
	ResultRolledBack EventResult = "RolledBack"
	// ResultSkipped: a safety rule stopped the action.
	ResultSkipped EventResult = "Skipped"
	// ResultFailed: the action could not be applied.
	ResultFailed EventResult = "Failed"
)

// ContainerResources is one container's resources at a point in time.
type ContainerResources struct {
	// Name of the container.
	Name string `json:"name"`

	// Requests of the container.
	// +optional
	Requests corev1.ResourceList `json:"requests,omitempty"`

	// Limits of the container.
	// +optional
	Limits corev1.ResourceList `json:"limits,omitempty"`
}

// WorkloadSnapshot captures the parts of a workload FreeCast may change.
type WorkloadSnapshot struct {
	// Replicas of the workload, when relevant.
	// +kubebuilder:validation:Minimum=0
	// +optional
	Replicas *int32 `json:"replicas,omitempty"`

	// Containers and their resources.
	// +listType=map
	// +listMapKey=name
	// +optional
	Containers []ContainerResources `json:"containers,omitempty"`
}

// CastEventSpec is the immutable record of one decision.
type CastEventSpec struct {
	// Type of decision or action.
	Type EventType `json:"type"`

	// PolicyRef is the name of the CastPolicy that produced this event.
	// +kubebuilder:validation:MinLength=1
	PolicyRef string `json:"policyRef"`

	// Target is the workload the event is about.
	Target TargetRef `json:"target"`

	// Reason explains the decision in plain words, for fcast explain.
	// +kubebuilder:validation:MaxLength=1024
	Reason string `json:"reason"`

	// Before is the workload state before the change (or now, for a recommendation).
	// +optional
	Before *WorkloadSnapshot `json:"before,omitempty"`

	// After is the proposed or applied state.
	// +optional
	After *WorkloadSnapshot `json:"after,omitempty"`

	// Inputs are the metric values the decision was based on,
	// for example "cpu.p95": "312m".
	// +optional
	Inputs map[string]string `json:"inputs,omitempty"`

	// RollbackOf names the CastEvent this one reverses.
	// +optional
	RollbackOf string `json:"rollbackOf,omitempty"`
}

// CastEventStatus tracks the outcome; it is the only part that changes.
type CastEventStatus struct {
	// Result of the event.
	// +optional
	Result EventResult `json:"result,omitempty"`

	// Message adds detail to Result, for example why an action was skipped.
	// +optional
	Message string `json:"message,omitempty"`

	// CompletedTime is when the event reached a final result.
	// +optional
	CompletedTime *metav1.Time `json:"completedTime,omitempty"`
}

// CastEvent is an immutable record of one FreeCast decision or action.
// FreeCast creates these; people read them to audit and to roll back.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=castev,categories=freecast
// +kubebuilder:printcolumn:name="Type",type=string,JSONPath=`.spec.type`
// +kubebuilder:printcolumn:name="Target",type=string,JSONPath=`.spec.target.name`
// +kubebuilder:printcolumn:name="Result",type=string,JSONPath=`.status.result`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type CastEvent struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// Spec is set once at creation and never changes.
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="CastEvent spec is immutable"
	Spec CastEventSpec `json:"spec"`

	// +optional
	Status CastEventStatus `json:"status,omitempty"`
}

// CastEventList contains a list of CastEvent.
// +kubebuilder:object:root=true
type CastEventList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []CastEvent `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &CastEvent{}, &CastEventList{})
		metav1.AddToGroupVersion(s, GroupVersion)
		return nil
	})
}
