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

package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
	"github.com/hyphen-ani/freecast/internal/metrics"
	"github.com/hyphen-ani/freecast/internal/recommend"
	"github.com/hyphen-ani/freecast/internal/telemetry"
)

const (
	// changeThreshold is how far a target must move to record a new CastEvent.
	changeThreshold = 0.10
	// defaultHistoryWindow is used when a policy leaves historyWindow unset.
	defaultHistoryWindow = 336 * time.Hour
	// retryAfterMetricsError is the retry delay when the metrics backend fails.
	retryAfterMetricsError = time.Minute
)

// CastPolicyReconciler computes recommendations for CastPolicies.
type CastPolicyReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	// Metrics is where usage history comes from.
	Metrics metrics.Source
	// Interval is how often each policy is recomputed.
	Interval time.Duration
	// Step is the resolution of usage history queries.
	Step time.Duration
	// ReadyConfidence is the confidence (0-100) a policy needs to become Ready.
	ReadyConfidence int32
	// Now returns the current time. Nil means time.Now; tests override it.
	Now func() time.Time
}

// +kubebuilder:rbac:groups=autoscaling.freecast.io,resources=castpolicies,verbs=get;list;watch
// +kubebuilder:rbac:groups=autoscaling.freecast.io,resources=castpolicies/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=autoscaling.freecast.io,resources=castpolicies/finalizers,verbs=update
// +kubebuilder:rbac:groups=autoscaling.freecast.io,resources=castevents,verbs=get;list;watch;create
// +kubebuilder:rbac:groups=autoscaling.freecast.io,resources=castevents/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps,resources=deployments;statefulsets;daemonsets,verbs=get;list;watch

// Reconcile computes one policy's recommendation and stores it in status.
func (r *CastPolicyReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var policy autoscalingv1alpha1.CastPolicy
	if err := r.Get(ctx, req.NamespacedName, &policy); err != nil {
		if apierrors.IsNotFound(err) {
			telemetry.Forget(req.Namespace, req.Name) // policy deleted: drop its series
		}
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	before := policy.DeepCopy()

	result, err := r.reconcilePolicy(ctx, &policy)
	policy.Status.ObservedGeneration = policy.Generation
	telemetry.Observe(&policy)

	// Save status even when reconcilePolicy failed, so users can see why.
	if !equality.Semantic.DeepEqual(before.Status, policy.Status) {
		if perr := r.Status().Patch(ctx, &policy, client.MergeFrom(before)); perr != nil {
			return ctrl.Result{}, perr
		}
	}
	return result, err
}

func (r *CastPolicyReconciler) reconcilePolicy(ctx context.Context, p *autoscalingv1alpha1.CastPolicy) (ctrl.Result, error) {
	log := logf.FromContext(ctx)
	now := r.now()
	wasReady := p.Status.Phase == autoscalingv1alpha1.PhaseReady

	if p.Annotations[brand.AnnotationPaused] == "true" {
		setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionFalse, "Paused",
			"the "+brand.AnnotationPaused+" annotation is set")
		return ctrl.Result{}, nil
	}
	if p.Spec.Mode == autoscalingv1alpha1.ModeOff {
		p.Status.Phase = autoscalingv1alpha1.PhasePending
		setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionFalse, "Disabled", "mode is Off")
		return ctrl.Result{}, nil
	}

	// 1. Target workload.
	ref := p.Spec.TargetRef
	containers, replicas, err := r.targetSpec(ctx, p)
	if apierrors.IsNotFound(err) {
		markFailed(p, autoscalingv1alpha1.ConditionTargetFound, "TargetNotFound",
			fmt.Sprintf("%s %q not found in namespace %q", ref.Kind, ref.Name, p.Namespace))
		return ctrl.Result{RequeueAfter: r.Interval}, nil
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	p.Status.TargetReplicas = &replicas
	setCondition(p, autoscalingv1alpha1.ConditionTargetFound, metav1.ConditionTrue, "Found",
		fmt.Sprintf("%s %q has %d containers", ref.Kind, ref.Name, len(containers)))

	// 2. Usage history.
	pattern, err := metrics.PodPattern(ref.Kind, ref.Name)
	if err != nil {
		markFailed(p, autoscalingv1alpha1.ConditionTargetFound, "UnsupportedKind", err.Error())
		return ctrl.Result{}, nil
	}
	window := defaultHistoryWindow
	if hw := p.Spec.Rightsizing.HistoryWindow; hw != nil && hw.Duration > 0 {
		window = hw.Duration
	}
	q := metrics.Query{
		Namespace:  p.Namespace,
		PodPattern: pattern,
		Containers: p.Spec.Rightsizing.Containers,
		Start:      now.Add(-window),
		End:        now,
		Step:       r.Step,
	}
	cpu, err := r.queryUsage(ctx, "cpu", q, r.Metrics.CPU)
	var mem metrics.Usage
	if err == nil {
		mem, err = r.queryUsage(ctx, "memory", q, r.Metrics.Memory)
	}
	if err != nil {
		log.Info("metrics query failed", "error", err.Error())
		markFailed(p, autoscalingv1alpha1.ConditionMetricsAvailable, "QueryFailed", err.Error())
		return ctrl.Result{RequeueAfter: retryAfterMetricsError}, nil
	}

	// 3. Recommendation.
	res, err := recommend.Compute(recommend.Input{
		Spec:       p.Spec.Rightsizing,
		Containers: containers,
		CPU:        cpu,
		Memory:     mem,
		Now:        now,
	})
	if err != nil {
		return ctrl.Result{}, err
	}
	if len(res.Containers) == 0 {
		p.Status.Phase = autoscalingv1alpha1.PhaseCollecting
		msg := fmt.Sprintf("no usage samples for pods matching %q yet", pattern)
		setCondition(p, autoscalingv1alpha1.ConditionMetricsAvailable, metav1.ConditionFalse, "NoData", msg)
		setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionFalse, "NoData", msg)
		return ctrl.Result{RequeueAfter: r.Interval}, nil
	}
	setCondition(p, autoscalingv1alpha1.ConditionMetricsAvailable, metav1.ConditionTrue, "Found",
		fmt.Sprintf("%d samples", res.Samples))

	previous := p.Status.Recommendation
	p.Status.Recommendation = &autoscalingv1alpha1.Recommendation{Containers: res.Containers}
	stamp := metav1.NewTime(now)
	p.Status.LastRecommendationTime = &stamp

	// 4. Phase and audit trail.
	if res.Confidence < r.ReadyConfidence {
		p.Status.Phase = autoscalingv1alpha1.PhaseCollecting
		setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionFalse, "LowConfidence",
			fmt.Sprintf("confidence %d, needs %d", res.Confidence, r.ReadyConfidence))
		return ctrl.Result{RequeueAfter: r.Interval}, nil
	}
	p.Status.Phase = autoscalingv1alpha1.PhaseReady
	setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionTrue, "RecommendationReady",
		fmt.Sprintf("confidence %d", res.Confidence))

	if !wasReady || previous == nil || recommend.SignificantChange(previous.Containers, res.Containers, changeThreshold) {
		if err := r.recordEvent(ctx, p, res, now); err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{RequeueAfter: r.Interval}, nil
}

// targetSpec returns the target's pod template containers and desired replicas.
func (r *CastPolicyReconciler) targetSpec(ctx context.Context, p *autoscalingv1alpha1.CastPolicy) ([]corev1.Container, int32, error) {
	key := types.NamespacedName{Namespace: p.Namespace, Name: p.Spec.TargetRef.Name}
	switch p.Spec.TargetRef.Kind {
	case "Deployment":
		var o appsv1.Deployment
		if err := r.Get(ctx, key, &o); err != nil {
			return nil, 0, err
		}
		return o.Spec.Template.Spec.Containers, replicasOrOne(o.Spec.Replicas), nil
	case "StatefulSet":
		var o appsv1.StatefulSet
		if err := r.Get(ctx, key, &o); err != nil {
			return nil, 0, err
		}
		return o.Spec.Template.Spec.Containers, replicasOrOne(o.Spec.Replicas), nil
	case "DaemonSet":
		var o appsv1.DaemonSet
		if err := r.Get(ctx, key, &o); err != nil {
			return nil, 0, err
		}
		return o.Spec.Template.Spec.Containers, o.Status.DesiredNumberScheduled, nil
	default:
		return nil, 0, fmt.Errorf("unsupported target kind %q", p.Spec.TargetRef.Kind)
	}
}

// queryUsage runs one metrics query and records how long it took.
func (r *CastPolicyReconciler) queryUsage(
	ctx context.Context, name string, q metrics.Query,
	fn func(context.Context, metrics.Query) (metrics.Usage, error),
) (metrics.Usage, error) {
	start := time.Now()
	u, err := fn(ctx, q)
	telemetry.ObserveQuery(name, time.Since(start), err)
	return u, err
}

// recordEvent stores a Recommendation CastEvent owned by the policy.
func (r *CastPolicyReconciler) recordEvent(ctx context.Context, p *autoscalingv1alpha1.CastPolicy, res recommend.Result, now time.Time) error {
	before := &autoscalingv1alpha1.WorkloadSnapshot{Replicas: p.Status.TargetReplicas}
	after := &autoscalingv1alpha1.WorkloadSnapshot{Replicas: p.Status.TargetReplicas}
	for _, c := range res.Containers {
		before.Containers = append(before.Containers, autoscalingv1alpha1.ContainerResources{Name: c.Name, Requests: c.Current})
		after.Containers = append(after.Containers, autoscalingv1alpha1.ContainerResources{Name: c.Name, Requests: c.Target})
	}

	ev := &autoscalingv1alpha1.CastEvent{
		ObjectMeta: metav1.ObjectMeta{Name: eventName(p.Name, now), Namespace: p.Namespace},
		Spec: autoscalingv1alpha1.CastEventSpec{
			Type:      autoscalingv1alpha1.EventRecommendation,
			PolicyRef: p.Name,
			Target:    p.Spec.TargetRef,
			Reason:    truncate(strings.Join(res.Reasons, "; "), 1024),
			Before:    before,
			After:     after,
			Inputs:    res.Inputs,
		},
	}
	if err := controllerutil.SetControllerReference(p, ev, r.Scheme); err != nil {
		return err
	}
	if err := r.Create(ctx, ev, client.FieldOwner(brand.FieldManager)); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return nil // already recorded this second
		}
		return err
	}
	telemetry.EventRecorded(p.Namespace, ev.Spec.Type)

	done := metav1.NewTime(now)
	ev.Status = autoscalingv1alpha1.CastEventStatus{Result: autoscalingv1alpha1.ResultRecorded, CompletedTime: &done}
	return r.Status().Update(ctx, ev)
}

func (r *CastPolicyReconciler) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func replicasOrOne(n *int32) int32 {
	if n == nil {
		return 1
	}
	return *n
}

func setCondition(p *autoscalingv1alpha1.CastPolicy, condType string, status metav1.ConditionStatus, reason, msg string) {
	meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{
		Type:               condType,
		Status:             status,
		Reason:             reason,
		Message:            msg,
		ObservedGeneration: p.Generation,
	})
}

func markFailed(p *autoscalingv1alpha1.CastPolicy, condType, reason, msg string) {
	p.Status.Phase = autoscalingv1alpha1.PhaseFailed
	setCondition(p, condType, metav1.ConditionFalse, reason, msg)
	setCondition(p, autoscalingv1alpha1.ConditionReady, metav1.ConditionFalse, reason, msg)
}

// eventName is <policy>-<yyyymmdd-hhmmss>, kept within the 253-character limit.
func eventName(policy string, now time.Time) string {
	const suffix = "-20060102-150405"
	if limit := 253 - len(suffix); len(policy) > limit {
		policy = strings.TrimRight(policy[:limit], "-.")
	}
	return policy + "-" + now.UTC().Format("20060102-150405")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

// SetupWithManager registers the controller. Status writes do not change
// the generation, so the controller does not wake itself up.
func (r *CastPolicyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&autoscalingv1alpha1.CastPolicy{}, builder.WithPredicates(
			predicate.Or(predicate.GenerationChangedPredicate{}, predicate.AnnotationChangedPredicate{}),
		)).
		Named("castpolicy").
		Complete(r)
}
