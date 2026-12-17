package gpu

import "time"

// Vendor resource keys we recognise. Kubernetes exposes accelerators as
// extended resources, so a node only reports a count — it never says which
// physical card belongs to which pod. Everything below is about closing that
// gap without asking the cluster to install anything.
const (
	VendorNVIDIA = "nvidia"
	VendorAMD    = "amd"

	// AttributionUUID means the value came from the device plugin writing the
	// assigned GPU UUIDs into the container environment, which is exact.
	AttributionUUID = "uuid"
	// AttributionInferred means we only know how many cards a pod asked for,
	// so card assignment is a best-effort ordering. The UI must say so.
	AttributionInferred = "inferred"
)

// resourceKeys maps the extended resource name to its vendor.
var resourceKeys = map[string]string{
	"nvidia.com/gpu": VendorNVIDIA,
	"amd.com/gpu":    VendorAMD,
}

// Card is one accelerator slot as seen on a node: a whole GPU or, on MIG
// nodes, one schedulable MIG slice.
type Card struct {
	Index  int    `json:"index"`
	UUID   string `json:"uuid,omitempty"`
	Model  string `json:"model,omitempty"`
	Vendor string `json:"vendor"`
	// MIGProfile is set on cards generated from a nvidia.com/mig-* resource,
	// e.g. "1g.5gb" for nvidia.com/mig-1g.5gb; empty on whole-GPU cards.
	MIGProfile string `json:"migProfile,omitempty"`
	// Owner is nil when the card is idle. On a card with several occupants it
	// keeps pointing at the first one for backward compatibility; Owners
	// carries everyone.
	Owner *CardOwner `json:"owner,omitempty"`
	// Owners lists every workload holding the card — one entry for an
	// exclusively owned card, several when the same physical UUID is shared
	// (vGPU / shared schedulers such as HAMi). The second tenant is kept, not
	// dropped.
	Owners []CardOwner `json:"owners,omitempty"`
	// Shared marks a card occupied by more than one workload.
	Shared bool `json:"shared,omitempty"`
	// Attribution is AttributionUUID when Owner was resolved from the device
	// plugin's UUID environment, AttributionInferred when it was derived from
	// resource requests alone.
	Attribution string `json:"attribution,omitempty"`
	// Telemetry is the card's live DCGM reading, merged when the cluster
	// exposes dcgm-exporter series; nil means no live data for this card.
	Telemetry *CardTelemetry `json:"telemetry,omitempty"`
}

// CardTelemetry is one card's live DCGM snapshot. Zero values mean the
// underlying series was absent; Live distinguishes a matched card from a
// missing one.
type CardTelemetry struct {
	UtilPct     float64 `json:"utilPct"`
	MemUsedMiB  float64 `json:"memUsedMiB"`
	MemTotalMiB float64 `json:"memTotalMiB"`
	TempCelsius float64 `json:"tempCelsius"`
	PowerWatts  float64 `json:"powerWatts"`
	XIDErrors   float64 `json:"xidErrors"`
	Live        bool    `json:"live"`
}

// NodeTelemetrySummary aggregates the live card readings for a node header.
// Live is true when at least one card matched a DCGM series.
type NodeTelemetrySummary struct {
	AvgUtilPct      float64 `json:"avgUtilPct"`
	MaxTempCelsius  float64 `json:"maxTempCelsius"`
	TotalPowerWatts float64 `json:"totalPowerWatts"`
	MemUsedMiB      float64 `json:"memUsedMiB"`
	MemTotalMiB     float64 `json:"memTotalMiB"`
	Live            bool    `json:"live"`
}

// CardOwner describes the workload holding a card.
type CardOwner struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container,omitempty"`
	Phase     string `json:"phase,omitempty"`
	// VGPU marks a shared card (HAMi and friends).
	VGPU bool `json:"vgpu,omitempty"`
	// Workload is the top-level object the pod belongs to. A card owner shown as
	// "train-resnet-0" says nothing when the run has forty replicas; the answer
	// people want is "PyTorchJob/train-resnet". Nil when the chain could not be
	// resolved.
	Workload *WorkloadRef `json:"workload,omitempty"`
}

// WorkloadRef names the top-level orchestration object behind a pod. It is
// resolved by walking owner references, so it works for built-in controllers and
// for CRDs (Kubeflow, KubeRay, JobSet, KServe) without knowing their schemas.
type WorkloadRef struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Group     string `json:"group,omitempty"`
	// Chain is the path walked from the pod upward, closest parent first, e.g.
	// ["Job/train-resnet-worker-0", "JobSet/train-resnet"].
	Chain []string `json:"chain,omitempty"`
}

// HealthCondition is a non-standard node condition. NVIDIA NVSentinel and
// node-problem-detector both publish their findings here, so surfacing every
// extension condition covers whichever agent a cluster runs.
type HealthCondition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
	LastTransitionTime string `json:"lastTransitionTime,omitempty"`
	// Problem flips the meaning of Status for conditions whose name already
	// says which side is good news. GpuDriverReady=True means healthy, while
	// GpuXidError=True means broken; without this the UI would paint both red.
	Problem bool `json:"problem"`
}

// MIGProfileSummary breaks down one MIG slice profile the node advertises,
// e.g. nvidia.com/mig-1g.5gb. Capacity counts the slices the node hosts;
// Allocated sums what pods on the node already requested of that exact
// profile; Available is the schedulable remainder.
type MIGProfileSummary struct {
	Profile   string `json:"profile"`
	Capacity  int    `json:"capacity"`
	Allocated int    `json:"allocated"`
	Available int    `json:"available"`
}

// NodeGPU is the per-node view: capacity, the cards themselves, and why the
// node is (or is not) usable.
type NodeGPU struct {
	Name          string            `json:"name"`
	Ready         bool              `json:"ready"`
	Schedulable   bool              `json:"schedulable"`
	Vendor        string            `json:"vendor"`
	Model         string            `json:"model,omitempty"`
	DriverVersion string            `json:"driverVersion,omitempty"`
	CUDAVersion   string            `json:"cudaVersion,omitempty"`
	MIGEnabled    bool              `json:"migEnabled"`
	Capacity      int               `json:"capacity"`
	Allocatable   int               `json:"allocatable"`
	Allocated     int               `json:"allocated"`
	Free          int               `json:"free"`
	Cards         []Card            `json:"cards"`
	Health        []HealthCondition `json:"health,omitempty"`
	Taints        []NodeTaint       `json:"taints,omitempty"`
	// MIGProfiles lists every nvidia.com/mig-* resource the node advertises,
	// whatever the strategy, so mig.strategy=single nodes (which never expose
	// nvidia.com/gpu) carry their slice capacity instead of being skipped.
	MIGProfiles []MIGProfileSummary `json:"migProfiles,omitempty"`
	// Quarantined means the node is cordoned or carries a NoSchedule taint,
	// which is how NVSentinel pulls a faulty GPU out of rotation.
	Quarantined bool `json:"quarantined"`
	// TelemetrySummary aggregates the node's live DCGM card readings; nil when
	// no DCGM series matched any card.
	TelemetrySummary *NodeTelemetrySummary `json:"telemetrySummary,omitempty"`
}

// NodeTaint mirrors corev1.Taint without dragging the whole type into JSON.
type NodeTaint struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect"`
}

// Overview aggregates the fleet.
type Overview struct {
	Nodes            int `json:"nodes"`
	HealthyNodes     int `json:"healthyNodes"`
	QuarantinedNodes int `json:"quarantinedNodes"`
	Capacity         int `json:"capacity"`
	Allocated        int `json:"allocated"`
	Free             int `json:"free"`
	PendingGPUJobs   int `json:"pendingGpuJobs"`
}

// QueueReason classifies why a GPU pod cannot be scheduled.
type QueueReason string

const (
	ReasonInsufficientGPU    QueueReason = "InsufficientGPU"
	ReasonInsufficientCPU    QueueReason = "InsufficientCPU"
	ReasonInsufficientMemory QueueReason = "InsufficientMemory"
	ReasonInsufficientOther  QueueReason = "InsufficientOther"
	ReasonQuotaExceeded      QueueReason = "QuotaExceeded"
	ReasonTaintMismatch      QueueReason = "TaintMismatch"
	ReasonSelectorMismatch   QueueReason = "SelectorMismatch"
	ReasonUnschedulable      QueueReason = "Unschedulable"
	ReasonPodAffinity        QueueReason = "PodAffinity"
	ReasonVolumeAffinity     QueueReason = "VolumeAffinity"
	ReasonUnknown            QueueReason = "Unknown"
)

// QueueBlocker is one scheduler predicate that failed for a pending pod. The
// scheduler message packs several predicates into one sentence; splitting them
// keeps counts and resources available without editing the raw message.
type QueueBlocker struct {
	Reason   QueueReason `json:"reason"`
	Resource string      `json:"resource,omitempty"`
	// Count is the number of nodes the scheduler reported for this predicate.
	Count int `json:"count,omitempty"`
	// Detail is the original predicate clause, kept verbatim.
	Detail string `json:"detail,omitempty"`
	// Pods is how many pending pods in a workload group report this blocker.
	// Zero on a pod-level blocker.
	Pods int `json:"pods,omitempty"`
}

// QueuedPod is a GPU workload stuck before scheduling.
type QueuedPod struct {
	Namespace string      `json:"namespace"`
	Pod       string      `json:"pod"`
	GPU       int         `json:"gpu"`
	Reason    QueueReason `json:"reason"`
	// Message is the scheduler's own wording, kept verbatim so the UI never
	// paraphrases away the evidence.
	Message   string `json:"message,omitempty"`
	Age       string `json:"age,omitempty"`
	Since     string `json:"since,omitempty"`
	OwnerKind string `json:"ownerKind,omitempty"`
	OwnerName string `json:"ownerName,omitempty"`
	// Hint is a short human reading of Message.
	Hint string `json:"hint,omitempty"`
	// Blockers is the structured breakdown of Message.
	Blockers []QueueBlocker `json:"blockers,omitempty"`
	// GroupKey links this pod to a workload group in the queue report.
	GroupKey      string `json:"groupKey,omitempty"`
	Priority      int32  `json:"priority,omitempty"`
	PriorityClass string `json:"priorityClassName,omitempty"`
	// Workload is the top-level object that owns this pending pod, so a queue
	// entry reads "PyTorchJob/train-resnet" instead of one of its forty pods.
	Workload *WorkloadRef `json:"workload,omitempty"`
}

// QueuedWorkloadGroup aggregates pending pods by their top-level workload. One
// PyTorchJob with 64 pending workers is one row people can act on, not 64.
type QueuedWorkloadGroup struct {
	Key           string         `json:"key"`
	Namespace     string         `json:"namespace"`
	Workload      *WorkloadRef   `json:"workload,omitempty"`
	Pod           string         `json:"pod,omitempty"`
	PodCount      int            `json:"pods"`
	GPUs          int            `json:"gpus"`
	PrimaryReason QueueReason    `json:"primaryReason"`
	Blockers      []QueueBlocker `json:"blockers,omitempty"`
	Age           string         `json:"age,omitempty"`
	Since         string         `json:"since,omitempty"`
}

// QueueSummary rolls up the pending queue for the page header.
type QueueSummary struct {
	PendingPods      int            `json:"pendingPods"`
	PendingWorkloads int            `json:"pendingWorkloads"`
	RequestedGPUs    int            `json:"requestedGpus"`
	ReasonCounts     map[string]int `json:"reasonCounts,omitempty"`
}

// QueueReport is the single read model behind the queue explainer.
type QueueReport struct {
	Pods      []QueuedPod           `json:"pods"`
	Workloads []QueuedWorkloadGroup `json:"workloads"`
	Summary   QueueSummary          `json:"summary"`
}

// Fleet status values describe a cluster's GPU state from the fleet view.
const (
	FleetStatusHealthy     = "healthy"
	FleetStatusDegraded    = "degraded"
	FleetStatusUnreachable = "unreachable"
)

// FleetOverview is one cluster's row in the cross-cluster GPU fleet report.
type FleetOverview struct {
	Overview
	Cluster           string    `json:"cluster"`
	Version           string    `json:"version,omitempty"`
	Status            string    `json:"status"`
	Error             string    `json:"error,omitempty"`
	Notes             []string  `json:"notes,omitempty"`
	CriticalFindings  int       `json:"criticalFindings"`
	WarningFindings   int       `json:"warningFindings"`
	InfoFindings      int       `json:"infoFindings"`
	NodesAffected     int       `json:"nodesAffected"`
	WorkloadsAffected int       `json:"workloadsAffected"`
	Since             time.Time `json:"since"`
}

// FleetSummary is the roll-up across every visible cluster. Unreachable
// clusters are counted in Clusters but contribute no capacity numbers.
type FleetSummary struct {
	Clusters            int `json:"clusters"`
	HealthyClusters     int `json:"healthyClusters"`
	DegradedClusters    int `json:"degradedClusters"`
	UnreachableClusters int `json:"unreachableClusters"`
	Nodes               int `json:"nodes"`
	HealthyNodes        int `json:"healthyNodes"`
	QuarantinedNodes    int `json:"quarantinedNodes"`
	Capacity            int `json:"capacity"`
	Allocated           int `json:"allocated"`
	Free                int `json:"free"`
	PendingGPUJobs      int `json:"pendingGpuJobs"`
	CriticalFindings    int `json:"criticalFindings"`
	WarningFindings     int `json:"warningFindings"`
	NodesAffected       int `json:"nodesAffected"`
	WorkloadsAffected   int `json:"workloadsAffected"`
}

// FleetReport is the response of GET /api/v1/gpu/fleet.
type FleetReport struct {
	GeneratedAt time.Time       `json:"generatedAt"`
	Summary     FleetSummary    `json:"summary"`
	Clusters    []FleetOverview `json:"clusters"`
}
