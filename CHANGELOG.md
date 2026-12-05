# Changelog

## v0.1.0

The first release. FreeCast is read-only in this version: it recommends and never changes a workload.

### Added

- `CastPolicy` and `CastEvent` APIs (`autoscaling.freecast.io/v1alpha1`) with validation, defaults and immutability rules.
- CPU and memory recommendations per container from decaying usage histograms, with lower and upper bounds and a confidence score.
- JVM and Go aware memory floors: FreeCast reads `-Xmx`, `MaxRAMPercentage`, JVM option variables and `GOMEMLIMIT`, and never recommends less memory than the runtime needs.
- Audit trail: a `CastEvent` with the inputs and a plain-language reason whenever a recommendation changes by more than 10%.
- Pause any policy with the `freecast.io/paused` annotation.
- `freecast_` Prometheus metrics and a Grafana dashboard.
- `fcast` CLI with `status`, `simulate` (including `-o patch`) and `report` (Markdown or JSON).
- Helm chart (OCI on GHCR) with optional ServiceMonitor and Grafana dashboard.
- One-command local demo: `make dev-up`, `make dev-run`.
