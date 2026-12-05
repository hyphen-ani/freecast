#!/usr/bin/env bash
# Runs the controller on your machine against the dev cluster.
# Run it through: make dev-run
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
CLUSTER="${DEV_CLUSTER:?DEV_CLUSTER is not set; run this through make dev-run}"
kubectl config use-context "kind-$CLUSTER" >/dev/null

kubectl apply -f hack/dev/policies.yaml

kubectl -n monitoring port-forward svc/monitoring-kube-prometheus-prometheus 9090:9090 >/dev/null 2>&1 &
PORT_FORWARD=$!
trap 'kill $PORT_FORWARD 2>/dev/null || true' EXIT
sleep 2

# Dev settings: dense samples, fast loop, Ready as soon as data exists.
go run ./cmd/main.go \
  --prometheus-address=http://localhost:9090 \
  --metrics-bind-address=:8080 \
  --metrics-secure=false \
  --recommend-interval="${RECOMMEND_INTERVAL:-30s}" \
  --metrics-step="${METRICS_STEP:-30s}" \
  --ready-confidence="${READY_CONFIDENCE:-0}"
