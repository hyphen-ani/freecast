# FreeCast waste report

Scope: namespace demo. Generated 2026-12-05 18:38 UTC. 2 workloads with confident recommendations (3 pods).

## Summary

| | Requested | Recommended | Could free |
| --- | ---: | ---: | ---: |
| CPU (cores) | 1.50 | 0.10 | 1.40 (93%) |
| Memory | 2.00Gi | 954Mi | 1.07Gi (53%) |

## Biggest opportunities

| Workload | Pods | CPU per pod | Memory per pod | Confidence |
| --- | ---: | --- | --- | ---: |
| demo/web (Deployment) | 2 | 500m → 37m | 512Mi → 93Mi | 0 |
| demo/jvm-api (Deployment) | 1 | 500m → 27m | 1.00Gi → 768Mi | 0 |

## Activity

4 recommendation changes recorded in the last 7d.

---

Totals are requests summed across all replicas. Recommendations use p95 CPU and peak memory with headroom by default, and never go below a container's JVM or Go memory floor. This version of FreeCast only recommends: nothing was changed.
