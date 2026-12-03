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
</p>

---

FreeCast is an open-source Kubernetes operator, written in Go, that watches how your workloads really behave and tells you how much CPU and memory they need. In later releases it will also apply those changes for you, scale on real traffic, pack pods onto fewer nodes, and undo anything that makes your service worse.

It runs entirely inside your cluster. Your metrics never leave it.

> **Project status:** FreeCast is in early development. The first release, v0.1, is read-only: it recommends, it never changes anything. Features marked *planned* below are not built yet. Expect breaking changes to the `v1alpha1` API until v1.0.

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
2. FreeCast reads that workload's CPU and memory usage from Prometheus (any Prometheus-compatible API works: Prometheus, VictoriaMetrics, Thanos, Mimir).
3. Usage goes into decaying histograms, so last Tuesday counts more than last month. CPU is sized from a high percentile, memory from the observed peak, each with headroom on top.
4. For JVM and Go services, FreeCast also reads the runtime's own memory settings, so it never recommends less memory than the heap needs.
5. The result lands in the policy's `status`, with a lower bound, an upper bound and a confidence score. When the recommendation changes in a meaningful way, a `CastEvent` records it.

From v0.2 on, an Actuator applies recommendations and an SLO Guard checks the result. See the [roadmap](#roadmap).

## Features

| Feature | Status |
| --- | --- |
| CPU and memory recommendations per container | v0.1, in progress |
| Decaying usage histograms with confidence scores | v0.1, in progress |
| JVM and Go aware memory floors | v0.1, in progress |
| `CastEvent` audit trail | v0.1, in progress |
| Prometheus metrics and Grafana dashboard | v0.1, in progress |
| `fcast` CLI: `status`, `simulate`, `report` | v0.1, in progress |
| Automatic resizing (in-place or rolling restart) | planned, v0.2 |
| SLO Guard with automatic rollback | planned, v0.2 |
| Safety budgets, blackout windows, kill switch | planned, v0.2 |
| Scaling on traffic (RPS, latency, queue depth) | planned, v0.3 |
| Predictive pre-scaling from daily and weekly patterns | planned, v0.3 |
| Scale to zero with request buffering | planned, v0.3 |
| Node consolidation and spot placement | planned, v0.4 |
| Cost in real money per workload | planned, v0.4 |
| GitOps write-back as pull requests | planned, v1.0 |
| `fcast explain` and an MCP server | planned, v1.0 |

## Quick start

There is no packaged release yet. Until v0.1.0 ships with a Helm chart, you can run FreeCast from source against a local cluster.

### Prerequisites

- Go 1.24 or newer
- Docker (or OrbStack, Colima, Podman)
- [kind](https://kind.sigs.k8s.io/), `kubectl`, `helm`
- A Prometheus that scrapes cAdvisor metrics. [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) does this out of the box.

### Run it

```bash
git clone https://github.com/hyphen-ani/freecast.git
cd freecast

# a local cluster with Prometheus
kind create cluster --name freecast-dev
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm install monitoring prometheus-community/kube-prometheus-stack -n monitoring --create-namespace
kubectl -n monitoring port-forward svc/monitoring-kube-prometheus-prometheus 9090 &

# install the CRDs and run the controller on your machine
make install
go run ./cmd/main.go --prometheus-address=http://localhost:9090
```

### Point it at a workload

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

```
NAME       KIND         TARGET     MODE        PHASE        AGE
checkout   Deployment   checkout   Recommend   Collecting   2m
```

Once there is enough data, the phase moves to `Ready` and the recommendation appears in the status. The values below are illustrative:

```yaml
status:
  phase: Ready
  recommendation:
    containers:
      - name: app
        current:    {cpu: "1",   memory: 2Gi}
        target:     {cpu: 359m,  memory: 732Mi}
        lowerBound: {cpu: 250m,  memory: 610Mi}
        upperBound: {cpu: 520m,  memory: 900Mi}
        confidence: 87
```

To see every FreeCast resource at once:

```bash
kubectl get freecast -A
```

## CastPolicy reference

| Field | Default | Meaning |
| --- | --- | --- |
| `spec.targetRef.kind` | required | `Deployment`, `StatefulSet` or `DaemonSet` |
| `spec.targetRef.name` | required | Workload name, same namespace as the policy. Cannot be changed later. |
| `spec.mode` | `Recommend` | `Off` or `Recommend` in v0.1. Automatic modes arrive in v0.2. |
| `spec.rightsizing.cpu.percentile` | `p95` | Which point of the usage distribution to size from |
| `spec.rightsizing.cpu.headroomPercent` | `15` | Extra on top of the percentile, 0 to 200 |
| `spec.rightsizing.memory.percentile` | `max` | Memory is sized from the peak by default, because running out is fatal |
| `spec.rightsizing.memory.headroomPercent` | `20` | Extra on top of the percentile |
| `spec.rightsizing.*.min` / `max` | none | Hard limits on any recommendation |
| `spec.rightsizing.runtime` | `auto` | `auto`, `jvm`, `go` or `none` |
| `spec.rightsizing.containers` | all | Only size these containers |
| `spec.rightsizing.historyWindow` | `336h` | How much history to consider (14 days) |
| `spec.rightsizing.halfLife` | `24h` | How fast old samples lose weight |

Short names: `castpol` for policies, `castev` for events.

## CastEvents

A `CastEvent` is a read-only record of one decision. Its spec can't be edited after it is created; only its result moves forward.

```bash
kubectl get castev -n shop
```

```
NAME                      TYPE             TARGET     RESULT     AGE
checkout-20261204-1015    Recommendation   checkout   Recorded   3h
```

Each event stores the before and after resources, the metric values used (for example `cpu.p95: 312m` over `4032` samples) and a short reason. In v0.2 the same object will track applied changes through `Applied`, `Verifying`, `Verified` or `RolledBack`, which makes any change one command away from being undone.

Events are owned by their policy. Delete the policy and its events go with it.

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

The detailed plan, with every step, lives in the project design doc and in GitHub milestones.

## Development

```bash
make help        # every target, with a short description
make build       # build the controller binary into bin/
make test        # unit tests plus envtest controller tests
make manifests   # regenerate CRDs and RBAC from the Go markers
make generate    # regenerate DeepCopy code
make install     # install CRDs into the current kube context
make run         # run the controller locally
```

The CRDs are generated from the `// +kubebuilder:` comments in `api/v1alpha1`. Those comments are the schema: removing one removes a validation or a default from the API, so treat them as code.

### Renaming the project

The product name, domain, CLI name and Go module path are defined once, in `brand.env`. To rename everything (code, imports, CRD group, manifests, file paths):

```bash
# edit brand.env, then
make rebrand
```

The tool rewrites every file from the old values to the new ones, regenerates `internal/brand`, and rebuilds. Go code never hard-codes the name; it uses the `internal/brand` package.

### Repository layout

```
api/v1alpha1/        CRD types: CastPolicy, CastEvent
cmd/                 controller entry point (CLI and other binaries later)
internal/brand/      product names, generated from brand.env
internal/controller/ reconcilers
internal/metrics/    metrics Source interface and Prometheus backend
config/              kustomize manifests: CRDs, RBAC, samples
hack/rebrand/        the rename tool
brand.env            the single source of truth for naming
```

## Contributing

FreeCast is young, which makes it a good time to get involved. Bug reports, design feedback and pull requests are all welcome.

1. Open an issue before starting anything large, so we can agree on the approach.
2. Keep pull requests focused on one change.
3. Run `make test` and `make manifests generate` before pushing, and commit the generated files.
4. New behaviour needs tests. Anything that changes a workload needs a test proving it can be rolled back.

## License

FreeCast is licensed under the [Apache License 2.0](LICENSE).