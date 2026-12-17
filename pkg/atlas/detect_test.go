package atlas

import "testing"

func TestCatalogShape(t *testing.T) {
	cat := CatalogSnapshot()
	if len(cat.Components) != 69 {
		t.Fatalf("components = %d, want 69", len(cat.Components))
	}
	layers := map[string]int{}
	for _, c := range cat.Components {
		layers[c.Layer]++
		if c.ID == "" || c.Name == "" {
			t.Errorf("component with empty id/name: %+v", c)
		}
	}
	for _, l := range layerInfos {
		if layers[l.ID] == 0 {
			t.Errorf("layer %s has no components", l.ID)
		}
	}
	if len(layers) != 7 {
		t.Errorf("layers = %d, want 7", len(layers))
	}
	for id, rule := range detectRules {
		if _, ok := findComponent(cat, id); !ok {
			t.Errorf("detect rule for unknown component %q", id)
		}
		if rule.Always && id != "kube-scheduler" {
			t.Logf("always-on rule for %s", id)
		}
	}
}

func findComponent(cat Catalog, id string) (Component, bool) {
	for _, c := range cat.Components {
		if c.ID == id {
			return c, true
		}
	}
	return Component{}, false
}

func TestDetectDoesNotCrossMatchArgoComponents(t *testing.T) {
	inv := inventory{
		crds:          map[string]bool{"applications.argoproj.io": true},
		crdGroups:     map[string]bool{"argoproj.io": true},
		nodeResources: map[string]int{},
		nodeLabels:    map[string]int{},
	}
	if status, _, _ := inv.detect("argocd"); status != "detected" {
		t.Errorf("argocd status = %q, want detected", status)
	}
	if status, _, _ := inv.detect("argo"); status != "not_found" {
		t.Errorf("argo status = %q, want not_found (only Argo CD CRD present)", status)
	}
	if status, _, _ := inv.detect("rollouts"); status != "not_found" {
		t.Errorf("rollouts status = %q, want not_found", status)
	}
}

func TestDetectWorkloadAndHealth(t *testing.T) {
	inv := inventory{
		crds:       map[string]bool{},
		crdGroups:  map[string]bool{"kueue.x-k8s.io": true},
		nodeLabels: map[string]int{},
		nodeResources: map[string]int{
			"nvidia.com/gpu": 8,
		},
		workloads: []workloadInfo{
			{Kind: "Deployment", Namespace: "gpu-operator", Name: "gpu-operator", Ready: 1, Desired: 1},
			{Kind: "Deployment", Namespace: "kueue-system", Name: "kueue-controller-manager", Ready: 0, Desired: 1},
		},
	}
	if status, health, _ := inv.detect("gpu-operator"); status != "detected" || health != "healthy" {
		t.Errorf("gpu-operator = %q/%q, want detected/healthy", status, health)
	}
	if status, health, _ := inv.detect("kueue"); status != "detected" || health != "degraded" {
		t.Errorf("kueue = %q/%q, want detected/degraded", status, health)
	}
	if status, _, _ := inv.detect("device-plugin"); status != "detected" {
		t.Errorf("device-plugin = %q, want detected from node resource", status)
	}
	if status, _, _ := inv.detect("vllm"); status != "not_found" {
		t.Errorf("vllm = %q, want not_found", status)
	}
	if status, _, _ := inv.detect("torchrun"); status != "unknown" {
		t.Errorf("torchrun = %q, want unknown (no automatic rule)", status)
	}
}

func TestDetectSoftRuleStaysUnknown(t *testing.T) {
	inv := inventory{crds: map[string]bool{}, crdGroups: map[string]bool{}, nodeResources: map[string]int{}, nodeLabels: map[string]int{}}
	if status, _, _ := inv.detect("mig"); status != "unknown" {
		t.Errorf("mig = %q, want unknown for soft rule without evidence", status)
	}
	if status, _, _ := inv.detect("rdma"); status != "unknown" {
		t.Errorf("rdma = %q, want unknown for soft rule without evidence", status)
	}
}