<p align="center">
  <img src="assets/freecast-logo.png" alt="FreeCast logo" width="180">
</p>

<h1 align="center">FreeCast</h1>

<p align="center">
  <strong>Size your Kubernetes workloads from what they actually use. Change things only when you can prove it is safe.</strong>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License: Apache 2.0"></a>
  <img src="https://img.shields.io/badge/status-early%20development-orange.svg" alt="Status: early development">
  <img src="https://img.shields.io/badge/release-v0.1%20in%20progress-yellow.svg" alt="Release: v0.1 in progress">
  <img src="https://img.shields.io/badge/API-v1alpha1-purple.svg" alt="API: v1alpha1">
  <a href="https://goreportcard.com/report/github.com/hyphen-ani/freecast"><img src="https://goreportcard.com/badge/github.com/hyphen-ani/freecast" alt="Go Report Card"></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.24+">
  <img src="https://img.shields.io/badge/Kubernetes-operator-326CE5?logo=kubernetes&logoColor=white" alt="Kubernetes operator">
  <img src="https://img.shields.io/badge/built%20with-kubebuilder-326CE5" alt="Built with kubebuilder">
  <img src="https://img.shields.io/badge/metrics-Prometheus-E6522C?logo=prometheus&logoColor=white" alt="Prometheus">
  <img src="https://img.shields.io/badge/dashboards-Grafana-F46800?logo=grafana&logoColor=white" alt="Grafana">
  <img src="https://img.shields.io/badge/dev%20cluster-kind-2E8B57" alt="kind">
</p>

<p align="center">
  <img src="https://img.shields.io/badge/rightsizing-CPU%20%2B%20memory-informational" alt="Rightsizing">
  <img src="https://img.shields.io/badge/JVM%20%26%20Go-memory%20aware-informational" alt="JVM and Go memory aware">
  <img src="https://img.shields.io/badge/FinOps-cost%20optimization-informational" alt="FinOps">
  <img src="https://img.shields.io/badge/audit-trail-informational" alt="Audit trail">
  <img src="https://img.shields.io/badge/PRs-welcome-brightgreen.svg" alt="PRs welcome">
  <a href="https://github.com/hyphen-ani/freecast/stargazers"><img src="https://img.shields.io/github/stars/hyphen-ani/freecast?style=social" alt="GitHub stars"></a>
</p>

---

FreeCast is an open-source Kubernetes operator, written in Go, that watches how your workloads really behave and tells you how much CPU and memory they need. In later releases it will also apply those changes for you, scale on real traffic, pack pods onto fewer nodes, and undo anything that makes your service worse.

It runs entirely inside your cluster. Your metrics never leave it.

> **Project status:** FreeCast is in early development. The first release, v0.1, is read-only: it recommends, it never changes anything. The recommendation engine already works end to end (see the [demo](#try-the-demo)). Features marked *planned* below are not built yet. Expect breaking changes to the `v1alpha1` API until v1.0.

## Contents

- [Why this exists](#why-this-exists)
- [Philosophy](#philosophy)
- [What it looks like](#what-it-looks-like)
- [Try the demo](#try-the-demo)
- [Use it on your own cluster](#use-it-on-your-own-cluster)
- [How it works](#how-it-works)
- [Features](#features)
- [CastPolicy reference](#castpolicy-reference)
- [Status, phases and conditions](#status-phases-and-conditions)
- [CastEvents](#castevents)
- [Controller flags](#controller-flags)
- [More policy examples](#more-policy-examples)
- [How FreeCast compares to VPA](#how-freecast-compares-to-vpa)
- [Roadmap](#roadmap)
- [Development](#development)
- [Contributing](#contributing)
- [License](#license)

## Why this exists

Most clusters pay for a lot of capacity they never use. Resource requests get set once, usually by copying a number from another service, and nobody touches them again. Autoscaling looks at CPU, which reacts late to real load. Nodes sit half empty because the scheduler is packing around requests nobody has revisited in a year.

The fix sounds simple: measure real usage and adjust. In practice people don't do it, for one good reason. **Nobody wants to be the person who shrank a service and caused an outage.** Tools that change production on their own need to earn trust first, and most don't give you a way to check their work.

FreeCast is built around that problem. It shows its reasoning, starts in read-only mode, and treats every change it makes as something to verify and, if needed, roll back.

## Philosophy

These are the rules the project is built on. If a feature breaks one of them, it doesn't ship.

**1. Look before you touch.**
Every policy starts in `Recommend` mode. FreeCast collects data, shows you what it would do, and waits. Nothing changes in your cluster until you switch a workload to an automatic mode yourself.

**2. Every change is an experiment.**
When FreeCast does act (from v0.2), it records what the workload looked like before, applies the change, then watches latency, errors and OOM kills. If things get worse, it puts everything back and backs off. Saving money never outranks keeping your service healthy.

**3. Usage decides size, traffic decides count.**
CPU and memory history decide how big each pod should be. Request rate, latency and queue depth decide how many pods you need. Mixing the two up is how most autoscaling setups go wrong.

**4. Leave a paper trail.**
Every recommendation and every action is stored as a `CastEvent` in your cluster, with the numbers it was based on and a plain-language reason. You should always be able to answer "why did this change?" without reading logs.

**5. Work with what you already run.**
FreeCast doesn't replace HPA, KEDA, Karpenter, Cluster Autoscaler, Argo CD or Flux. It feeds them, or stays out of their way. It never silently overwrites a field another controller owns.

**6. Your cluster, your data.**
No SaaS dependency, no data export, no pricing based on how much you save. Install it, read the code, run it.

## What it looks like

This is real output from the demo below. Two over-provisioned apps, a few minutes of traffic:

```
$ kubectl get castpol -n demo -o custom-columns=...
NAME      PHASE   CPU NOW   CPU TARGET   MEM NOW   MEM TARGET
jvm-api   Ready   500m      25m          1Gi       768Mi
web       Ready   500m      43m          512Mi     93Mi
```

And the reasoning FreeCast recorded for each one:

```
$ kubectl get castev -n demo -o jsonpath='{range .items[*]}{.spec.reason}{"\n"}{end}'
app: CPU p95 22m + 15% = 25m; memory max 47Mi + 20% = 56Mi, raised to 768Mi by the runtime floor (JVM heap 512Mi (-Xmx) + metaspace 128Mi + native 128Mi = 768Mi)
app: CPU p95 37m + 15% = 43m; memory max 78Mi + 20% = 93Mi
```

Two things to notice:

- `web` asked for 500m CPU and 512Mi but used a fraction of it. FreeCast suggests about 91% less CPU and 82% less memory, headroom included.
- `jvm-api` was only using 47Mi of memory at that moment. A tool that only looks at usage would suggest around 56Mi, and the pod would be OOM-killed as soon as its heap filled up. FreeCast read `-Xmx512m` and refused to go below 768Mi, and it says exactly why.

## Try the demo

The repository ships a complete local environment: a kind cluster, Prometheus and Grafana, two demo apps and a load generator. It works on Linux and macOS, including Apple Silicon.

### Prerequisites

- Go 1.24 or newer
- Docker (or OrbStack, Colima, Podman)
- [kind](https://kind.sigs.k8s.io/), `kubectl` and `helm`

### Run it

```bash
git clone https://github.com/hyphen-ani/freecast.git
cd freecast

make dev-up     # kind cluster + kube-prometheus-stack + demo apps (3 to 6 minutes the first time)
make dev-run    # installs the CRDs and policies, then runs the controller on your machine
```

In a second terminal:

```bash
kubectl get castpol -n demo -w     # both policies reach Ready within a few minutes
kubectl get castev -n demo         # one Recommendation event per policy
```

Make the load heavier and watch the CPU target follow it:

```bash
kubectl -n demo scale deploy/loadgen --replicas=4
```

When you're done:

```bash
make dev-down
```

### What's in the demo

| Workload | What it is | Requests | What FreeCast should find |
| --- | --- | --- | --- |
| `web` | A small Python HTTP service. Each request burns a little CPU and the process holds 64Mi of memory. 2 replicas. | 500m CPU, 512Mi | Both well below the request |
| `jvm-api` | A real JVM (`jwebserver` from JDK 21) started with `-Xmx512m` | 500m CPU, 1Gi | CPU far lower, memory held at the 768Mi JVM floor |
| `loadgen` | busybox calling both services about 10 times a second | 10m CPU, 16Mi | Not managed by a policy |

The dev run uses settings that make results show up in minutes instead of days: 30 second samples, a 30 second loop and `--ready-confidence=0`. On a real cluster you'd keep the defaults (see [controller flags](#controller-flags)).

Grafana is included in the dev cluster:

```bash
kubectl -n monitoring port-forward svc/monitoring-grafana 3000:80
kubectl -n monitoring get secret monitoring-grafana -o jsonpath='{.data.admin-password}' | base64 -d; echo
# open http://localhost:3000, user admin
```

### Demo files

Everything lives in [`hack/dev/`](hack/dev). You can read it, change it, or copy it into your own setup.

| File | Purpose |
| --- | --- |
| [`kind-config.yaml`](hack/dev/kind-config.yaml) | One control plane, two workers |
| [`prometheus-values.yaml`](hack/dev/prometheus-values.yaml) | kube-prometheus-stack tuned for kind: 30s scrapes, no Alertmanager |
| [`demo.yaml`](hack/dev/demo.yaml) | The `demo` namespace, the three workloads and their services |
| [`policies.yaml`](hack/dev/policies.yaml) | One `CastPolicy` for `web` and one for `jvm-api` |
| [`up.sh`](hack/dev/up.sh) | Creates the cluster and installs everything (`make dev-up`) |
| [`run.sh`](hack/dev/run.sh) | Port-forwards Prometheus and runs the controller (`make dev-run`) |

<details>
<summary><strong>hack/dev/policies.yaml</strong></summary>

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: web
  namespace: demo
spec:
  targetRef:
    kind: Deployment
    name: web
  mode: Recommend
---
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: jvm-api
  namespace: demo
spec:
  targetRef:
    kind: Deployment
    name: jvm-api
  mode: Recommend
```

</details>

<details>
<summary><strong>hack/dev/demo.yaml</strong></summary>

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: demo
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: web-app
  namespace: demo
data:
  app.py: |
    import http.server, math, os

    WORK = int(os.environ.get("WORK", "200000"))
    BALLAST = b"x" * (int(os.environ.get("BALLAST_MB", "64")) * 1024 * 1024)

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            x = 0.0
            for i in range(WORK):
                x += math.sqrt(i)
            body = b"ok\n"
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *args):
            pass

    http.server.ThreadingHTTPServer(("", 8080), Handler).serve_forever()
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: demo
spec:
  replicas: 2
  selector:
    matchLabels: {app: web}
  template:
    metadata:
      labels: {app: web}
    spec:
      containers:
        - name: app
          image: python:3.12-alpine
          command: ["python", "/app/app.py"]
          ports:
            - containerPort: 8080
          resources:
            requests: {cpu: 500m, memory: 512Mi}
          volumeMounts:
            - name: app
              mountPath: /app
      volumes:
        - name: app
          configMap:
            name: web-app
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: demo
spec:
  selector: {app: web}
  ports:
    - port: 80
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: jvm-api
  namespace: demo
spec:
  replicas: 1
  selector:
    matchLabels: {app: jvm-api}
  template:
    metadata:
      labels: {app: jvm-api}
    spec:
      containers:
        - name: app
          image: eclipse-temurin:21-jdk
          command: ["jwebserver", "-b", "0.0.0.0", "-p", "8000", "-d", "/tmp"]
          env:
            - name: JAVA_TOOL_OPTIONS
              value: "-Xmx512m"
          ports:
            - containerPort: 8000
          resources:
            requests: {cpu: 500m, memory: 1Gi}
            limits: {memory: 1Gi}
---
apiVersion: v1
kind: Service
metadata:
  name: jvm-api
  namespace: demo
spec:
  selector: {app: jvm-api}
  ports:
    - port: 8000
      targetPort: 8000
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: loadgen
  namespace: demo
spec:
  replicas: 1
  selector:
    matchLabels: {app: loadgen}
  template:
    metadata:
      labels: {app: loadgen}
    spec:
      containers:
        - name: loadgen
          image: busybox:1.36
          command:
            - sh
            - -c
            - |
              while true; do
                wget -q -O /dev/null http://web.demo.svc.cluster.local
                wget -q -O /dev/null http://jvm-api.demo.svc.cluster.local:8000/
                sleep 0.1
              done
          resources:
            requests: {cpu: 10m, memory: 16Mi}
```

</details>

<details>
<summary><strong>hack/dev/prometheus-values.yaml</strong></summary>

```yaml
alertmanager:
  enabled: false
grafana:
  enabled: true
prometheus:
  prometheusSpec:
    scrapeInterval: 30s
    retention: 15d
    resources:
      requests:
        cpu: 100m
        memory: 512Mi
# kind does not expose these components, so scraping them only makes noise.
kubeEtcd:
  enabled: false
kubeControllerManager:
  enabled: false
kubeScheduler:
  enabled: false
kubeProxy:
  enabled: false
```

</details>

## Use it on your own cluster

There is no packaged release yet. Until v0.1.0 ships with a Helm chart, run the controller from source against any cluster your kubeconfig points at.

You need a Prometheus-compatible API that scrapes cAdvisor metrics (`container_cpu_usage_seconds_total` and `container_memory_working_set_bytes`). [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) does this out of the box. VictoriaMetrics, Thanos and Mimir work too.

```bash
make install    # installs the CRDs into the current kube context

# point it at your Prometheus (port-forward, ingress or in-cluster address)
go run ./cmd/main.go --prometheus-address=http://localhost:9090
```

Then point a policy at a workload:

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: checkout
  namespace: shop
spec:
  targetRef:
    kind: Deployment
    name: checkout
  mode: Recommend
  rightsizing:
    cpu:
      percentile: p95
      headroomPercent: 15
      min: 50m
      max: "4"
    memory:
      percentile: max
      headroomPercent: 20
      min: 64Mi
      max: 8Gi
    runtime: auto
```

```bash
kubectl apply -f checkout-policy.yaml
kubectl get castpol -n shop
```

With the default settings a policy stays in `Collecting` until it has about a day and a half of history, then moves to `Ready`. The recommendation is visible in the status during `Collecting` too; FreeCast just won't call it reliable yet. To see every FreeCast resource at once:

```bash
kubectl get freecast -A
```

## How it works

```mermaid
flowchart LR
    P[Prometheus or compatible] --> R[Recommender]
    K[Kubernetes API] --> R
    C[CastPolicy] --> R
    R --> S[CastPolicy status]
    R --> E[CastEvent audit trail]
    E --> CLI[fcast CLI and dashboards]
```

1. You create a `CastPolicy` that points at a Deployment, StatefulSet or DaemonSet.
2. FreeCast reads that workload's CPU and memory history from Prometheus. It matches pods by the naming pattern of their controller, so pods that were replaced days ago still count.
3. Usage goes into decaying histograms with 5% buckets. With the default 24 hour half-life, yesterday counts half as much as today and last week barely counts at all, so the result follows how the service behaves now.
4. CPU is sized from a high percentile (p95 by default) and memory from the observed peak, each with headroom on top. Memory peaks are never decayed: a spike from five days ago still matters, because running out of memory kills the pod.
5. For JVM and Go services, FreeCast reads the runtime's own settings (`-Xmx`, `MaxRAMPercentage`, `JAVA_TOOL_OPTIONS`, `GOMEMLIMIT` and friends) and never recommends less memory than the runtime needs.
6. The result lands in the policy's `status` with a lower bound, an upper bound and a confidence score. When it changes by more than 10%, a `CastEvent` records the new numbers and the reason.

From v0.2 on, an Actuator applies recommendations and an SLO Guard checks the result. See the [roadmap](#roadmap).

## Features

| Feature | Status |
| --- | --- |
| CPU and memory recommendations per container | done, v0.1 |
| Decaying usage histograms with confidence scores | done, v0.1 |
| JVM and Go aware memory floors | done, v0.1 |
| `CastEvent` audit trail with plain-language reasons | done, v0.1 |
| Pause any policy with an annotation | done, v0.1 |
| One-command local demo (`make dev-up`) | done, v0.1 |
| Prometheus metrics and Grafana dashboard | v0.1, in progress |
| `fcast` CLI: `status`, `simulate`, `report` | v0.1, in progress |
| Helm chart | v0.1, in progress |
| Automatic resizing (in-place or rolling restart) | planned, v0.2 |
| SLO Guard with automatic rollback | planned, v0.2 |
| Safety budgets and blackout windows | planned, v0.2 |
| Scaling on traffic (RPS, latency, queue depth) | planned, v0.3 |
| Predictive pre-scaling from daily and weekly patterns | planned, v0.3 |
| Scale to zero with request buffering | planned, v0.3 |
| Node consolidation and spot placement | planned, v0.4 |
| Cost in real money per workload | planned, v0.4 |
| GitOps write-back as pull requests | planned, v1.0 |
| `fcast explain` and an MCP server | planned, v1.0 |

## CastPolicy reference

| Field | Default | Meaning |
| --- | --- | --- |
| `spec.targetRef.kind` | required | `Deployment`, `StatefulSet` or `DaemonSet` |
| `spec.targetRef.name` | required | Workload name, same namespace as the policy. Cannot be changed later. |
| `spec.mode` | `Recommend` | `Off` or `Recommend` in v0.1. Automatic modes arrive in v0.2. |
| `spec.rightsizing.cpu.percentile` | `p95` | `p50`, `p90`, `p95`, `p99` or `max` |
| `spec.rightsizing.cpu.headroomPercent` | `15` | Extra on top of the percentile, 0 to 200 |
| `spec.rightsizing.memory.percentile` | `max` | Memory is sized from the peak by default, because running out is fatal |
| `spec.rightsizing.memory.headroomPercent` | `20` | Extra on top of the percentile |
| `spec.rightsizing.*.min` / `max` | none | Hard limits on any recommendation |
| `spec.rightsizing.runtime` | `auto` | `auto`, `jvm`, `go` or `none` |
| `spec.rightsizing.containers` | all | Only size these containers |
| `spec.rightsizing.historyWindow` | `336h` | How much history to consider (14 days) |
| `spec.rightsizing.halfLife` | `24h` | How fast old samples lose weight |

Short names: `castpol` for policies, `castev` for events. Category: `freecast`.

**Pausing a policy.** Add the annotation `freecast.io/paused: "true"` and FreeCast stops all work on that policy until you remove it:

```bash
kubectl annotate castpol checkout -n shop freecast.io/paused=true
kubectl annotate castpol checkout -n shop freecast.io/paused-
```

**Runtime detection.** With `runtime: auto`, a container counts as a JVM if it sets a JVM options variable or `JAVA_HOME`, runs `java` or `-jar`, or uses a JDK-style image. It counts as Go if it sets `GOMEMLIMIT` or `GOGC`. Only literal env values can be read; values that come from a ConfigMap or Secret are invisible to the controller, so set `runtime` yourself for those.

## Status, phases and conditions

| Phase | Meaning |
| --- | --- |
| `Pending` | Accepted but not processed yet, or the policy is `Off` |
| `Collecting` | Data is coming in. A recommendation may be shown but confidence is still low. |
| `Ready` | Confidence is high enough. The recommendation is reliable. |
| `Failed` | The target or the metrics can't be read. The conditions say why. |

| Condition | Reasons you may see |
| --- | --- |
| `Ready` | `RecommendationReady`, `LowConfidence`, `NoData`, `Paused`, `Disabled`, `TargetNotFound`, `QueryFailed` |
| `TargetFound` | `Found`, `TargetNotFound`, `UnsupportedKind` |
| `MetricsAvailable` | `Found`, `NoData`, `QueryFailed` |

A quick way to read them:

```bash
kubectl get castpol checkout -n shop \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}: {.message}{"\n"}{end}'
```

**Confidence** runs from 0 to 100. It grows with how much history there is (full at 72 hours) and how many samples (full at 288). A new deployment starts near 0.

## CastEvents

A `CastEvent` is a read-only record of one decision. Its spec can't be edited after it is created; only its result moves forward.

```bash
kubectl get castev -n demo
```

```
NAME                      TYPE             TARGET    RESULT     AGE
jvm-api-20261205-172224   Recommendation   jvm-api   Recorded   35s
web-20261205-172224       Recommendation   web       Recorded   35s
```

Each event stores the before and after resources, the metric values used (for example `app.cpu.p95: 37m` and the sample count) and a short reason. A new event is written when a policy first becomes `Ready` and whenever a target moves by more than 10%, so they don't pile up.

In v0.2 the same object will track applied changes through `Applied`, `Verifying`, `Verified` or `RolledBack`, which makes any change one command away from being undone.

Events are owned by their policy. Delete the policy and its events go with it.

## Controller flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `--prometheus-address` | required | Prometheus-compatible API, for example `http://prometheus-operated.monitoring:9090` |
| `--prometheus-bearer-token-file` | none | File with a bearer token. Read on every request, so rotated tokens keep working. |
| `--prometheus-insecure-skip-verify` | `false` | Skip TLS verification. Development only. |
| `--recommend-interval` | `5m` | How often each policy is recomputed |
| `--metrics-step` | `5m` | Resolution of history queries. 5m keeps 14 days near 4,000 points per pod. |
| `--ready-confidence` | `50` | Confidence a policy needs before it is `Ready` and records events |

The usual controller-runtime flags (`--health-probe-bind-address`, `--leader-elect`, `--metrics-bind-address` and the `--zap-*` logging flags) work as well.

## More policy examples

<details>
<summary><strong>A StatefulSet, ignoring a sidecar</strong></summary>

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: orders-db
  namespace: data
spec:
  targetRef:
    kind: StatefulSet
    name: orders-db
  rightsizing:
    containers: ["postgres"]   # leave the metrics exporter alone
    cpu:
      percentile: p99
      headroomPercent: 25
    memory:
      min: 1Gi
```

</details>

<details>
<summary><strong>A JVM whose options come from a ConfigMap</strong></summary>

FreeCast can't see env values that come from a ConfigMap, so tell it the runtime and keep a sensible minimum:

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: payments
  namespace: shop
spec:
  targetRef:
    kind: Deployment
    name: payments
  rightsizing:
    runtime: jvm
    memory:
      min: 1536Mi
```

</details>

<details>
<summary><strong>A DaemonSet with a shorter memory window</strong></summary>

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: log-agent
  namespace: observability
spec:
  targetRef:
    kind: DaemonSet
    name: log-agent
  rightsizing:
    historyWindow: 168h   # 7 days
    halfLife: 12h
    cpu:
      percentile: p90
```

</details>

<details>
<summary><strong>A batch-style service sized from p99 with generous headroom</strong></summary>

```yaml
apiVersion: autoscaling.freecast.io/v1alpha1
kind: CastPolicy
metadata:
  name: report-builder
  namespace: analytics
spec:
  targetRef:
    kind: Deployment
    name: report-builder
  rightsizing:
    cpu:
      percentile: p99
      headroomPercent: 40
    memory:
      headroomPercent: 30
```

</details>

## How FreeCast compares to VPA

The Vertical Pod Autoscaler is the closest thing in core Kubernetes, and FreeCast borrows its histogram approach. The differences:

- FreeCast understands runtime memory models (JVM, Go), so it won't size a Java service below its heap.
- Every recommendation comes with a recorded reason and the inputs behind it.
- It is designed to work alongside HPA instead of conflicting with it.
- Automatic changes (from v0.2) are verified against your SLOs and rolled back on regression.
- It grows past single workloads into traffic scaling, node consolidation and cost.

If you already run VPA in `Auto` mode on a workload, don't point FreeCast at the same workload. Two controllers fighting over requests is never fun.

## Roadmap

| Release | Theme | What it adds |
| --- | --- | --- |
| **v0.1** | See it | Read-only recommendations, audit trail, dashboard, CLI, Helm chart |
| **v0.2** | Safe auto | Automatic resizing, SLO Guard, rollback, safety budgets, chaos tests in CI |
| **v0.3** | Traffic | Traffic-based scaling through HPA or KEDA, predictive pre-scaling, scale to zero |
| **v0.4** | Nodes and cost | Node consolidation, spot placement, cost per workload in money |
| **v1.0** | Production | GitOps pull requests, `fcast explain`, MCP server, security review, stable API |

## Development

```bash
make help        # every target, with a short description
make build       # build the controller binary into bin/
make test        # unit tests plus envtest controller tests
make manifests   # regenerate CRDs and RBAC from the Go markers
make generate    # regenerate DeepCopy code
make install     # install CRDs into the current kube context
make run         # run the controller locally

make dev-up      # local kind cluster with Prometheus, Grafana and demo apps
make dev-run     # run the controller against it with fast dev settings
make dev-down    # delete the dev cluster

make rebrand     # apply brand.env everywhere (see below)
```

The controller tests use envtest, which needs a local `etcd` and `kube-apiserver`. `make test` downloads them for you. To run `go test` directly, run `make setup-envtest` once first.

The CRDs are generated from the `// +kubebuilder:` comments in `api/v1alpha1`. Those comments are the schema: removing one removes a validation or a default from the API, so treat them as code.

### Renaming the project

The product name, domain, CLI name and Go module path are defined once, in `brand.env`. To rename everything (code, imports, CRD group, manifests, file paths, this README):

```bash
# edit brand.env, then
make rebrand
```

The tool rewrites every file from the old values to the new ones, regenerates `internal/brand`, and rebuilds. Go code never hard-codes the name; it uses the `internal/brand` package.

### Repository layout

```
api/v1alpha1/         CRD types: CastPolicy, CastEvent
cmd/                  controller entry point (CLI and other binaries later)
internal/brand/       product names, generated from brand.env
internal/controller/  the CastPolicy reconciler
internal/metrics/     metrics Source interface, Prometheus backend, test fake
internal/recommend/   histograms, confidence, runtime memory floors, recommendations
config/               kustomize manifests: CRDs, RBAC, samples
hack/dev/             local demo environment (kind, Prometheus, demo apps)
hack/rebrand/         the rename tool
brand.env             the single source of truth for naming
```

## Contributing

FreeCast is young, which makes it a good time to get involved. Bug reports, design feedback and pull requests are all welcome.

1. Open an issue before starting anything large, so we can agree on the approach.
2. Keep pull requests focused on one change.
3. Run `make test` and `make manifests generate` before pushing, and commit the generated files.
4. New behaviour needs tests. Anything that changes a workload needs a test proving it can be rolled back.

A good first contribution is trying the demo on your machine and opening an issue with what you saw, especially if something didn't work.

## License

FreeCast is licensed under the [Apache License 2.0](LICENSE).