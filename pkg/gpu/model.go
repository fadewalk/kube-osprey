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

// Card is one physical accelerator as seen on a node.
type Card struct {
	Index  int    `json:"index"`
	UUID   string `json:"uuid,omitempty"`
	Model  string `json:"model,omitempty"`
	Vendor string `json:"vendor"`
	// Owner is nil when the card is idle.
	Owner *CardOwner `json:"owner,omitempty"`
	// Attribution is AttributionUUID when Owner was resolved from the device
	// plugin's UUID environment, AttributionInferred when it was derived from
	// resource requests alone.
	Attribution string `json:"attribution,omitempty"`
}

// CardOwner describes the workload holding a card.
type CardOwner struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container,omitempty"`
	Phase     string `json:"phase,omitempty"`
	// VGPU marks a shared card (HAMi and friends).
	VGPU bool `json:"vgpu,omitempty"`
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
	// Quarantined means the node is cordoned or carries a NoSchedule taint,
	// which is how NVSentinel pulls a faulty GPU out of rotation.
	Quarantined bool `json:"quarantined"`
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
	ReasonInsufficientGPU  QueueReason = "InsufficientGPU"
	ReasonTaintMismatch    QueueReason = "TaintMismatch"
	ReasonSelectorMismatch QueueReason = "SelectorMismatch"
	ReasonUnschedulable    QueueReason = "Unschedulable"
	ReasonUnknown          QueueReason = "Unknown"
)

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
}

// FleetOverview is the multi-cluster roll-up used by the GPU landing page.
type FleetOverview struct {
	Overview
	Cluster string    `json:"cluster"`
	Error   string    `json:"error,omitempty"`
	Since   time.Time `json:"since"`
}
