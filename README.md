<p align="center">
  <img src="assets/freecast-logo.png" alt="FreeCast logo" width="180">
</p>

<h1 align="center">FreeCast</h1>

<p align="center">
  <strong>Size your Kubernetes workloads from what they actually use. Change things only when you can prove it is safe.</strong>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache%202.0-blue.svg" alt="License: Apache 2.0"></a>
  <a href="https://github.com/hyphen-ani/freecast/releases/latest"><img src="https://img.shields.io/github/v/release/hyphen-ani/freecast?sort=semver" alt="Latest release"></a>
  <a href="https://github.com/hyphen-ani/freecast/actions/workflows/ci.yaml"><img src="https://github.com/hyphen-ani/freecast/actions/workflows/ci.yaml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/status-early%20development-orange.svg" alt="Status: early development">
  <img src="https://img.shields.io/badge/API-v1alpha1-purple.svg" alt="API: v1alpha1">
  <a href="https://goreportcard.com/report/github.com/hyphen-ani/freecast"><img src="https://goreportcard.com/badge/github.com/hyphen-ani/freecast" alt="Go Report Card"></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.24+">
  <img src="https://img.shields.io/badge/Kubernetes-operator-326CE5?logo=kubernetes&logoColor=white" alt="Kubernetes operator">
  <img src="https://img.shields.io/badge/built%20with-kubebuilder-326CE5" alt="Built with kubebuilder">
  <img src="https://img.shields.io/badge/metrics-Prometheus-E6522C?logo=prometheus&logoColor=white" alt="Prometheus">
  <img src="https://img.shields.io/badge/dashboards-Grafana-F46800?logo=grafana&logoColor=white" alt="Grafana">
  <img src="https://img.shields.io/badge/install-Helm%20(OCI)-0F1689?logo=helm&logoColor=white" alt="Install with Helm">
  <img src="https://img.shields.io/badge/images-amd64%20%7C%20arm64-2496ED?logo=docker&logoColor=white" alt="Images for amd64 and arm64">
  <img src="https://img.shields.io/badge/dev%20cluster-kind-2E8B57" alt="kind">
</p>

<p align="center">
  <img src="https://img.shields.io/badge/rightsizing-CPU%20%2B%20memory-informational" alt="Rightsizing">
  <img src="https://img.shields.io/badge/JVM%20%26%20Go-memory%20aware-informational" alt="JVM and Go memory aware">
  <img src="https://img.shields.io/badge/FinOps-cost%20optimization-informational" alt="FinOps">
  <img src="https://img.shields.io/badge/audit-trail-informational" alt="Audit trail">
  <img src="https://img.shields.io/badge/CLI-fcast-informational" alt="CLI: fcast">
  <img src="https://img.shields.io/badge/Grafana-dashboard%20included-F46800?logo=grafana&logoColor=white" alt="Grafana dashboard included">
  <img src="https://img.shields.io/badge/PRs-welcome-brightgreen.svg" alt="PRs welcome">
  <a href="https://github.com/hyphen-ani/freecast/stargazers"><img src="https://img.shields.io/github/stars/hyphen-ani/freecast?style=social" alt="GitHub stars"></a>
</p>

---

FreeCast is an open-source Kubernetes operator, written in Go, that watches how your workloads really behave and tells you how much CPU and memory they need. In later releases it will also apply those changes for you, scale on real traffic, pack pods onto fewer nodes, and undo anything that makes your service worse.

It runs entirely inside your cluster. Your metrics never leave it.

> **Project status:** [v0.1.0](https://github.com/hyphen-ani/freecast/releases/tag/v0.1.0) is out. It is read-only: it recommends, it never changes a workload, so it is safe to run on any cluster. Features marked *planned* below are not built yet. The API is `v1alpha1`, so expect breaking changes until v1.0.

## Contents

- [Why this exists](#why-this-exists)
- [Philosophy](#philosophy)
- [What it looks like](#what-it-looks-like)
- [Install](#install)
- [Try the demo](#try-the-demo)
- [Dashboards and metrics](#dashboards-and-metrics)
- [The fcast command line](#the-fcast-command-line)
- [Your first policy](#your-first-policy)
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

## Install

You need a cluster with a Prometheus-compatible API that scrapes cAdvisor metrics (`container_cpu_usage_seconds_total` and `container_memory_working_set_bytes`). [kube-prometheus-stack](https://github.com/prometheus-community/helm-charts/tree/main/charts/kube-prometheus-stack) does this out of the box. VictoriaMetrics, Thanos and Mimir work too.

### With Helm

The chart is published as an OCI artifact on GitHub Container Registry. Images are built for amd64 and arm64.

```bash
helm install freecast oci://ghcr.io/hyphen-ani/charts/freecast --version 0.1.0 \
  -n freecast-system --create-namespace \
  --set prometheus.address=http://prometheus-operated.monitoring.svc:9090
```

If you run kube-prometheus-stack, turn on the ServiceMonitor and the dashboard too. The `release` label must match your kube-prometheus-stack release name:

```bash
helm install freecast oci://ghcr.io/hyphen-ani/charts/freecast --version 0.1.0 \
  -n freecast-system --create-namespace \
  --set prometheus.address=http://prometheus-operated.monitoring.svc:9090 \
  --set serviceMonitor.enabled=true \
  --set serviceMonitor.labels.release=monitoring \
  --set grafanaDashboard.enabled=true \
  --set grafanaDashboard.namespace=monitoring
```

Check that it's running:

```bash
kubectl -n freecast-system get pods
kubectl -n freecast-system logs deploy/freecast --tail=20
```

### Chart values

| Value | Default | Meaning |
| --- | --- | --- |
| `prometheus.address` | required | Prometheus-compatible API |
| `prometheus.bearerTokenSecret.name` / `.key` | none / `token` | Secret holding a bearer token for that API |
| `prometheus.insecureSkipVerify` | `false` | Skip TLS verification. Development only. |
| `controller.recommendInterval` | `5m` | How often each policy is recomputed |
| `controller.metricsStep` | `5m` | Resolution of history queries |
| `controller.readyConfidence` | `50` | Confidence a policy needs before it is `Ready` |
| `controller.logLevel` | `info` | `debug`, `info` or `error` |
| `replicaCount` | `1` | More than 1 runs standbys through leader election |
| `metrics.port` | `8080` | Port for the `freecast_` metrics |
| `serviceMonitor.enabled` | `false` | Create a ServiceMonitor (needs the Prometheus Operator) |
| `serviceMonitor.labels` | `{}` | Extra labels, for example `release: monitoring` |
| `grafanaDashboard.enabled` | `false` | Ship the dashboard as a ConfigMap for the Grafana sidecar |
| `grafanaDashboard.namespace` | release namespace | Put it where your Grafana sidecar looks |
| `image.repository` / `image.tag` | `ghcr.io/hyphen-ani/freecast-controller` / chart's `appVersion` | Controller image |
| `resources` | 50m / 128Mi requests, 512Mi limit | Controller resources |

The controller runs as non-root with a read-only root filesystem and no Linux capabilities. Its RBAC is read-only for workloads: it can read Deployments, StatefulSets and DaemonSets, and write only its own policies' status and events. The chart also adds FreeCast permissions to Kubernetes' built-in `admin`, `edit` and `view` roles, so namespace editors can create policies and viewers can read them.

### Without Helm

Every release includes a single manifest. Download it, set `--prometheus-address` in the manager's args, then apply it:

```bash
curl -sSLO https://github.com/hyphen-ani/freecast/releases/download/v0.1.0/install.yaml
# edit --prometheus-address in install.yaml
kubectl apply -f install.yaml
```

### The fcast CLI

Download it from the [release page](https://github.com/hyphen-ani/freecast/releases/latest). Builds exist for macOS and Linux, on amd64 and arm64.

```bash
# macOS, Apple Silicon
curl -sSL https://github.com/hyphen-ani/freecast/releases/download/v0.1.0/fcast_v0.1.0_darwin_arm64.tar.gz | tar -xz fcast
sudo mv fcast /usr/local/bin/

# Linux, amd64
curl -sSL https://github.com/hyphen-ani/freecast/releases/download/v0.1.0/fcast_v0.1.0_linux_amd64.tar.gz | tar -xz fcast
sudo mv fcast /usr/local/bin/

fcast --version
```

Swap in `darwin_amd64` or `linux_arm64` for the other platforms.

### Upgrading

Helm installs CRDs once and never touches them again on upgrade. Apply the new CRDs first, then upgrade the chart:

```bash
kubectl apply -f https://raw.githubusercontent.com/hyphen-ani/freecast/<new-version>/charts/freecast/crds/autoscaling.freecast.io_castpolicies.yaml
kubectl apply -f https://raw.githubusercontent.com/hyphen-ani/freecast/<new-version>/charts/freecast/crds/autoscaling.freecast.io_castevents.yaml
helm upgrade freecast oci://ghcr.io/hyphen-ani/charts/freecast --version <new-version> -n freecast-system --reuse-values
```

### Uninstalling

```bash
helm uninstall freecast -n freecast-system
# the CRDs stay behind on purpose; removing them deletes every policy and event
kubectl delete crd castpolicies.autoscaling.freecast.io castevents.autoscaling.freecast.io
```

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

make build-cli
./bin/fcast status -n demo         # the same thing, easier to read
```

Then open the Grafana dashboard to see it as charts (see [Dashboards and metrics](#dashboards-and-metrics)):

```bash
kubectl -n monitoring port-forward svc/monitoring-grafana 3000:80
# open http://localhost:3000, Dashboards > FreeCast: Rightsizing overview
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

The dev run uses settings that make results show up in minutes instead of days: 30 second samples, a 30 second loop and `--ready-confidence=0`. On a real cluster you'd keep the defaults (see [controller flags](#controller-flags)). Because confidence stays low in such a short run, pass `--min-confidence 0` to `fcast simulate` and `fcast report` while you play with the demo.

### Demo files

Everything lives in [`hack/dev/`](hack/dev). You can read it, change it, or copy it into your own setup.

| File | Purpose |
| --- | --- |
| [`kind-config.yaml`](hack/dev/kind-config.yaml) | One control plane, two workers |
| [`prometheus-values.yaml`](hack/dev/prometheus-values.yaml) | kube-prometheus-stack tuned for kind: 30s scrapes, no Alertmanager, and a scrape job for the controller running on your machine |
| [`demo.yaml`](hack/dev/demo.yaml) | The `demo` namespace, the three workloads and their services |
| [`policies.yaml`](hack/dev/policies.yaml) | One `CastPolicy` for `web` and one for `jvm-api` |
| [`up.sh`](hack/dev/up.sh) | Creates the cluster, installs Prometheus and Grafana, loads the dashboards and deploys the demo apps (`make dev-up`) |
| [`run.sh`](hack/dev/run.sh) | Port-forwards Prometheus and runs the controller with its metrics on port 8080 (`make dev-run`) |
| [`dashboards/freecast-overview.json`](dashboards/freecast-overview.json) | The Grafana dashboard, loaded automatically by `make dev-up` |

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
    # Scrape the controller while it runs on your machine (make dev-run).
    # host.docker.internal works with Docker Desktop and OrbStack. On Linux,
    # use the kind network gateway instead:
    #   docker network inspect kind -f '{{(index .IPAM.Config 0).Gateway}}'
    additionalScrapeConfigs:
      - job_name: freecast-dev
        scrape_interval: 15s
        static_configs:
          - targets: ["host.docker.internal:8080"]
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

## Dashboards and metrics

FreeCast exports its own Prometheus metrics and ships a Grafana dashboard built on them. In the demo, both are wired up for you.

### Open the dashboard in the demo

`make dev-up` loads the dashboard into Grafana, and `make dev-run` exposes the controller's metrics on port 8080, where Prometheus scrapes them. With `make dev-run` running, in another terminal:

```bash
# 1. Grafana
kubectl -n monitoring port-forward svc/monitoring-grafana 3000:80

# 2. the admin password (the user is admin)
kubectl -n monitoring get secret monitoring-grafana \
  -o jsonpath='{.data.admin-password}' | base64 -d; echo
```

Open http://localhost:3000, sign in, then go to **Dashboards > FreeCast: Rightsizing overview**. Pick a namespace and a policy at the top.

A few checks if a panel is empty:

```bash
# the controller is exporting metrics
curl -s localhost:8080/metrics | grep '^freecast_' | head

# Prometheus is scraping it: the freecast-dev target should be UP
open http://localhost:9090/targets      # dev-run already port-forwards Prometheus

# the dashboard ConfigMap was loaded
kubectl -n monitoring get configmap -l grafana_dashboard=1
```

If the `freecast-dev` target is DOWN with a DNS error, you're probably on Linux or Colima, where `host.docker.internal` doesn't exist. Use the kind network gateway from the comment in [`prometheus-values.yaml`](hack/dev/prometheus-values.yaml), then run `make dev-up` again. After editing the dashboard JSON, `make dev-up` also reloads it.

### What the dashboard shows

| Panel | What it tells you |
| --- | --- |
| CPU that could be freed | Requested minus recommended CPU, across all replicas of every ready policy |
| Memory that could be freed | The same for memory |
| Policies ready / failing | How many policies have a usable recommendation, and how many can't read their target or metrics |
| CPU per pod | For the selected policy: the busiest pod's real CPU use, today's request, the recommendation and its upper bound |
| Memory per pod | The same for memory. A recommendation far above real usage usually means a JVM or Go floor is holding it up, which is on purpose. |
| Recommendations | A table of every container: request, recommendation and a confidence gauge |
| Confidence | How each policy's confidence grows over time |
| CastEvents recorded per hour | How often recommendations changed enough (more than 10%) to be recorded |
| Metrics backend | p95 query latency and error rate against Prometheus |

### Exported metrics

All metrics are prefixed with `freecast_` and come from the policies' status, so they always match what `kubectl` and `fcast` show.

| Metric | Labels | Meaning |
| --- | --- | --- |
| `freecast_recommendation_cpu_cores` | namespace, policy, target_kind, target, container, bound | Recommended CPU; `bound` is `target`, `lower` or `upper` |
| `freecast_recommendation_memory_bytes` | same | Recommended memory |
| `freecast_request_cpu_cores` | namespace, policy, target_kind, target, container | CPU the pod spec requests today |
| `freecast_request_memory_bytes` | same | Memory the pod spec requests today |
| `freecast_recommendation_confidence` | namespace, policy, container | 0 to 100 |
| `freecast_policy_phase` | namespace, policy, phase | 1 for the current phase, 0 for the others |
| `freecast_potential_savings_cpu_cores` | namespace, policy | (request minus target) times replicas. Negative means under-provisioned. |
| `freecast_potential_savings_memory_bytes` | namespace, policy | The same for memory |
| `freecast_cast_events_total` | namespace, type | CastEvents created |
| `freecast_metrics_query_duration_seconds` | query, result | Histogram of history query latency, with `result` = `success` or `error` |

Some queries to start from:

```promql
# total CPU you could free, in cores
sum(freecast_potential_savings_cpu_cores)

# the ten most over-provisioned workloads by memory
topk(10, freecast_potential_savings_memory_bytes)

# policies that need attention
freecast_policy_phase{phase="Failed"} == 1
```

### Use the dashboard with your own Grafana

The dashboard is a plain JSON file: [`dashboards/freecast-overview.json`](dashboards/freecast-overview.json). It asks for a Prometheus data source when you open it, so it works with any Prometheus-compatible backend.

**Import it by hand:** in Grafana, go to **Dashboards > New > Import**, upload the JSON file, and pick your Prometheus data source.

**Or load it through the Grafana sidecar** (kube-prometheus-stack and the Grafana Helm chart both support this):

```bash
kubectl -n monitoring create configmap freecast-dashboards \
  --from-file=dashboards/ --dry-run=client -o yaml | kubectl apply --server-side -f -
kubectl -n monitoring label configmap freecast-dashboards grafana_dashboard=1 --overwrite
```

**Or let the Helm chart do it:** `--set grafanaDashboard.enabled=true` ships the same ConfigMap with the chart (see [Install](#install)).

**Make sure Prometheus scrapes the controller.** With the Helm chart, set `serviceMonitor.enabled=true`. When you run the controller from source, start it with `--metrics-bind-address=:8080 --metrics-secure=false` and add a scrape job for that address.

## The fcast command line

`fcast` reads policies and events from the cluster and turns them into something you can read at a glance or paste into an issue. It never changes anything.

```bash
make build-cli            # builds bin/fcast
./bin/fcast --help
```

It takes the usual kubectl flags: `--kubeconfig`, `--context`, `-n` for a namespace and `-A` for all namespaces.

### fcast status

Every policy with its phase, confidence, and CPU and memory per pod (today's request → recommendation). The examples in this section use the demo's numbers; confidence depends on how long FreeCast has been watching.

```
$ fcast status -n demo
NAME     TARGET              PHASE  CONFIDENCE  CPU PER POD   MEMORY PER POD   UPDATED
jvm-api  Deployment/jvm-api  Ready  87          500m → 25m    1.00Gi → 768Mi   20s
web      Deployment/web      Ready  87          500m → 43m    512Mi → 93Mi     20s
```

Give it a policy name for the full picture: each container's target and range, the conditions, and the reason behind the latest recommendation.

```bash
fcast status web -n demo
```

### fcast simulate

What would change if every trusted recommendation were applied now, per container and in total:

```
$ fcast simulate -n demo
WORKLOAD      CONTAINER  PODS  CPU REQUEST          MEMORY REQUEST
demo/jvm-api  app        1     500m → 25m (-95%)    1.00Gi → 768Mi (-25%)
demo/web      app        2     500m → 43m (-91%)    512Mi → 93Mi (-82%)

Across 2 workloads (3 pods): CPU requests 1.50 → 0.11 cores (-93%), memory requests 2.00Gi → 954Mi (-53%).

Nothing was changed. Use -o patch to get kubectl commands you can review and apply yourself.
```

`-o patch` prints one `kubectl patch` command per workload. Read them before running anything: applying a patch restarts that workload's pods.

### fcast report

A Markdown report you can drop into an issue, a doc or a chat message: totals, the biggest opportunities, under-provisioned workloads, policies that aren't ready yet, and recent activity.

```bash
fcast report -A > waste-report.md        # Markdown
fcast report -A -o json                  # for scripts and CI
```

```markdown
## Summary

|             | Requested | Recommended | Could free   |
| ----------- | --------: | ----------: | -----------: |
| CPU (cores) |      1.50 |        0.11 | 1.39 (93%)   |
| Memory      |    2.00Gi |       954Mi | 1.07Gi (53%) |
```

### Common flags

| Flag | Commands | Default | Meaning |
| --- | --- | --- | --- |
| `--min-confidence` | simulate, report | `50` | Leave out recommendations below this confidence. They are listed separately, never added to totals. |
| `-o, --output` | simulate | `table` | `table` or `patch` |
| `-o, --output` | report | `markdown` | `markdown` or `json` |
| `--since` | report | `7d` | Window for the activity section, like `7d` or `36h` |
| `--top` | report | `10` | How many workloads to list as biggest opportunities |

The totals in `simulate`, `report` and the Grafana dashboard use the same rule: only containers that have a request are counted, multiplied by the number of replicas. So the three always agree.

## Your first policy

Once FreeCast is [installed](#install), point a policy at a workload:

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
fcast status -A
```

A day or two later, see what your cluster could give back:

```bash
fcast report -A > waste-report.md
```

### Running from source

To hack on FreeCast, run the controller on your machine against any cluster your kubeconfig points at:

```bash
make install    # installs the CRDs into the current kube context

# point it at your Prometheus (port-forward, ingress or in-cluster address)
go run ./cmd/main.go \
  --prometheus-address=http://localhost:9090 \
  --metrics-bind-address=:8080 --metrics-secure=false   # optional: expose freecast_ metrics for Grafana
```

## How it works

```mermaid
flowchart LR
    P[Prometheus or compatible] --> R[Recommender]
    K[Kubernetes API] --> R
    C[CastPolicy] --> R
    R --> S[CastPolicy status]
    R --> E[CastEvent audit trail]
    S --> M[freecast_ metrics]
    M --> G[Grafana dashboard]
    S --> CLI[fcast CLI]
    E --> CLI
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
| Prometheus metrics (`freecast_*`) and a Grafana dashboard | done, v0.1 |
| `fcast` CLI: `status`, `simulate`, `report` | done, v0.1 |
| Helm chart (OCI), multi-arch images, CLI binaries | done, v0.1 |
| CI: lint, tests, generated-file check, install on kind | done, v0.1 |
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
| `--metrics-bind-address` | `0` (off) | Where to serve the `freecast_` metrics, for example `:8080` or `:8443` |
| `--metrics-secure` | `true` | Serve metrics over HTTPS with authentication. Set `false` for plain HTTP in development. |
| `--health-probe-bind-address` | `:8081` | Health and readiness probes. Change it if the port is taken. |

The usual controller-runtime flags (`--leader-elect` and the `--zap-*` logging flags) work as well.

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
| **v0.1** (released) | See it | Read-only recommendations, audit trail, dashboard, CLI, Helm chart |
| **v0.2** | Safe auto | Automatic resizing, SLO Guard, rollback, safety budgets, chaos tests in CI |
| **v0.3** | Traffic | Traffic-based scaling through HPA or KEDA, predictive pre-scaling, scale to zero |
| **v0.4** | Nodes and cost | Node consolidation, spot placement, cost per workload in money |
| **v1.0** | Production | GitOps pull requests, `fcast explain`, MCP server, security review, stable API |

What changed in each release is in the [changelog](CHANGELOG.md).

## Development

```bash
make help        # every target, with a short description
make build       # build the controller binary into bin/
make build-cli   # build fcast into bin/ (VERSION=v0.1.0 to stamp a version)
make test        # unit tests plus envtest controller tests
make manifests   # regenerate CRDs and RBAC from the Go markers
make generate    # regenerate DeepCopy code
make install     # install CRDs into the current kube context
make run         # run the controller locally
make lint        # golangci-lint

make dev-up      # local kind cluster with Prometheus, Grafana, the dashboard and demo apps
make dev-run     # run the controller on your machine with fast dev settings and metrics on :8080
make dev-deploy  # build the image and install the Helm chart into the dev cluster instead
make dev-down    # delete the dev cluster

make helm-sync   # copy the generated CRDs and dashboards into the chart
make helm-lint   # lint and render the chart
make helm-package VERSION=v0.1.0   # package the chart into dist/

make rebrand     # apply brand.env everywhere (see below)
```

Use either `make dev-run` or `make dev-deploy`, not both at once, so only one controller is active.

If `make lint` fails on your machine with "export data version ... is greater than maximum supported version", your local Go is newer than golangci-lint supports. Run it with the project's Go version instead: `GOTOOLCHAIN=go$(awk '/^go /{print $2}' go.mod) make lint`. CI always uses the version in `go.mod`.

### Continuous integration and releases

Every pull request runs five jobs: lint, tests with coverage, a check that generated files (CRDs, DeepCopy code, the chart's copies) are committed, Helm lint, and a smoke test that installs the chart on a kind cluster and waits for the controller to reconcile a policy.

Pushing a `v*` tag runs the release workflow. It publishes the controller image for amd64 and arm64, pushes the chart to `oci://ghcr.io/hyphen-ani/charts`, and creates a GitHub Release with the `fcast` binaries, the packaged chart and `install.yaml`.

```bash
git tag -a v0.2.0 -m "FreeCast v0.2.0"
git push origin v0.2.0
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
cmd/main.go           controller entry point
cmd/fcast/            the command line tool
internal/brand/       product names, generated from brand.env
internal/cli/         fcast commands: status, simulate, report
internal/controller/  the CastPolicy reconciler
internal/metrics/     metrics Source interface, Prometheus backend, test fake
internal/recommend/   histograms, confidence, runtime memory floors, recommendations
internal/telemetry/   the freecast_ Prometheus metrics
config/               kustomize manifests: CRDs, RBAC, samples
charts/freecast/      the Helm chart
dashboards/           Grafana dashboards
hack/dev/             local demo environment (kind, Prometheus, Grafana, demo apps)
.github/workflows/    CI and release pipelines
CHANGELOG.md          what changed in each release
hack/rebrand/         the rename tool
brand.env             the single source of truth for naming
```

## Contributing

FreeCast is young and new, which makes it a good time to get involved. Bug reports, design feedback and pull requests are all welcome.

1. Open an issue before starting anything large, so we can agree on the approach.
2. Keep pull requests focused on one change.
3. Run `make test` and `make manifests generate` before pushing, and commit the generated files.
4. New behaviour needs tests. Anything that changes a workload needs a test proving it can be rolled back.

A good first contribution is trying the demo on your machine and opening an issue with what you saw, especially if something didn't work.

## License

FreeCast is licensed under the [Apache License 2.0](LICENSE).