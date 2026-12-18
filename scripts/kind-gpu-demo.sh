#!/usr/bin/env bash
#
# kind-gpu-demo.sh — zero-hardware GPU AI-SRE demo generator for KubeOsprey.
#
# Bootstraps a local `kind` cluster into a realistic-looking GPU fleet and
# injects the exact Kubernetes + Prometheus shapes that KubeOsprey's GPU
# insight pipeline keys off. No real GPU, driver or DCGM exporter is needed.
#
# Usage:
#   ./scripts/kind-gpu-demo.sh up       # create/reuse the cluster + inject (default)
#   ./scripts/kind-gpu-demo.sh down     # delete the demo cluster (or clean up only)
#   ./scripts/kind-gpu-demo.sh status    # show injected nodes/pods/events/prometheus
#
# Environment overrides:
#   DEMO_KIND_NAME      kind cluster name (default: kube-osprey-demo)
#   DEMO_KUBECONFIG     kubeconfig file used for the demo cluster
#                       (default: $TMPDIR/kube-osprey-gpu-demo.kubeconfig)
#   DEMO_KIND_WORKERS   worker nodes when creating a fresh cluster (default: 2;
#                       0 = single control-plane node, the script adapts)
#   DEMO_GPU_PER_NODE   injected nvidia.com/gpu per node (default: 8, min: 8;
#                       a single-GPU-node layout is auto-bumped to 16 so all
#                       demo pods still fit)
#   DEMO_PROM_NS        namespace for the mock Prometheus (default: monitoring)
#   DEMO_DELETE_CLUSTER `down` deletes the whole cluster unless set to false,
#                       in which case it removes only the injected objects
#   DEMO_GPU_PRODUCT    value of the nvidia.com/gpu.product node label
#   DEMO_VLLM_MODEL     served-model name used in vLLM labels/args
#
# Injected scenarios and the exact code paths they trigger:
#
#   1. Node status capacity/allocatable nvidia.com/gpu + nvidia.com/* labels
#        pkg/gpu/handler.go  nodeGPUResource/buildNodeGPU → GPU fleet node
#        cards, capacity/allocatable, model + driver columns.
#   2. nvidia.com/gpu limits on the demo pods
#        pkg/gpu/diagnosis.go filterGPUPods (acceleratorLimit) → the pods enter
#        the GPU diagnosis snapshot; pkg/gpu/finops.go namespace allocation.
#   3. Team labels kube-osprey.io/team / team
#        pkg/gpu/finops_cost.go teamOfPod (teamLabelPriority) → FinOps
#        TeamGPUAllocation cost split.
#   4. events.k8s.io/v1 Warning event carrying "NVRM: Xid 79 ..." on the GPU node
#        pkg/gpu/causal.go xidPattern/extractXids + xidFingerprints[79] →
#        xid_hardware_fault (critical) + cordonNodePlan (patch_resource Node
#        unschedulable); pkg/gpu/diagnosis.go addHardwareEvents → hardware_event.
#        NOTE: pkg/gpu/causal.go's regex is `(?i)\bXid\b[\s:]*\(?(\d+)\)?` — the
#        raw driver form "Xid (PCI:0000:18:00.0): 79" does NOT match it, so the
#        note embeds a "Xid 79 (PCI:...)" prefix line as well as the raw line.
#   5. vLLM pod shape (command text "vllm serve", VLLM_ env, --model args)
#        pkg/gpu/causal.go detectInferenceEngine inferenceEngineHints +
#        extractModelName → engine=vllm tagging on inference findings.
#   6. Service labeled app.kubernetes.io/name=prometheus, port 9090
#        pkg/cluster/discovery.go discoveryLabels → auto-discovered in-cluster
#        URL, reached from the host through the API-server service proxy
#        (pkg/cluster/cluster_manager.go k8sProxyTransport).
#   7. Mock /api/v1/query + /api/v1/query_range JSON (values as JSON strings,
#      timestamps as JSON numbers) → pkg/prometheus/client.go (client_golang).
#   8. DCGM series labels Hostname/gpu/UUID/modelName/pod/namespace
#        pkg/prometheus/gpu_metrics.go gpuCardKey/firstLabel → per-card merge
#        and pod attribution.
#   9. Zombie cards (avg util 0.9%, 40960 MiB framebuffer)
#        gpu_metrics.go GetIdleGPUCandidates → zombie_alloc waste; idle cards →
#        fully_idle waste; both feed FinOps waste + wasteReleasePlan.
#  10. Skew cards (avg util 82% and 3% under one pod)
#        pkg/gpu/finops.go mergeSkew (skewBusyUtilPct=50, skewIdleUtilPct=10)
#        → GPUSkewPod multi-card skew entry.
#  11. vLLM series (kv cache 96%, waiting 12, TTFT 3.4s, TPOT 0.42s)
#        pkg/gpu/causal.go inferenceMetricFindings →
#        inference_kv_cache_saturated (critical), inference_ttft_degraded,
#        inference_tpot_degraded.
#  12. DCGM_FI_DEV_XID_ERRORS=79 on the fallen-off-bus card
#        causal.go mergeDiagnosisEnrichment DCGM XID evidence, merged into the
#        same xid_hardware_fault finding as the K8s event.

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

DEMO_KIND_NAME="${DEMO_KIND_NAME:-kube-osprey-demo}"
DEMO_KUBECONFIG="${DEMO_KUBECONFIG:-${TMPDIR:-/tmp}/kube-osprey-gpu-demo.kubeconfig}"
DEMO_KIND_WORKERS="${DEMO_KIND_WORKERS:-2}"
DEMO_GPU_PER_NODE="${DEMO_GPU_PER_NODE:-8}"
DEMO_PROM_NS="${DEMO_PROM_NS:-monitoring}"
DEMO_DELETE_CLUSTER="${DEMO_DELETE_CLUSTER:-true}"
DEMO_GPU_PRODUCT="${DEMO_GPU_PRODUCT:-NVIDIA-A100-SXM4-80GB}"
DEMO_GPU_MODEL_NAME="${DEMO_GPU_MODEL_NAME:-NVIDIA A100-SXM4-80GB}"
DEMO_VLLM_MODEL="${DEMO_VLLM_MODEL:-Qwen/Qwen2.5-72B-Instruct}"

# Fixed demo workload inventory (mirrored by the mock Prometheus defaults).
TRAIN_NS="ai-training"
TRAIN_POD="llm-pretrain-worker-0"
ZOMBIE_NS="research-dev"
ZOMBIE_POD="jupyter-alice-debug"
SKEW_NS="research-dev"
SKEW_POD="rank-skew-eval"
VLLM_NS="ai-inference"
VLLM_POD="vllm-qwen-72b-0"

info() { printf '==> %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

usage() {
  sed -n '2,71p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

K() { kubectl --kubeconfig "$DEMO_KUBECONFIG" "$@"; }

require_env_var() {
  local tool="$1"
  command -v "$tool" >/dev/null 2>&1 || die "required tool '$tool' not found in PATH"
}

is_true() {
  case "$1" in
    1|t|T|true|TRUE|True|yes|YES|Yes) return 0 ;;
  esac
  return 1
}

# Numeric helpers that stay sane under `set -e`.
count_lines() { # count non-empty lines of stdin
  grep -c . || true
}

first_line() { sed -n '1p'; }
second_line() { sed -n '2p'; }

# ---------------------------------------------------------------------------
# kind cluster lifecycle
# ---------------------------------------------------------------------------

kind_cluster_exists() {
  kind get clusters 2>/dev/null | grep -Fxq "$DEMO_KIND_NAME"
}

# Returns "true" when the object exists, is labeled as part of this demo and is
# therefore safe for `down` to delete; empty when absent or not ours.
demo_owned() { # $1: namespace, $2: kind, $3: name
  K -n "$1" get "$2" "$3" -o jsonpath='{.metadata.labels.kube-osprey\.io/demo}' \
    2>/dev/null || true
}

write_kind_config() { # $1: destination file
  local config="$1"
  local i=0
  {
    printf 'kind: Cluster\n'
    printf 'apiVersion: kind.x-k8s.io/v1alpha4\n'
    printf 'nodes:\n'
    printf -- '- role: control-plane\n'
    while [ "$i" -lt "$DEMO_KIND_WORKERS" ]; do
      printf -- '- role: worker\n'
      i=$((i + 1))
    done
  } > "$config"
}

ensure_cluster() {
  if kind_cluster_exists; then
    info "reusing kind cluster '$DEMO_KIND_NAME'"
  else
    require_env_var docker
    docker info >/dev/null 2>&1 || die "docker daemon not reachable; start Docker first"
    case "$DEMO_KIND_WORKERS" in
      ''|*[!0-9]*) die "DEMO_KIND_WORKERS must be a non-negative integer" ;;
    esac
    local config
    config="$(mktemp "${TMPDIR:-/tmp}/kube-osprey-gpu-demo-kindcfg.XXXXXX")"
    write_kind_config "$config"
    info "creating kind cluster '$DEMO_KIND_NAME' ($DEMO_KIND_WORKERS worker node(s))"
    if ! kind create cluster --name "$DEMO_KIND_NAME" --kubeconfig "$DEMO_KUBECONFIG" \
        --wait 2m --config "$config"; then
      rm -f "$config"
      die "kind create cluster failed"
    fi
    rm -f "$config"
  fi
  kind export kubeconfig --name "$DEMO_KIND_NAME" --kubeconfig "$DEMO_KUBECONFIG"
}

# ---------------------------------------------------------------------------
# Node GPU injection
# ---------------------------------------------------------------------------

# GPU nodes are worker nodes when the cluster has any; otherwise every node
# (single-node kind clusters only have the control plane). The first two GPU
# nodes carry the workload scenarios; extras report idle cards.
pick_gpu_nodes() {
  local all_nodes cp_nodes workers n
  all_nodes="$(K get nodes -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}')"
  [ -n "$all_nodes" ] || die "no nodes found in the cluster"
  cp_nodes="$(K get nodes -l 'node-role.kubernetes.io/control-plane' \
    -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}' || true)"
  workers=""
  while IFS= read -r n; do
    [ -n "$n" ] || continue
    if printf '%s\n' "$cp_nodes" | grep -Fxq "$n"; then
      continue
    fi
    workers="${workers}${n}
"
  done <<EOF
$all_nodes
EOF
  GPU_NODES="${workers:-$all_nodes}"
  GPU_COUNT="$(printf '%s' "$GPU_NODES" | count_lines)"
  [ "${GPU_COUNT:-0}" -ge 1 ] || die "no usable GPU nodes"

  NODE_TRAIN="$(printf '%s\n' "$GPU_NODES" | first_line)"
  if [ "$GPU_COUNT" -ge 2 ]; then
    NODE_INFER="$(printf '%s\n' "$GPU_NODES" | second_line)"
    PER_NODE="$DEMO_GPU_PER_NODE"
  else
    # Single GPU node: 4+2+2+2 GPU requests (10) cannot fit 8 cards, and the
    # vLLM/Xid cards need their own indexes, so advertise 16 on this node.
    NODE_INFER="$NODE_TRAIN"
    PER_NODE=16
    if [ "$DEMO_GPU_PER_NODE" -ge 16 ]; then
      PER_NODE="$DEMO_GPU_PER_NODE"
    fi
  fi
}

gpu_nodes_json() { # newline list -> compact JSON array
  local json n
  json=""
  while IFS= read -r n; do
    [ -n "$n" ] || continue
    json="${json}\"$n\","
  done <<EOF
$GPU_NODES
EOF
  printf '[%s]' "${json%,}"
}

inject_node_gpus() {
  local node patch
  while IFS= read -r node; do
    [ -n "$node" ] || continue
    info "injecting 8x $DEMO_GPU_PRODUCT into node $node (status capacity/allocatable)"
    patch="$(printf \
      '[{"op":"add","path":"/status/capacity/nvidia.com~1gpu","value":"%s"},{"op":"add","path":"/status/allocatable/nvidia.com~1gpu","value":"%s"}]' \
      "$PER_NODE" "$PER_NODE")"
    K patch node "$node" --subresource=status --type=json -p "$patch" >/dev/null
    K label node "$node" --overwrite \
      "nvidia.com/gpu.product=$DEMO_GPU_PRODUCT" \
      nvidia.com/gpu.present=true \
      nvidia.com/cuda.driver.major=550 \
      nvidia.com/cuda.driver.minor=54 \
      nvidia.com/cuda.driver.rev=15 \
      nvidia.com/gpu.driver-version=550.54.15 \
      nvidia.com/cuda.runtime.version=12.4.1 >/dev/null
  done <<EOF
$GPU_NODES
EOF
}

strip_node_gpus() {
  local node names
  names="$(K get nodes -l 'nvidia.com/gpu.present=true' -o name 2>/dev/null || true)"
  while IFS= read -r node; do
    case "$node" in
      node/*) node="${node#node/}" ;;
      *) continue ;;
    esac
    K label node "$node" \
      nvidia.com/gpu.product- nvidia.com/gpu.present- \
      nvidia.com/cuda.driver.major- nvidia.com/cuda.driver.minor- \
      nvidia.com/cuda.driver.rev- nvidia.com/gpu.driver-version- \
      nvidia.com/cuda.runtime.version- >/dev/null 2>&1 || true
    K patch node "$node" --subresource=status --type=json \
      -p '[{"op":"remove","path":"/status/capacity/nvidia.com~1gpu"},{"op":"remove","path":"/status/allocatable/nvidia.com~1gpu"}]' \
      >/dev/null 2>&1 || true
    info "cleaned GPU capacity on node $node"
  done <<EOF
$names
EOF
}

# ---------------------------------------------------------------------------
# Demo workload manifests
# ---------------------------------------------------------------------------

apply_namespaces() {
  K apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Namespace
metadata:
  name: $TRAIN_NS
  labels:
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: llm-core
---
apiVersion: v1
kind: Namespace
metadata:
  name: $VLLM_NS
  labels:
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: search-rank
---
apiVersion: v1
kind: Namespace
metadata:
  name: $SKEW_NS
  labels:
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: research
---
apiVersion: v1
kind: Namespace
metadata:
  name: $DEMO_PROM_NS
  labels:
    kube-osprey.io/demo: "true"
EOF
}

apply_pods() {
  K apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: $TRAIN_POD
  namespace: $TRAIN_NS
  labels:
    app: llm-pretrain
    component: worker
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: llm-core
spec:
  restartPolicy: Never
  nodeSelector:
    kubernetes.io/hostname: $NODE_TRAIN
  tolerations:
  - key: node-role.kubernetes.io/control-plane
    operator: Exists
    effect: NoSchedule
  - key: node-role.kubernetes.io/master
    operator: Exists
    effect: NoSchedule
  containers:
  - name: trainer
    image: busybox:1.36
    command: ["sh", "-c", "echo 'mock trainer: 70B parameters, 8 GPUs busy'; while true; do sleep 3600; done"]
    resources:
      requests:
        cpu: 100m
        memory: 64Mi
      limits:
        cpu: 500m
        memory: 256Mi
        nvidia.com/gpu: "4"
---
apiVersion: v1
kind: Pod
metadata:
  name: $ZOMBIE_POD
  namespace: $ZOMBIE_NS
  labels:
    app: jupyter
    user: alice
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: research
spec:
  restartPolicy: Never
  nodeSelector:
    kubernetes.io/hostname: $NODE_TRAIN
  tolerations:
  - key: node-role.kubernetes.io/control-plane
    operator: Exists
    effect: NoSchedule
  - key: node-role.kubernetes.io/master
    operator: Exists
    effect: NoSchedule
  containers:
  - name: jupyter
    image: busybox:1.36
    command: ["sh", "-c", "echo 'mock zombie jupyter: holds 2 GPUs, never computes'; while true; do sleep 3600; done"]
    resources:
      requests:
        cpu: 50m
        memory: 32Mi
      limits:
        cpu: 250m
        memory: 128Mi
        nvidia.com/gpu: "2"
---
apiVersion: v1
kind: Pod
metadata:
  name: $SKEW_POD
  namespace: $SKEW_NS
  labels:
    app: eval
    component: rank-eval
    kube-osprey.io/demo: "true"
    kube-osprey.io/team: research
spec:
  restartPolicy: Never
  nodeSelector:
    kubernetes.io/hostname: $NODE_TRAIN
  tolerations:
  - key: node-role.kubernetes.io/control-plane
    operator: Exists
    effect: NoSchedule
  - key: node-role.kubernetes.io/master
    operator: Exists
    effect: NoSchedule
  containers:
  - name: evaluator
    image: busybox:1.36
    command: ["sh", "-c", "echo 'mock skewed eval: one busy card, one idle card'; while true; do sleep 3600; done"]
    resources:
      requests:
        cpu: 100m
        memory: 64Mi
      limits:
        cpu: 500m
        memory: 256Mi
        nvidia.com/gpu: "2"
---
apiVersion: v1
kind: Pod
metadata:
  name: $VLLM_POD
  namespace: $VLLM_NS
  labels:
    app: vllm
    app.kubernetes.io/name: vllm-qwen-72b
    app.kubernetes.io/component: server
    kube-osprey.io/demo: "true"
    team: search-rank
spec:
  restartPolicy: Never
  nodeSelector:
    kubernetes.io/hostname: $NODE_INFER
  tolerations:
  - key: node-role.kubernetes.io/control-plane
    operator: Exists
    effect: NoSchedule
  - key: node-role.kubernetes.io/master
    operator: Exists
    effect: NoSchedule
  containers:
  - name: vllm-openai
    image: busybox:1.36
    command: ["sh", "-c", "echo 'vllm serve --model $DEMO_VLLM_MODEL --gpu-memory-utilization 0.92' >/dev/null; while true; do sleep 3600; done"]
    args:
    - --model
    - $DEMO_VLLM_MODEL
    - --gpu-memory-utilization
    - "0.92"
    - --max-model-len
    - "65536"
    env:
    - name: VLLM_PORT
      value: "8000"
    - name: MODEL_NAME
      value: $DEMO_VLLM_MODEL
    resources:
      requests:
        cpu: 100m
        memory: 64Mi
      limits:
        cpu: 500m
        memory: 256Mi
        nvidia.com/gpu: "2"
EOF
}

wait_demo_pods() {
  local ns pods pod
  pods="$TRAIN_NS/$TRAIN_POD
$ZOMBIE_NS/$ZOMBIE_POD
$SKEW_NS/$SKEW_POD
$VLLM_NS/$VLLM_POD"
  while IFS=/ read -r ns pod; do
    [ -n "$ns" ] || continue
    info "waiting for pod $ns/$pod to become Ready"
    K -n "$ns" wait "pod/$pod" --for=condition=Ready --timeout=300s >/dev/null
  done <<EOF
$pods
EOF
}

# The Xid note deliberately carries two spellings: the raw NVIDIA driver line
# required verbatim by the demo spec ("Xid (PCI:...): 79" — which pkg/gpu/
# causal.go's `(?i)\bXid\b[\s:]*\(?(\d+)\)?` does NOT match) and a prefix line
# in "Xid 79 (PCI:...)" form that the regex does extract, so the event
# reliably classifies as xid_hardware_fault with a cordon-node plan.
apply_xid_event() {
  local event_name event_time
  event_name="gpu-xid-79-$(printf '%s' "$NODE_INFER" | tr . -)"
  event_time="$(date -u '+%Y-%m-%dT%H:%M:%S').000000Z"
  XID_EVENT_NAME="$event_name"
  # events.k8s.io/v1 eventTime is immutable, so recreate the event on re-runs.
  K -n default delete event "$event_name" --ignore-not-found >/dev/null 2>&1 || true
  K apply -f - >/dev/null <<EOF
apiVersion: events.k8s.io/v1
kind: Event
metadata:
  name: $event_name
  namespace: default
  labels:
    kube-osprey.io/demo: "true"
regarding:
  apiVersion: v1
  kind: Node
  name: $NODE_INFER
note: 'NVRM: Xid 79 (PCI:0000:18:00.0): GPU 7 has fallen off the bus. pid=12345. Raw driver line: NVRM: Xid (PCI:0000:18:00.0): 79, pid=12345, GPU has fallen off the bus.'
reason: XidErrorDetected
type: Warning
eventTime: "$event_time"
reportingController: nvidia-device-plugin
reportingInstance: nvidia-device-plugin-$NODE_INFER
action: MonitorGPU
EOF
}

# ---------------------------------------------------------------------------
# Mock Prometheus (DCGM + vLLM series) behind /api/v1/query[?_range]
# ---------------------------------------------------------------------------

# The mock Python file is generated verbatim (quoted heredoc, no bash
# expansion). All dynamic values arrive as container env vars below.
write_mock_python() { # $1: destination file
  cat > "$1" <<'PYEOF'
#!/usr/bin/env python3
"""Deterministic Prometheus HTTP API mock for the KubeOsprey GPU demo.

Serves /api/v1/query and /api/v1/query_range with canned DCGM exporter and
vLLM serving series. The JSON envelope matches what prometheus/client_golang
decodes: sample values are JSON strings and timestamps are JSON numbers.

Card roles (attribution via the DCGM pod/namespace labels):
  train      4 cards busy at ~88% avg SM util (healthy pretraining)
  zombie     2 cards with allocated framebuffer at ~1% util (zombie_alloc)
  skew_busy  1 card at ~82% avg util + skew_idle 1 card at ~3% (skew waste)
  vllm       2 serving cards; the vLLM series report a 96% KV cache, 12
             queued requests, 3.4s TTFT and 0.42s TPOT (saturated service)
  idle       unallocated cards (fully_idle waste)
  xid        the fallen-off-the-bus card reporting DCGM XID 79
"""
import hashlib
import json
import math
import os
import re
import time
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

PORT = int(os.environ.get("DEMO_PORT", "9090"))
TRAIN_NODE = os.environ.get("DEMO_NODE_TRAIN", "gpu-train")
INFER_NODE = os.environ.get("DEMO_NODE_INFER", TRAIN_NODE)
PER_NODE = int(os.environ.get("DEMO_GPU_PER_NODE", "8"))
GPU_MODEL = os.environ.get("DEMO_GPU_MODEL_NAME", "NVIDIA A100-SXM4-80GB")
FB_TOTAL_MIB = 81920.0

TRAIN_NS = os.environ.get("DEMO_TRAIN_NS", "ai-training")
TRAIN_POD = os.environ.get("DEMO_TRAIN_POD", "llm-pretrain-worker-0")
ZOMBIE_NS = os.environ.get("DEMO_ZOMBIE_NS", "research-dev")
ZOMBIE_POD = os.environ.get("DEMO_ZOMBIE_POD", "jupyter-alice-debug")
SKEW_NS = os.environ.get("DEMO_SKEW_NS", "research-dev")
SKEW_POD = os.environ.get("DEMO_SKEW_POD", "rank-skew-eval")
VLLM_NS = os.environ.get("DEMO_VLLM_NS", "ai-inference")
VLLM_POD = os.environ.get("DEMO_VLLM_POD", "vllm-qwen-72b-0")
VLLM_MODEL = os.environ.get("DEMO_VLLM_MODEL", "Qwen/Qwen2.5-72B-Instruct")
try:
    EXTRA_NODES = [n for n in json.loads(os.environ.get("DEMO_GPU_NODES_JSON", "[]")) if n]
except ValueError:
    EXTRA_NODES = []

ROLE_VALS = {
    "train": {"util": 92.0, "util_avg": 88.5, "fb_used": 68400.0, "temp": 72.0, "power": 310.0},
    "zombie": {"util": 0.8, "util_avg": 0.9, "fb_used": 40960.0, "temp": 41.0, "power": 72.0},
    "skew_busy": {"util": 87.0, "util_avg": 82.0, "fb_used": 71000.0, "temp": 68.0, "power": 290.0},
    "skew_idle": {"util": 2.4, "util_avg": 3.0, "fb_used": 30720.0, "temp": 45.0, "power": 95.0},
    "vllm": {"util": 65.0, "util_avg": 62.0, "fb_used": 76290.0, "temp": 70.0, "power": 300.0},
    "idle": {"util": 0.0, "util_avg": 0.0, "fb_used": 60.0, "temp": 36.0, "power": 45.0},
    "xid": {"util": 0.0, "util_avg": 0.0, "fb_used": 0.0, "temp": 0.0, "power": 0.0},
}
# Deliberately no jitter on util_avg: the waste (<= 15%) and skew
# (busy > 50% / idle <= 10%) thresholds must hold on every reply.
JITTER = {"util": 2.5, "fb_used": 240.0, "temp": 1.5, "power": 8.0}

VLLM_VALS = {
    "running": 32.0,
    "waiting": 12.0,
    "cache": 0.96,
    "ttft": 3.4,
    "tpot": 0.42,
    "prompt_tps": 1250.0,
    "gen_tps": 820.0,
}

DURATION = re.compile(r"(\d+)(ms|s|m|h|d)")


def _uuid(node, idx):
    digest = hashlib.sha256(("%s/%d" % (node, idx)).encode("utf-8")).hexdigest()[:24]
    return "GPU-" + digest


def build_cards():
    cards = []

    def add(node, idx, pod, ns, role):
        cards.append(
            {"node": node, "gpu": str(idx), "uuid": _uuid(node, idx), "pod": pod, "ns": ns, "role": role}
        )

    for k in range(4):
        add(TRAIN_NODE, k, TRAIN_POD, TRAIN_NS, "train")
    add(TRAIN_NODE, 4, ZOMBIE_POD, ZOMBIE_NS, "zombie")
    add(TRAIN_NODE, 5, ZOMBIE_POD, ZOMBIE_NS, "zombie")
    add(TRAIN_NODE, 6, SKEW_POD, SKEW_NS, "skew_busy")
    add(TRAIN_NODE, 7, SKEW_POD, SKEW_NS, "skew_idle")
    if INFER_NODE == TRAIN_NODE:
        # Single GPU node: the vLLM cards follow the skew cards, then idle
        # cards, and the last card is the fallen-off-the-bus Xid 79 card.
        add(TRAIN_NODE, 8, VLLM_POD, VLLM_NS, "vllm")
        add(TRAIN_NODE, 9, VLLM_POD, VLLM_NS, "vllm")
        for k in range(10, PER_NODE - 1):
            add(TRAIN_NODE, k, "", "", "idle")
        add(TRAIN_NODE, max(PER_NODE - 1, 10), "", "", "xid")
    else:
        add(INFER_NODE, 0, VLLM_POD, VLLM_NS, "vllm")
        add(INFER_NODE, 1, VLLM_POD, VLLM_NS, "vllm")
        for k in range(2, PER_NODE - 1):
            add(INFER_NODE, k, "", "", "idle")
        add(INFER_NODE, PER_NODE - 1, "", "", "xid")
    for node in EXTRA_NODES:
        if node == TRAIN_NODE or node == INFER_NODE:
            continue
        for k in range(PER_NODE):
            add(node, k, "", "", "idle")
    return cards


CARDS = build_cards()


def num(value):
    return "%.4f" % value


def card_value(card, key, ts):
    role = card["role"]
    if key == "xid":
        return 79.0 if role == "xid" else 0.0
    base = ROLE_VALS.get(role, {}).get(key, 0.0)
    if key == "util_avg":
        return base
    if key == "fb_used" and role == "idle":
        # Deterministic and below the 256 MiB fully-idle watermark; jitter
        # would occasionally drift an idle card into zombie_alloc.
        return base + (int(card["gpu"]) % 3) * 40.0
    amp = JITTER.get(key, 0.0)
    if amp == 0.0:
        return base
    idx = int(card["gpu"])
    phase = 2.0 * math.pi * (ts / 900.0 + idx * 0.37)
    value = base + amp * math.sin(phase)
    return value if value > 0.0 else 0.0


def card_labels(card):
    labels = {
        "Hostname": card["node"],
        "gpu": card["gpu"],
        "UUID": card["uuid"],
        "device": "nvidia" + card["gpu"],
        "modelName": GPU_MODEL,
    }
    if card["pod"]:
        labels["pod"] = card["pod"]
        labels["namespace"] = card["ns"]
    return labels


def detect(query):
    # Match by the stable metric-name fragments the KubeOsprey queries use;
    # histogram-mean queries ("rate(x_sum[1h]) / rate(x_count[1h])") hit the
    # same fragments as the plain metric names. This mock exposes no SGLang
    # series, and the SGLang queries reuse fragments like time_to_first_token,
    # so filter them out or the merged engine would read "mixed".
    if "sglang" in query:
        return None
    for needle, key in [
        ("num_requests_running", "running"),
        ("num_requests_waiting", "waiting"),
        ("gpu_cache_usage_perc", "cache"),
        ("kv_cache_usage_perc", "cache"),
        ("time_to_first_token", "ttft"),
        ("time_per_output_token", "tpot"),
        ("avg_prompt_throughput", "prompt_tps"),
        ("avg_generation_throughput", "gen_tps"),
        ("DCGM_FI_DEV_GPU_UTIL", "util"),
        ("DCGM_FI_DEV_FB_USED", "fb_used"),
        ("DCGM_FI_DEV_FB_FREE", "fb_free"),
        ("DCGM_FI_DEV_GPU_TEMP", "temp"),
        ("DCGM_FI_DEV_POWER_USAGE", "power"),
        ("DCGM_FI_DEV_XID_ERRORS", "xid"),
    ]:
        if needle in query:
            return key
    return None


def node_filter_matches(card, query):
    # The history queries try {Hostname="x"}, {node="x"} or {instance="x"}.
    for label in ("Hostname", "node", "instance"):
        needle = label + '="'
        pos = query.find(needle)
        if pos < 0:
            continue
        start = pos + len(needle)
        end = query.find('"', start)
        if end < 0:
            continue
        if card["node"] != query[start:end]:
            return False
    return True


def instant(query):
    key = detect(query)
    if key is None:
        return []
    now = time.time()
    if key in VLLM_VALS:
        labels = {"namespace": VLLM_NS, "pod": VLLM_POD, "model_name": VLLM_MODEL}
        return [{"metric": labels, "value": [now, num(VLLM_VALS[key])]}]
    if key == "util" and "avg_over_time" in query:
        data = [(c, card_value(c, "util_avg", now)) for c in CARDS]
    elif key == "fb_free":
        data = [(c, FB_TOTAL_MIB - card_value(c, "fb_used", now)) for c in CARDS]
    else:
        data = [(c, card_value(c, key, now)) for c in CARDS]
    return [
        {"metric": card_labels(c), "value": [now, num(v)]}
        for c, v in data
        if node_filter_matches(c, query)
    ]


def parse_ts(raw):
    if not raw:
        return None
    text = raw[:-1] + "+00:00" if raw.endswith("Z") else raw
    try:
        parsed = datetime.fromisoformat(text)
    except ValueError:
        try:
            return float(raw)
        except ValueError:
            return None
    if parsed.tzinfo is None:
        parsed = parsed.replace(tzinfo=timezone.utc)
    return parsed.timestamp()


def parse_step(raw):
    # client_golang sends the step as plain seconds ("120", "2"); Prometheus
    # itself accepts duration strings ("10m"), so support both spellings.
    try:
        return float(raw or "60")
    except ValueError:
        pass
    total = 0.0
    for count, unit in DURATION.findall(raw or "60s"):
        value = float(count)
        if unit == "ms":
            total += value / 1000.0
        elif unit == "s":
            total += value
        elif unit == "m":
            total += value * 60.0
        elif unit == "h":
            total += value * 3600.0
        else:
            total += value * 86400.0
    return total


def matrix(query, start, end, step):
    key = detect(query)
    if key is None or key in VLLM_VALS:
        return []
    op = "sum" if "sum(" in query else "avg"
    selected = [c for c in CARDS if node_filter_matches(c, query)]
    points = []
    t = start
    while t <= end and len(points) < 6000:
        if key == "fb_free":
            values = [FB_TOTAL_MIB - card_value(c, "fb_used", t) for c in selected]
        else:
            values = [card_value(c, key, t) for c in selected]
        if not values:
            return []
        value = sum(values) if op == "sum" else sum(values) / len(values)
        points.append([round(t, 3), num(value)])
        t += step
    if not points:
        return []
    return [{"metric": {}, "values": points}]


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        pass

    def do_GET(self):
        self.serve()

    def do_POST(self):
        self.serve()

    def serve(self):
        parsed = urlparse(self.path)
        path = parsed.path
        if path in ("/", "/-", "/-/healthy", "/-/ready", "/healthz"):
            self.plain(200, b"Healthy\n")
            return
        params = parse_qs(parsed.query)
        if self.command == "POST":
            length = int(self.headers.get("Content-Length") or 0)
            if length:
                body = self.rfile.read(length).decode("utf-8", "replace")
                params.update(parse_qs(body))
        if path == "/api/v1/query":
            query = (params.get("query") or [""])[0]
            self.payload({"status": "success", "data": {"resultType": "vector", "result": instant(query)}})
            return
        if path == "/api/v1/query_range":
            query = (params.get("query") or [""])[0]
            start = parse_ts((params.get("start") or [""])[0])
            end = parse_ts((params.get("end") or [""])[0])
            step = parse_step((params.get("step") or [""])[0])
            if start is None or end is None or step <= 0:
                self.payload(
                    {"status": "error", "errorType": "bad_data", "error": "invalid range arguments"},
                    status=400,
                )
                return
            self.payload(
                {
                    "status": "success",
                    "data": {"resultType": "matrix", "result": matrix(query, start, end, step)},
                }
            )
            return
        self.payload(
            {"status": "error", "errorType": "bad_request", "error": "unknown endpoint: " + path},
            status=404,
        )

    def payload(self, obj, status=200):
        body = json.dumps(obj).encode("utf-8")
        self.plain(status, body, ctype="application/json")

    def plain(self, status, body, ctype="text/plain"):
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


if __name__ == "__main__":
    ThreadingHTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
PYEOF
}

apply_mock_prometheus() {
  local existing_label
  if K -n "$DEMO_PROM_NS" get svc prometheus -o name >/dev/null 2>&1; then
    existing_label="$(K -n "$DEMO_PROM_NS" get svc prometheus \
      -o jsonpath='{.metadata.labels.kube-osprey\.io/demo}' 2>/dev/null || true)"
    [ "$existing_label" = "true" ] ||
      die "service $DEMO_PROM_NS/prometheus already exists and is not part of this demo;
use DEMO_PROM_NS to pick another namespace"
  fi

  local mock_py
  mock_py="$(mktemp "${TMPDIR:-/tmp}/kube-osprey-gpu-demo-mockpy.XXXXXX")"
  write_mock_python "$mock_py"

  K -n "$DEMO_PROM_NS" create configmap gpu-demo-prometheus \
    --from-file="mock_prom.py=$mock_py" --dry-run=client -o yaml | K apply -f - >/dev/null
  rm -f "$mock_py"

  K apply -f - >/dev/null <<EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: gpu-demo-prometheus
  namespace: $DEMO_PROM_NS
  labels:
    app.kubernetes.io/name: prometheus
    kube-osprey.io/demo: "true"
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: prometheus
      kube-osprey.io/demo: "true"
  template:
    metadata:
      labels:
        app.kubernetes.io/name: prometheus
        kube-osprey.io/demo: "true"
    spec:
      containers:
      - name: prometheus
        image: python:3.12-alpine
        command: ["python3", "/srv/mock_prom.py"]
        env:
        - name: DEMO_PORT
          value: "9090"
        - name: DEMO_NODE_TRAIN
          value: $NODE_TRAIN
        - name: DEMO_NODE_INFER
          value: $NODE_INFER
        - name: DEMO_GPU_PER_NODE
          value: "$PER_NODE"
        - name: DEMO_GPU_MODEL_NAME
          value: "$DEMO_GPU_MODEL_NAME"
        - name: DEMO_GPU_NODES_JSON
          value: '$(gpu_nodes_json)'
        - name: DEMO_TRAIN_NS
          value: $TRAIN_NS
        - name: DEMO_TRAIN_POD
          value: $TRAIN_POD
        - name: DEMO_ZOMBIE_NS
          value: $ZOMBIE_NS
        - name: DEMO_ZOMBIE_POD
          value: $ZOMBIE_POD
        - name: DEMO_SKEW_NS
          value: $SKEW_NS
        - name: DEMO_SKEW_POD
          value: $SKEW_POD
        - name: DEMO_VLLM_NS
          value: $VLLM_NS
        - name: DEMO_VLLM_POD
          value: $VLLM_POD
        - name: DEMO_VLLM_MODEL
          value: $DEMO_VLLM_MODEL
        ports:
        - containerPort: 9090
        readinessProbe:
          httpGet:
            path: /-/ready
            port: 9090
        resources:
          requests:
            cpu: 10m
            memory: 32Mi
          limits:
            cpu: 500m
            memory: 192Mi
        volumeMounts:
        - name: mock
          mountPath: /srv
      volumes:
      - name: mock
        configMap:
          name: gpu-demo-prometheus
---
apiVersion: v1
kind: Service
metadata:
  name: prometheus
  namespace: $DEMO_PROM_NS
  labels:
    app.kubernetes.io/name: prometheus
    kube-osprey.io/demo: "true"
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: prometheus
    kube-osprey.io/demo: "true"
  ports:
  - name: http
    port: 9090
    targetPort: 9090
EOF

  info "waiting for the mock Prometheus deployment"
  K -n "$DEMO_PROM_NS" wait deployment/gpu-demo-prometheus \
    --for=condition=Available --timeout=300s >/dev/null

  # End-to-end check through the exact path the KubeOsprey backend uses
  # (API-server service proxy on the discovered in-cluster URL).
  local proxy raw
  proxy="/api/v1/namespaces/$DEMO_PROM_NS/services/http:prometheus:9090/proxy/api/v1"
  raw="$(K get --raw "$proxy/query?query=DCGM_FI_DEV_GPU_TEMP")"
  printf '%s' "$raw" | grep -Eq '"status": ?"success"' ||
    die "mock Prometheus sanity query failed: $raw"
  info "DCGM query through the API-server proxy returned $(printf '%s' "$raw" | grep -o '"UUID"' | wc -l | tr -d ' ') card samples"
  raw="$(K get --raw "$proxy/query?query=vllm:num_requests_waiting")"
  printf '%s' "$raw" | grep -Eq '"status": ?"success"' ||
    die "mock vLLM query failed: $raw"
  info "vLLM query through the API-server proxy: $raw"
}

# ---------------------------------------------------------------------------
# Commands
# ---------------------------------------------------------------------------

cmd_up() {
  require_env_var kind
  require_env_var kubectl
  case "$DEMO_GPU_PER_NODE" in
    ''|*[!0-9]*|0*) die "DEMO_GPU_PER_NODE must be a positive integer" ;;
  esac
  [ "$DEMO_GPU_PER_NODE" -ge 8 ] ||
    die "DEMO_GPU_PER_NODE must be >= 8 (the train-node card layout needs indexes 0-7)"

  mkdir -p "$(dirname "$DEMO_KUBECONFIG")"
  ensure_cluster
  K wait --for=condition=Ready node --all --timeout=300s >/dev/null
  info "all nodes Ready"

  pick_gpu_nodes
  info "GPU nodes selected: train=$NODE_TRAIN inference=$NODE_INFER (total $(printf '%s' "$GPU_NODES" | count_lines) node(s), $PER_NODE cards each)"
  inject_node_gpus

  apply_namespaces
  info "demo namespaces ready: $TRAIN_NS $VLLM_NS $SKEW_NS $DEMO_PROM_NS"
  apply_pods
  info "demo pods applied"
  wait_demo_pods

  apply_xid_event
  info "Xid 79 hardware-fault event applied on node $NODE_INFER"

  apply_mock_prometheus
  info "mock Prometheus ready at http://prometheus.$DEMO_PROM_NS.svc.cluster.local:9090"

  printf '\n'
  printf 'Demo cluster ready.\n'
  printf '  Cluster    : kind %s\n' "$DEMO_KIND_NAME"
  printf '  Kubeconfig : %s\n' "$DEMO_KUBECONFIG"
  printf '  GPU nodes  : %s\n' "$(printf '%s\n' "$GPU_NODES" | tr '\n' ' ')"
  printf '  Cards/node : %sx %s (driver 550.54.15, CUDA 12.4.1)\n' "$PER_NODE" "$DEMO_GPU_PRODUCT"
  printf '  Workloads  : %s/%s (4 GPU, busy pretrain), %s/%s (2 GPU, zombie),\n' "$TRAIN_NS" "$TRAIN_POD" "$ZOMBIE_NS" "$ZOMBIE_POD"
  printf '               %s/%s (2 GPU, skewed), %s/%s (2 GPU, vLLM %s)\n' "$SKEW_NS" "$SKEW_POD" "$VLLM_NS" "$VLLM_POD" "$DEMO_VLLM_MODEL"
  printf '  Xid event  : %s (default ns, regarding node %s)\n' "${XID_EVENT_NAME:-gpu-xid-79-...}" "$NODE_INFER"
  printf '  Prometheus : http://prometheus.%s.svc.cluster.local:9090 (auto-discovered)\n' "$DEMO_PROM_NS"
  printf '  Port fwd   : kubectl --kubeconfig %s -n %s port-forward svc/prometheus 9090:9090\n' "$DEMO_KUBECONFIG" "$DEMO_PROM_NS"
  printf '\n'
  printf 'Next steps:\n'
  printf '  1) Build and start KubeOsprey with the demo kubeconfig:\n'
  printf '       cd %s && make build\n' "$ROOT_DIR"
  printf '       KUBECONFIG=%s ./kube-osprey\n' "$DEMO_KUBECONFIG"
  printf '     (internal/load.go auto-imports the KUBECONFIG env var; alternatively start ./kube-osprey\n'
  printf '      without KUBECONFIG and import the kubeconfig file in the setup wizard.)\n'
  printf '  2) The backend discovers the mock Prometheus service by its\n'
  printf '     app.kubernetes.io/name=prometheus label + port 9090 and proxies it via the\n'
  printf '     API server, so GPU fleet / diagnosis / FinOps / inference metrics all light up.\n'
  printf '  3) Expected findings: xid_hardware_fault (critical, cordon-node plan) on %s,\n' "$NODE_INFER"
  printf '     inference_kv_cache_saturated (critical) + ttft/tpot degraded on %s/%s,\n' "$VLLM_NS" "$VLLM_POD"
  printf '     FinOps: zombie_alloc (%s) + fully_idle cards + skew pod %s.\n' "$ZOMBIE_POD" "$SKEW_POD"
}

cmd_down() {
  require_env_var kind
  if ! kind_cluster_exists; then
    info "kind cluster '$DEMO_KIND_NAME' does not exist; nothing to clean"
    return 0
  fi
  if is_true "$DEMO_DELETE_CLUSTER"; then
    info "deleting kind cluster '$DEMO_KIND_NAME'"
    kind delete cluster --name "$DEMO_KIND_NAME"
    rm -f "$DEMO_KUBECONFIG"
    info "done"
    return 0
  fi
  require_env_var kubectl
  info "removing demo resources (keeping the cluster)"
  local ns
  for ns in "$TRAIN_NS" "$VLLM_NS" "$SKEW_NS"; do
    # Only namespaces this demo labeled are ever deleted, so a pre-existing
    # namespace with the same name survives DEMO_DELETE_CLUSTER=false.
    if [ "$(demo_owned "$ns" namespace "$ns")" = "true" ]; then
      K delete namespace "$ns" --wait=false >/dev/null
    fi
  done
  K delete events -A -l 'kube-osprey.io/demo=true' --ignore-not-found >/dev/null 2>&1 || true
  K -n "$DEMO_PROM_NS" delete deployment/gpu-demo-prometheus \
    --ignore-not-found >/dev/null 2>&1 || true
  K -n "$DEMO_PROM_NS" delete configmap/gpu-demo-prometheus \
    --ignore-not-found >/dev/null 2>&1 || true
  if [ "$(demo_owned "$DEMO_PROM_NS" svc prometheus)" = "true" ]; then
    K -n "$DEMO_PROM_NS" delete svc/prometheus --ignore-not-found >/dev/null
  fi
  strip_node_gpus
  info "demo resources removed; cluster kept"
}

cmd_status() {
  require_env_var kind
  require_env_var kubectl
  if ! kind_cluster_exists; then
    printf 'kind cluster %s not found (run: ./scripts/kind-gpu-demo.sh up)\n' "$DEMO_KIND_NAME"
    exit 0
  fi
  if [ ! -f "$DEMO_KUBECONFIG" ]; then
    kind export kubeconfig --name "$DEMO_KIND_NAME" --kubeconfig "$DEMO_KUBECONFIG"
  fi

  printf 'Cluster     : kind %s (kubeconfig %s)\n\n' "$DEMO_KIND_NAME" "$DEMO_KUBECONFIG"
  printf 'GPU nodes (injected capacity + labels):\n'
  K get nodes -o custom-columns='NAME:.metadata.name,GPU:.status.capacity.nvidia\.com/gpu,PRODUCT:.metadata.labels.nvidia\.com/gpu\.product,DRIVER:.metadata.labels.nvidia\.com/gpu\.driver-version,CUDA:.metadata.labels.nvidia\.com/cuda\.runtime\.version' 2>/dev/null ||
    K get nodes

  printf '\nDemo pods:\n'
  K get pods -A -l 'kube-osprey.io/demo=true' -o wide 2>/dev/null ||
    info 'no demo pods found'

  printf '\nXid hardware fault event:\n'
  K get events -A 2>/dev/null | grep -i 'xid' ||
    info 'no Xid event found (run up first?)'

  printf '\nMock Prometheus service:\n'
  K -n "$DEMO_PROM_NS" get svc prometheus -o wide 2>/dev/null ||
    info 'no prometheus service found'
  printf '  In-cluster URL : http://prometheus.%s.svc.cluster.local:9090\n' "$DEMO_PROM_NS"
  printf '  API proxy path  : /api/v1/namespaces/%s/services/http:prometheus:9090/proxy\n' "$DEMO_PROM_NS"
  printf '  Port-forward    : kubectl --kubeconfig %s -n %s port-forward svc/prometheus 9090:9090\n' "$DEMO_KUBECONFIG" "$DEMO_PROM_NS"

  printf '\nKubeOsprey next step:\n'
  printf '  KUBECONFIG=%s ./kube-osprey\n' "$DEMO_KUBECONFIG"
}

case "${1:-up}" in
  up|"") cmd_up ;;
  down) cmd_down ;;
  status) cmd_status ;;
  -h|--help|help) usage ;;
  *) usage >&2; exit 1 ;;
esac