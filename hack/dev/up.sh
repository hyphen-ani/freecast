#!/usr/bin/env bash
# Creates the local dev cluster with Prometheus, Grafana and demo workloads.
# Run it through: make dev-up
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
CLUSTER="${DEV_CLUSTER:?DEV_CLUSTER is not set; run this through make dev-up}"

if ! kind get clusters | grep -qx "$CLUSTER"; then
  kind create cluster --name "$CLUSTER" --config hack/dev/kind-config.yaml
fi
kubectl config use-context "kind-$CLUSTER" >/dev/null

echo "Installing kube-prometheus-stack (first run takes a few minutes)..."
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts >/dev/null 2>&1 || true
helm repo update prometheus-community >/dev/null
helm upgrade --install monitoring prometheus-community/kube-prometheus-stack \
  --namespace monitoring --create-namespace \
  --values hack/dev/prometheus-values.yaml \
  --wait --timeout 10m
echo "Loading Grafana dashboards..."
kubectl -n monitoring create configmap "${NAME:?}-dashboards" --from-file=dashboards/ \
  --dry-run=client -o yaml | kubectl apply --server-side -f -
kubectl -n monitoring label configmap "${NAME}-dashboards" grafana_dashboard=1 --overwrite

echo "Deploying demo workloads..."
kubectl apply -f hack/dev/demo.yaml
kubectl -n demo rollout status deploy/web --timeout=5m
kubectl -n demo rollout status deploy/jvm-api --timeout=5m
kubectl -n demo rollout status deploy/loadgen --timeout=5m

echo
echo "Dev cluster '$CLUSTER' is ready. Next: make dev-run"
