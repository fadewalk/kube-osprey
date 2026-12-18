# Parsing NVIDIA Xid and NCCL hangs without intrusion: an evidence-chain causal diagnosis engine and an offline Snapshot Eval harness

The classic 3 a.m. troubleshooting path on a training cluster is: node conditions → events → container termination messages → logs → DCGM metrics, grepping by hand the whole way. KubeOsprey freezes that path into a **deterministic causal engine** — reading only public Kubernetes state and existing metric series, emitting structured findings with evidence chains, and pinning every rule with offline snapshot evals so diagnosis logic cannot silently regress. This article dissects [`pkg/gpu/causal.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/causal.go), [`pkg/gpu/diagnosis.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/diagnosis.go) and the eval suite [`pkg/gpu/eval_test.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/eval_test.go).

## Design principle: the evidence chain precedes the verdict

The entry point is `buildDiagnosis` (`pkg/gpu/diagnosis.go`) — a single-pass rule scan over the shared cluster snapshot (nodes, GPU pods, events, queue and scheduler state). Every `Finding` it emits carries:

- a stable `code` (e.g. `xid_hardware_fault`, `nccl_collective_stall`) and a `rootCauseCategory` (`hardware_fault`/`software_cuda_error`/`memory_exhaustion`/`collective_timeout`/`inference_capacity`, …);
- **raw evidence** `evidence[]`: the scheduler's own wording, Node Condition messages, event text, log fingerprints — never paraphrased away (`FindingEvidence` keeps kind/ref/message/count/lastSeen);
- `advice` (one human-readable remediation sentence) and `actions` (next-step codes the UI localises);
- an optional `suggestedPlan`: a pre-filled ChangePlan step set (below).

The rule layer covers: NotReady/unhealthy/cordoned nodes, GPU allocatable at zero (device plugin never came up), GPU-labelled nodes without accelerator resources, driver-version drift, queue attribution (InsufficientGPU/TaintMismatch/SelectorMismatch/Unschedulable), pod failures (CrashLoopBackOff/OOMKilled, …), hardware-keyword events, stopped/backlogged Kueue queues and incomplete Volcano gangs. Hard caps (100 findings, 6 evidence entries each) keep large clusters from flooding the page.

## Xid classification: twelve fingerprint codes and "hardware wins"

`pkg/gpu/causal.go` ships an NVIDIA Xid fingerprint dictionary (`xidFingerprints`) split by remediation path:

| Class | Codes | Meaning | Direction |
| --- | --- | --- | --- |
| Hardware fault (`hardware_fault`) | 48, 63, 64 | double-bit ECC / row-remap failure and degradation | Isolate the node + hardware ticket |
| | 74 | NVLink error | Isolate the node |
| | 79 | GPU fallen off the bus | Isolate the node + ticket |
| | 95 | GSP microcontroller fault | Isolate; expect reset/replacement |
| Software/CUDA (`software_cuda_error`) | 13, 31, 43, 45 | graphics engine exception / MMU page fault / user-mode submission failure / preempted stuck channel | **State explicitly that hardware is fine**; fix the operator/kernel and bounds, restart the job |

Extraction is a single regex `(?i)\bXid\b[\s:]*\(?(\d+)\)?` scanning five sites: Node Conditions, K8s events, container termination messages, pod log tails and DCGM `DCGM_FI_DEV_XID_ERRORS` counters. Unknown codes synthesize a cautious warning (`unknown_xid`) that defers to the NVIDIA reference.

Two anti-misjudgment rules:

1. **Hardware wins on mixed reports**: when one text mentions both hardware- and software-class codes, the root cause is recorded as `hardware_fault` — the operator must treat the node as suspect either way;
2. **Software codes never accuse a node**: a CUDA-program Xid 31 finding carries no node field, suggests no cordon, and its advice says outright that no hardware repair is warranted.

Hardware-class findings automatically attach a `suggestedPlan`: `patch_resource` sets `spec.unschedulable=true` on the node (the cordon equivalent), with args matching the plan-mutation tool schema verbatim for one-click submission to [Change Plans](./change-plans) approval.

## NCCL hangs: cross-pod aggregation and the ringleader rank

Logs are distilled to **fingerprints only**; raw text never leaves the function (`fingerprintLog`): Xid codes, CUDA OOM markers (`cuda out of memory`, `torch.OutOfMemoryError`, …) and NCCL patterns. NCCL patterns come in two strengths:

- Strong: `nccl_error` (NCCL …error/invalid usage/unhandled/remote process exited), `collective_watchdog_timeout` (watchdog caught collective operation timeout), `nccl_socket_timeout`;
- Weak: `connection reset by peer`, `socket error` — never convicting on their own.

`ncclFindings` aggregates fingerprints per workload into `rankSignal`s and emits exactly **one** `nccl_collective_stall` finding when any of these holds:

1. ≥2 ranks show strong fingerprints;
2. ≥1 strong fingerprint plus restart divergence across ranks (max−min ≥2 — some ranks keep dying while others live);
3. strong ≥1 + weak ≥1 and, with utilization data present, every card averages <5% (the collective spins idle).

The ringleader is the rank with the most restarts, tie-broken by the lowest utilization; the evidence lists each rank's `restarts/nccl labels/avgUtil/node` and the suggested plan deletes that pod so its controller recreates it. DCGM window averages participate in the decision, but the pure-log branch works without Prometheus too.

## RBAC-gated log fingerprints

Log pulls (`collectLogFingerprints`) check `pods/log` **per pod namespace individually** (`rbac.CanAccess`): without permission the pod is skipped and counted, and **the log API is never touched at all**; the report notes "N pod(s) skipped: missing pods/log permission" and the affected findings are stamped `logsChecked=false`. Sampling is budgeted: only suspicious pods are pulled (ranked by failures/restarts/not-ready/implication from hardware or NCCL findings), at most 8 pods, 80 lines / 16 KiB tail each, concurrency 4, 3-second per-pull timeout. The shared snapshot contains public state only, and **per-user enrichment is computed fresh per request and never written back to the cache** — one user's log visibility cannot leak into another user's report.

## Two more zero-intrusion capabilities

The same engine also does:

- **Startup breakdown**: rebuilds the `scheduling_wait → image_pull → init_container → model_load → container_start` timeline from pod conditions and kubelet events (Pulling/Pulled/ErrImagePull); >180s raises info, >300s warning, and names the dominant stage;
- **Inference engine detection**: recognises vllm/sglang/tgi/ollama from images/commands/args/env prefixes alone (no exec, no sidecar) and extracts the model name from `--model`-style flags. CUDA OOM advice can therefore be as specific as "lower vLLM's `--gpu-memory-utilization` (e.g. 0.85) or cap `--max-model-len`; model qwen-72b". Serving health thresholds — KV cache >90%/98%, TTFT >2s, TPOT >0.2s — also live here (metrics come from the vLLM/SGLang series in `pkg/prometheus/gpu_metrics.go`).

## Snapshot Eval: thirteen offline incident scenes

The worst enemies of diagnosis rules are regressions and false positives. `TestDiagnosisEvalSuite` in [`pkg/gpu/eval_test.go`](https://github.com/fadewalk/kube-osprey/tree/main/pkg/gpu/eval_test.go) fixes thirteen scenarios with pure in-memory fixtures (nodes/pods/events/log texts/DCGM cards/inference metrics; `enrichOffline` runs the exact production enrichment pipeline with an injected fake log fetcher whose **call count is asserted**):

| # | Scenario | Assertion highlights |
| --- | --- | --- |
| S1 | `xid79_hardware_drop_cordons_node` | Xid 79 → critical hardware fault + schema-valid cordon plan |
| S2 | `xid31_software_cuda_not_hardware` | a software code is **never** reported as hardware, no cordon, advice says hardware is fine |
| S3 | `nccl_multirank_training_stall` | 4 ranks aggregate into one finding; ringleader = worker-0 with most restarts; plan deletes it |
| S4 | `vllm_kv_cache_saturated` | KV 95% + queued → critical with concrete parameter advice |
| S5 | `vllm_cuda_oom_param_advice` | vllm detected from the image, model name from args; advice cites both |
| S6 | `zombie_alloc_vs_busy_computation` | the zombie card is listed; the 88%-utilization card on the same node is **not** |
| S7 | `multi_gpu_skew_single_card_working` | 4 requested, 1 driven → skew; 4 fully driven → not |
| S8 | `startup_stuck_image_pull` | dominant startup stage = image_pull (with ImagePullBackOff detail) |
| S9 | `no_prometheus_graceful_degrade` | without Prometheus: static allocation kept, human-readable degradation reason, collections `[]` not null |
| S10 | `no_pods_log_rbac_safe_degrade` | without `pods/log`: **log API call count must be 0**, `logsChecked=false`, note explains |
| S11 | `kueue_quota_blocked` | quota exceeded plus a stopped ClusterQueue both surface (workload-level + queue-level) |
| S12 | `healthy_cluster_zero_false_positives` | **a healthy cluster yields zero findings and zero waste signals** — the false-positive gatekeeper |
| S13 | `tgi_ttft_degraded` | TGI detected from the image; TTFT 5.2s → warning |

Three mechanisms run across the whole suite:

1. **`validateSuggestedPlans`**: every `SuggestedPlan` in a report must use a plan-mutation tool and pass that tool's schema checks (patch is valid JSON, pod deletion carries a namespace, …) — "one-click submit as a change plan" always works;
2. **The false-positive gate**: S12 is a hard zero-noise baseline; a healthy cluster must stay silent;
3. **Pass-rate summary**: the suite logs `EVAL SUMMARY: n/13 scenarios passed` and fails unless all pass.

The suite also covers the FinOps side (S6/S7/S9/S12), so the thresholds and degradation behavior of [GPU FinOps](./gpu-finops-case) sit under the same regression umbrella. Running `go test ./pkg/gpu -run TestDiagnosisEvalSuite` before touching any diagnosis rule is a hard constraint of this repository (see Section 5 of [PRODUCT-SPEC](https://github.com/fadewalk/kube-osprey/blob/main/PRODUCT-SPEC.md)).

## Wiring into the safety gateway

Diagnosis is read-only; remediation always passes approval: `get_gpu_diagnosis` is a read-only tool on the MCP surface (see the [MCP safety gateway deep dive](./mcp-changeplan-safety)), and a submitted `suggestedPlan` only lands after dry-run, blast-radius analysis and the one-time-token ChangePlan state machine. Evidence chain + approval chain — together they close the AI SRE loop.

For daily usage see [GPU & Accelerators](./gpu); for wiring Prometheus/DCGM see [Prometheus Setup](../config/prometheus-setup).
