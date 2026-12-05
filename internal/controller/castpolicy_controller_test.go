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
	"errors"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	"github.com/hyphen-ani/freecast/internal/brand"
	"github.com/hyphen-ani/freecast/internal/metrics"
)

// testNow is the fixed clock every reconcile in this file uses.
var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

const (
	mib          = 1 << 20
	testInterval = 10 * time.Minute // differs from the 1m metrics retry on purpose
)

// ---------- helpers ----------

// steady returns one sample every 5 minutes over the last d, ending at testNow.
func steady(d time.Duration, v float64) []metrics.Sample {
	var out []metrics.Sample
	for ts := testNow.Add(-d); !ts.After(testNow); ts = ts.Add(5 * time.Minute) {
		out = append(out, metrics.Sample{Time: ts, Value: v})
	}
	return out
}

func usage(d time.Duration, cores, bytes float64) (metrics.Usage, metrics.Usage) {
	return metrics.Usage{"app": steady(d, cores)}, metrics.Usage{"app": steady(d, bytes)}
}

func newNamespace() string {
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "test-"}}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	return ns.Name
}

func podTemplate(app, image string, args ...string) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": app}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name:  "app",
			Image: image,
			Args:  args,
			Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("1"),
				corev1.ResourceMemory: resource.MustParse("2Gi"),
			}},
		}}},
	}
}

func selector(app string) *metav1.LabelSelector {
	return &metav1.LabelSelector{MatchLabels: map[string]string{"app": app}}
}

func createDeployment(ns, name string, replicas int32, image string, args ...string) {
	Expect(k8sClient.Create(ctx, &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: selector(name),
			Template: podTemplate(name, image, args...),
		},
	})).To(Succeed())
}

func createStatefulSet(ns, name string, replicas int32) {
	Expect(k8sClient.Create(ctx, &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: appsv1.StatefulSetSpec{
			Replicas:    &replicas,
			ServiceName: name,
			Selector:    selector(name),
			Template:    podTemplate(name, "postgres:17"),
		},
	})).To(Succeed())
}

func createDaemonSet(ns, name string) {
	Expect(k8sClient.Create(ctx, &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: appsv1.DaemonSetSpec{
			Selector: selector(name),
			Template: podTemplate(name, "fluent/fluent-bit:3"),
		},
	})).To(Succeed())
}

func createPolicy(ns, name, kind, target string, mutate ...func(*autoscalingv1alpha1.CastPolicy)) {
	p := &autoscalingv1alpha1.CastPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name},
		Spec: autoscalingv1alpha1.CastPolicySpec{
			TargetRef: autoscalingv1alpha1.TargetRef{Kind: kind, Name: target},
		},
	}
	for _, m := range mutate {
		m(p)
	}
	Expect(k8sClient.Create(ctx, p)).To(Succeed())
}

func newReconciler(fake *metrics.Fake) *CastPolicyReconciler {
	return &CastPolicyReconciler{
		Client:          k8sClient,
		Scheme:          k8sClient.Scheme(),
		Metrics:         fake,
		Interval:        testInterval,
		Step:            5 * time.Minute,
		ReadyConfidence: 50,
	}
}

func reconcileAt(r *CastPolicyReconciler, ns, name string, at time.Time) ctrl.Result {
	r.Now = func() time.Time { return at }
	res, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: name}})
	Expect(err).NotTo(HaveOccurred())
	return res
}

func getPolicy(ns, name string) *autoscalingv1alpha1.CastPolicy {
	var p autoscalingv1alpha1.CastPolicy
	Expect(k8sClient.Get(ctx, types.NamespacedName{Namespace: ns, Name: name}, &p)).To(Succeed())
	return &p
}

func condition(p *autoscalingv1alpha1.CastPolicy, condType string) *metav1.Condition {
	c := meta.FindStatusCondition(p.Status.Conditions, condType)
	Expect(c).NotTo(BeNil(), "condition %s is missing", condType)
	return c
}

func listEvents(ns string) []autoscalingv1alpha1.CastEvent {
	var list autoscalingv1alpha1.CastEventList
	Expect(k8sClient.List(ctx, &list, client.InNamespace(ns))).To(Succeed())
	return list.Items
}

// ---------- reconciler ----------

var _ = Describe("CastPolicy reconciler", func() {
	var (
		ns   string
		fake *metrics.Fake
		r    *CastPolicyReconciler
	)

	BeforeEach(func() {
		ns = newNamespace()
		fake = &metrics.Fake{}
		r = newReconciler(fake)
	})

	It("marks the policy Failed when the target does not exist", func() {
		createPolicy(ns, "web", "Deployment", "web")

		res := reconcileAt(r, ns, "web", testNow)

		Expect(res.RequeueAfter).To(Equal(testInterval))
		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhaseFailed))
		Expect(condition(p, autoscalingv1alpha1.ConditionTargetFound).Reason).To(Equal("TargetNotFound"))
		Expect(condition(p, autoscalingv1alpha1.ConditionReady).Status).To(Equal(metav1.ConditionFalse))
		Expect(p.Status.ObservedGeneration).To(Equal(p.Generation))
		Expect(fake.Queries).To(BeEmpty())
	})

	It("reports a metrics failure and retries after a minute", func() {
		createDeployment(ns, "web", 2, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")
		fake.Err = errors.New("connection refused")

		res := reconcileAt(r, ns, "web", testNow)

		Expect(res.RequeueAfter).To(Equal(time.Minute))
		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhaseFailed))
		Expect(condition(p, autoscalingv1alpha1.ConditionTargetFound).Status).To(Equal(metav1.ConditionTrue))
		mc := condition(p, autoscalingv1alpha1.ConditionMetricsAvailable)
		Expect(mc.Reason).To(Equal("QueryFailed"))
		Expect(mc.Message).To(ContainSubstring("connection refused"))
		Expect(*p.Status.TargetReplicas).To(BeEquivalentTo(2))
	})

	It("stays Collecting while there is no data", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")

		reconcileAt(r, ns, "web", testNow)

		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhaseCollecting))
		Expect(condition(p, autoscalingv1alpha1.ConditionMetricsAvailable).Reason).To(Equal("NoData"))
		Expect(p.Status.Recommendation).To(BeNil())
	})

	It("shows a recommendation but stays Collecting while confidence is low", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")
		fake.CPUUsage, fake.MemoryUsage = usage(2*time.Hour, 0.3, 600*mib)

		reconcileAt(r, ns, "web", testNow)

		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhaseCollecting))
		Expect(condition(p, autoscalingv1alpha1.ConditionReady).Reason).To(Equal("LowConfidence"))
		Expect(p.Status.Recommendation).NotTo(BeNil())
		Expect(listEvents(ns)).To(BeEmpty())
	})

	It("becomes Ready and records exactly one CastEvent", func() {
		createDeployment(ns, "web", 2, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")
		fake.CPUUsage, fake.MemoryUsage = usage(72*time.Hour, 0.3, 600*mib)

		res := reconcileAt(r, ns, "web", testNow)
		Expect(res.RequeueAfter).To(Equal(testInterval))

		// What FreeCast asked the metrics backend for.
		Expect(fake.Queries).To(HaveLen(2)) // CPU, then memory
		q := fake.Queries[0]
		Expect(q.Namespace).To(Equal(ns))
		Expect(q.PodPattern).To(Equal("web-[a-z0-9]{1,10}-[a-z0-9]{5}"))
		Expect(q.Start).To(Equal(testNow.Add(-336 * time.Hour)))
		Expect(q.End).To(Equal(testNow))
		Expect(q.Step).To(Equal(5 * time.Minute))

		// What it stored.
		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhaseReady))
		Expect(*p.Status.TargetReplicas).To(BeEquivalentTo(2))
		Expect(p.Status.LastRecommendationTime).NotTo(BeNil())
		c := p.Status.Recommendation.Containers[0]
		Expect(c.Target.Cpu().String()).To(Equal("345m"))     // p95 0.3 + 15%
		Expect(c.Target.Memory().String()).To(Equal("720Mi")) // max 600Mi + 20%
		Expect(c.Current.Cpu().String()).To(Equal("1"))
		Expect(c.Confidence).To(BeEquivalentTo(100))

		// The audit trail.
		events := listEvents(ns)
		Expect(events).To(HaveLen(1))
		ev := events[0]
		Expect(ev.Name).To(Equal("web-20261201-120000"))
		Expect(ev.Spec.Type).To(Equal(autoscalingv1alpha1.EventRecommendation))
		Expect(ev.Spec.PolicyRef).To(Equal("web"))
		Expect(ev.Spec.Reason).To(ContainSubstring("app: CPU p95 300m + 15% = 345m; memory max 600Mi + 20% = 720Mi"))
		Expect(ev.Spec.Inputs).To(HaveKeyWithValue("app.cpu.p95", "300m"))
		Expect(ev.Status.Result).To(Equal(autoscalingv1alpha1.ResultRecorded))
		Expect(ev.OwnerReferences).To(HaveLen(1))
		Expect(ev.OwnerReferences[0].Kind).To(Equal("CastPolicy"))
		Expect(ev.OwnerReferences[0].Name).To(Equal("web"))
		Expect(*ev.OwnerReferences[0].Controller).To(BeTrue())
	})

	It("records no new event when the recommendation has not changed", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")
		fake.CPUUsage, fake.MemoryUsage = usage(72*time.Hour, 0.3, 600*mib)

		reconcileAt(r, ns, "web", testNow)
		reconcileAt(r, ns, "web", testNow.Add(time.Minute))

		Expect(listEvents(ns)).To(HaveLen(1))
	})

	It("records a new event when a target moves by more than 10%", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web")
		fake.CPUUsage, fake.MemoryUsage = usage(72*time.Hour, 0.3, 600*mib)
		reconcileAt(r, ns, "web", testNow)

		fake.CPUUsage, _ = usage(72*time.Hour, 0.6, 600*mib) // twice the CPU
		reconcileAt(r, ns, "web", testNow.Add(time.Minute))

		Expect(listEvents(ns)).To(HaveLen(2))
		p := getPolicy(ns, "web")
		Expect(p.Status.Recommendation.Containers[0].Target.Cpu().String()).To(Equal("690m"))
	})

	It("never recommends less memory than the JVM needs", func() {
		createDeployment(ns, "api", 1, "eclipse-temurin:21", "-Xmx1g", "-jar", "app.jar")
		createPolicy(ns, "api", "Deployment", "api")
		fake.CPUUsage, fake.MemoryUsage = usage(72*time.Hour, 0.1, 200*mib)

		reconcileAt(r, ns, "api", testNow)

		p := getPolicy(ns, "api")
		Expect(p.Status.Recommendation.Containers[0].Target.Memory().String()).To(Equal("1408Mi"))
		Expect(listEvents(ns)[0].Spec.Reason).To(ContainSubstring("runtime floor"))
	})

	It("does no work while the paused annotation is set", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web", func(p *autoscalingv1alpha1.CastPolicy) {
			p.Annotations = map[string]string{brand.AnnotationPaused: "true"}
		})

		res := reconcileAt(r, ns, "web", testNow)

		Expect(res).To(Equal(ctrl.Result{}))
		Expect(condition(getPolicy(ns, "web"), autoscalingv1alpha1.ConditionReady).Reason).To(Equal("Paused"))
		Expect(fake.Queries).To(BeEmpty())
	})

	It("does no work when mode is Off", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web", func(p *autoscalingv1alpha1.CastPolicy) {
			p.Spec.Mode = autoscalingv1alpha1.ModeOff
		})

		reconcileAt(r, ns, "web", testNow)

		p := getPolicy(ns, "web")
		Expect(p.Status.Phase).To(Equal(autoscalingv1alpha1.PhasePending))
		Expect(condition(p, autoscalingv1alpha1.ConditionReady).Reason).To(Equal("Disabled"))
		Expect(fake.Queries).To(BeEmpty())
	})

	It("resolves StatefulSets", func() {
		createStatefulSet(ns, "db", 3)
		createPolicy(ns, "db", "StatefulSet", "db")

		reconcileAt(r, ns, "db", testNow)

		Expect(*getPolicy(ns, "db").Status.TargetReplicas).To(BeEquivalentTo(3))
		Expect(fake.Queries[0].PodPattern).To(Equal("db-[0-9]+"))
	})

	It("resolves DaemonSets", func() {
		createDaemonSet(ns, "agent")
		createPolicy(ns, "agent", "DaemonSet", "agent")

		reconcileAt(r, ns, "agent", testNow)

		// No DaemonSet controller runs in envtest, so nothing is scheduled.
		Expect(*getPolicy(ns, "agent").Status.TargetReplicas).To(BeEquivalentTo(0))
		Expect(fake.Queries[0].PodPattern).To(Equal("agent-[a-z0-9]{5}"))
	})

	It("only queries the containers the policy lists", func() {
		createDeployment(ns, "web", 1, "nginx:1.27")
		createPolicy(ns, "web", "Deployment", "web", func(p *autoscalingv1alpha1.CastPolicy) {
			p.Spec.Rightsizing.Containers = []string{"app"}
		})

		reconcileAt(r, ns, "web", testNow)

		Expect(fake.Queries[0].Containers).To(Equal([]string{"app"}))
	})

	It("ignores policies that no longer exist", func() {
		Expect(reconcileAt(r, ns, "gone", testNow)).To(Equal(ctrl.Result{}))
	})
})

// ---------- rules enforced by the CRDs ----------

var _ = Describe("API validation", func() {
	var ns string
	BeforeEach(func() { ns = newNamespace() })

	It("fills in defaults", func() {
		createPolicy(ns, "web", "Deployment", "web")
		p := getPolicy(ns, "web")

		Expect(p.Spec.Mode).To(Equal(autoscalingv1alpha1.ModeRecommend))
		Expect(p.Spec.TargetRef.APIVersion).To(Equal("apps/v1"))
		Expect(p.Spec.Rightsizing.Runtime).To(Equal(autoscalingv1alpha1.RuntimeAuto))
		Expect(p.Spec.Rightsizing.HistoryWindow.Duration).To(Equal(336 * time.Hour))
		Expect(p.Spec.Rightsizing.HalfLife.Duration).To(Equal(24 * time.Hour))
	})

	It("rejects modes v0.1 does not support", func() {
		err := k8sClient.Create(ctx, &autoscalingv1alpha1.CastPolicy{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "web"},
			Spec: autoscalingv1alpha1.CastPolicySpec{
				TargetRef: autoscalingv1alpha1.TargetRef{Kind: "Deployment", Name: "web"},
				Mode:      "Auto",
			},
		})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("Unsupported value"))
	})

	It("keeps targetRef immutable", func() {
		createPolicy(ns, "web", "Deployment", "web")
		p := getPolicy(ns, "web")
		p.Spec.TargetRef.Name = "other"

		err := k8sClient.Update(ctx, p)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("targetRef is immutable"))
	})

	It("keeps CastEvent spec immutable", func() {
		ev := &autoscalingv1alpha1.CastEvent{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "web-20261201-120000"},
			Spec: autoscalingv1alpha1.CastEventSpec{
				Type:      autoscalingv1alpha1.EventRecommendation,
				PolicyRef: "web",
				Target:    autoscalingv1alpha1.TargetRef{Kind: "Deployment", Name: "web"},
				Reason:    "test",
			},
		}
		Expect(k8sClient.Create(ctx, ev)).To(Succeed())

		ev.Spec.Reason = "edited"
		err := k8sClient.Update(ctx, ev)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("CastEvent spec is immutable"))
	})
})
