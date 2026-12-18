# AGENTS.md

KubeOsprey is a single-binary Kubernetes console: Go backend, React/Vite frontend in
`ui/`, and built frontend assets embedded from `static/`.

It began as a fork of `kite-org/kite` but has fully diverged and now evolves
independently: upstream code sync and cherry-picking are permanently cut off, and the
project is no longer bound by upstream structure or its "built-in pages + plugin
packages" dual-track burden. Do not consult or track upstream code to justify changes
here. The Go module path is `github.com/fadewalk/kube-osprey`, environment variables
use the `KUBE_OSPREY_*` prefix, and the chart lives at `charts/kube-osprey` (published
as `oci://ghcr.io/fadewalk/charts/kube-osprey`). Do not reintroduce `kite`
identifiers. Only the Apache-2.0 compliance notice (`NOTICE`) plus the SDK-pinned
frontend plugin federation contracts are kept: `@kite-dev/plugin-sdk`,
`kite_plugin_*`, the `kite-plugin-*` i18n namespace and the host name `kite` are
read as-is because plugins built against the SDK depend on them. The legacy
`KITE_*` env-var fallback, the `kite<ID>-` API key prefix, `requires.kite` in
plugin manifests and the default `plugins.kitehq.dev` catalog request were removed
during the rebranding refactor and must not be reintroduced. Unless there is an
explicit external compatibility requirement, adding any new compatibility shim for
legacy `kite` identifiers is forbidden.

All AI coding agents and developers MUST read and follow `PRODUCT-SPEC.md` before
starting a new feature; it is the source of truth for product direction and
architecture. The section below is the enforceable summary.

## Product positioning & architecture guardrails（产品定位与架构红线）

Core positioning: the standard Kubernetes console is only the base layer. The system
evolves toward a lightweight single-binary AI-native ops workspace (AI SRE & GPU Ops)
built on three pillars:

1. **GPU compute insight & FinOps** — non-invasive per-card attribution,
   idle/inefficient GPU identification, and cost allocation, with graceful
   degradation when Prometheus/DCGM is absent.
2. **Full-stack causal diagnostics for training & inference (AI SRE)** — correlate
   K8s Events, pod log fingerprints, DCGM/metrics, and scheduler queues; cover
   NVIDIA Xid classification, NCCL slow-rank/hang detection, vLLM/SGLang inference
   health and OOM triage; produce approvable remediation change plans.
3. **Secure AI ops gateway (Agentic Ops)** — RBAC + read-only MCP tools + ChangePlan
   approval state machine + change blast-radius analysis + audit logs.

Non-goals (hard boundaries):

- No heavy multi-cluster federation or heterogeneous compute scheduling: do not
  introduce or maintain Karmada/Volcano/HAMi control-plane logic.
- Never force-inject invasive agents/DaemonSets into user clusters. Keep the
  single-binary + optional `cluster-agent` reverse tunnel + read-only
  Discovery/Dynamic Client observation philosophy.
- Do not keep stacking traditional K8s CRUD list/detail pages, and do not maintain
  the "built-in pages + standalone plugin packages" dual-track duplicate frontend.
- Every new backend route MUST go through declarative RBAC policy validation.
  Mounting cluster endpoints without the unified authorization guard, or before
  `RBACMiddleware`, is strictly forbidden.

## Scope

- Make only requested or clearly necessary changes. Keep them local; avoid
  unrelated refactors, extra features, and speculative abstractions or fallbacks.
  Avoid general-purpose refactors unrelated to the core AI SRE line.
- Structural cleanup, decoupling, and unit-test coverage around the core AI SRE
  capabilities and the security/performance base are encouraged — in particular
  filling in unit tests for key packages: `pkg/gpu`, `pkg/ai`, `pkg/mcpserver`,
  `pkg/changeplan`, `pkg/middleware`, `pkg/plugins`.
- Do not write new tests unless the user explicitly asks, except that adding or
  filling in unit tests for the key packages listed above is encouraged as part of
  core-line work.
- Let code explain itself. Add comments only when needed to explain non-obvious
  intent or constraints, and keep them brief.

## Commands and verification

- Local development: `make dev`. Full build: `make build`.
- Go: run existing tests for the affected package, e.g. `go test ./pkg/resources`.
- Frontend: `pnpm --dir ui exec tsc --noEmit -p tsconfig.app.json`.
  Use `tsconfig.node.json` for `ui/vite.config.ts`. The `type-check` script's
  root config has no source files, so use these explicit project commands.
- Before committing, `make pre-commit` must pass. It formats and lints the whole
  repository; inspect its changes and keep the commit scoped.

Other commands are in `Makefile` and `ui/package.json`. Choose checks relevant to
the change and stop once they pass. For documentation-only edits, review the
diff and referenced paths or commands; skip application tests and builds.

## Project conventions

- Use existing Kubernetes resource handlers and clients. Preserve cluster scope,
  namespace scope, and `_all` behavior, including existing auth, RBAC, and AI tool
  authorization paths.
- When adding or renaming resource surfaces, keep `pkg/common/resource.go`,
  `pkg/resources/handler.go`, `ui/src/lib/resource-catalog.ts`, and the relevant
  routes/pages/components in sync.
- Store sensitive persisted values with `model.SecretString`; never log secrets.
- When changing runtime environment variables, check both
  `pkg/common/common.go` and the relevant values/templates under
  `charts/kube-osprey`. Settings managed by `internal/config.go` must remain
  read-only in the UI.
- Releases are cut by pushing a `vX.Y.Z` tag on `main`. The release workflow
  stamps the chart version from the tag, so do not bump
  `charts/kube-osprey/Chart.yaml` by hand.

## UI

- Keep UI simple and consistent with existing visual and interaction patterns.
- Reuse existing components; place reusable feature components under
  `ui/src/components`.
- Treat `ui/src/components/ui` as shadcn-managed primitives; edit them only when
  the primitive itself must change.
- Use i18n for user-visible text and keep `ui/src/i18n/locales/en.json` and
  `zh.json` in sync.

## Generated files

- Do not hand-edit `static/`, `kube-osprey`, `bin/`, or dependency/cache directories.
  Regenerate frontend assets with `make frontend`.
- Change `go.sum`, `ui/pnpm-lock.yaml`, or `e2e/pnpm-lock.yaml` only when
  dependency changes require it.
