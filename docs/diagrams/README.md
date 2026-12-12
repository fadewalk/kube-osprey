# Architecture diagram specs

Source specs for the interactive diagrams on the Architecture page
(`docs/guide/architecture.md` and `docs/en/guide/architecture.md`).
Rendered with [Archify](https://github.com/tt-a1i/archify); the generated
HTML lives in `docs/public/diagrams/{en,zh}/` and is embedded through the
`DiagramFrame` component in `docs/.vitepress/theme/components/`.

Edit the JSON here, never the generated HTML.

## Layout

```
docs/diagrams/en/<name>.<type>.json   English specs (locale "en")
docs/diagrams/zh/<name>.<type>.json   Chinese specs (locale "zh-CN")
docs/public/diagrams/en/<name>.html   generated, served at /diagrams/en/<name>.html
docs/public/diagrams/zh/<name>.html   generated, served at /diagrams/zh/<name>.html
```

Both locales share the same layout values (positions, sizes, columns,
`viewBox`); only display text differs. Code identifiers, paths, and endpoints
are kept verbatim in both.

| Spec | Type | Shows |
| --- | --- | --- |
| `kube-osprey-architecture.architecture.json` | architecture | 19 components: SPA → Gin → resources / AI / governance / platform → ClusterManager → K8s |
| `kube-osprey-request-sequence.sequence.json` | sequence | Auth, RBAC, informer cache, silent JWT refresh |
| `kube-osprey-auth.sequence.json` | sequence | Four login sources, session issue, per-request RBAC |
| `kube-osprey-cluster-sync.lifecycle.json` | lifecycle | ClusterManager reconcile loop and ClientSet states |
| `kube-osprey-cluster-agent.workflow.json` | workflow | Agent manifest, NaCl registration, remotedialer tunnel |
| `kube-osprey-resource-sync.dataflow.json` | dataflow | Reflectors, `sync_objects`, API fallback, search and topology |
| `kube-osprey-resource-write.workflow.json` | workflow | Write verbs, batch operations, snapshots and history |
| `kube-osprey-logs-terminal.workflow.json` | workflow | Log streams, web terminal, exec and proxy routing |
| `kube-osprey-helm.workflow.json` | workflow | Release actions, scheduler lock, auto-upgrade and rollback |
| `kube-osprey-health.workflow.json` | workflow | Parallel node/Pod/PVC/control-plane checks and scoring |
| `kube-osprey-ai-toolcall.sequence.json` | sequence | SSE chat, tool authorization, plan gate, approval, apply |
| `kube-osprey-mcp.sequence.json` | sequence | MCP handshake, rate limit, read tools, plan tools |
| `kube-osprey-changeplan.lifecycle.json` | lifecycle | Change plan state machine, approval, apply and rollback |
| `kube-osprey-notification.workflow.json` | workflow | Poller, fingerprints, subscriptions and channel delivery |
| `kube-osprey-plugins.workflow.json` | workflow | Upload/Catalog/npm sources, manifest checks, Module Federation |
| `kube-osprey-metrics-dataflow.dataflow.json` | dataflow | Prometheus routing, pkg/metrics, metrics-server fallback |
| `kube-osprey-build-pipeline.workflow.json` | workflow | pnpm → static/ → go:embed → binary → Helm, plus make dev |

## Regenerating

The Archify CLI is distributed as a skill (`~/.zcode/skills/archify`). From
the repository root:

```bash
ARCHIFY=~/.zcode/skills/archify/bin/archify.mjs

# validate one spec (architecture type also checks referenced repo paths)
node "$ARCHIFY" validate sequence docs/diagrams/en/kube-osprey-request-sequence.sequence.json \
  --quality showcase --json
node "$ARCHIFY" validate architecture docs/diagrams/en/kube-osprey-architecture.architecture.json \
  --quality showcase --json --repo-root .

# render one spec
node "$ARCHIFY" deliver sequence docs/diagrams/en/kube-osprey-request-sequence.sequence.json \
  docs/public/diagrams/en/kube-osprey-request-sequence.html --quality showcase --json
```

`deliver` fails if the showcase quality gate does not pass, so a successful
run is also a validation. Regenerate both locales whenever a shared layout
value changes.

## Embedding and motion

`DiagramFrame` adds a small toolbar above each iframe:

- **Motion** writes `localStorage["archify-motion"]` (`live` / `still`) and
  remounts the iframe. `DiagramFrame` then strips Archify's `data-embed`
  attribute after load, re-applies the embed layout in its own stylesheet, and
  calls `Archify.motionGovernor.setMode("live")`. This is required because
  Archify deliberately pauses ambient flow in embed mode; without the
  override the page renders a still SVG even though the viewer reports Live.
- **Expand** opens an in-page 94vw × 92vh dialog with the same diagram.
- **Open in new tab** keeps the full Archify viewer, including its own toolbar
  and guided views.

The iframe uses `?embed=1`, which hides Archify's chrome but keeps the SVG
interactions: wheel zoom, drag pan, node passport and drilldown. The page
removes that attribute after load to re-enable ambient motion, so the frame
must stay same-origin: do not add a `sandbox` attribute without
`allow-same-origin`, or the override cannot reach the viewer document.

## Text width budgets

Showcase quality rejects labels wider than their node. These limits were
measured against the current layouts and apply to the English specs in
particular (Chinese text is roughly half the width per character):

| Diagram type | Node width | Label | Sublabel |
| --- | --- | --- | --- |
| workflow (`width: 132`) | 132 px | ≤ 19 chars | ≤ 27 chars |
| lifecycle (default) | 118 px | ≤ 17 chars | ≤ 24 chars |
| dataflow (default) | 112 px | ≤ 16 chars | fixed 7 px |
| sequence participant | 113 px | ≤ 16 chars | ≤ 20 chars |
| architecture (`size` per node) | 150–170 px | fits `size[0]` | ≤ 28 chars |

Node sublabels in workflow and lifecycle diagrams shrink to fit; the gate
fails when the projected size at a 1440 px viewport drops below 6 px, which
is what the sublabel column above protects against. Connection labels in the
architecture diagram must also fit the gap between the two components they
join (`labelDy` moves a label off the line when it cannot).

Sequence diagrams have an additional budget: keep the `viewBox` width at or
below 992 px when a participant sublabel is 6.4 px, and leave about 98 px of
legend space below the last message. If a six-participant diagram cannot fit
both, split the flow instead of shrinking the text.

## Fact baseline

Facts were verified against `main` at `836b0c7` (2026-12-12): middleware and
handler names, `/api/v1/ai/*`, `/api/v1/mcp`, `/api/v1/prometheus/*`,
`/api/v1/change-plans`, the `kubeosprey-<ID>-<SECRET>` API key format,
JWT 24 h / cookie 48 h, the one-minute cluster reconcile, the 30-minute
change-plan TTL, the 60 req/min MCP rate limit, `AuthorizeToolForUser`,
permission profile names, the `kube-osprey` binary name, and the
`ghcr.io/fadewalk/kube-osprey` image. When any of these change, update the
spec and the surrounding prose in the Architecture pages together.

All specs pin `meta.repository.revision` to `836b0c7` and carry `sources`
references for their components, stages, or participants. Validate with
`--repo-root .` so the recorded paths and lines stay pinned to that revision.
