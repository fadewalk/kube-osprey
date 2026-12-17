package karmada

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestParseCluster(t *testing.T) {
	item := &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"name":              "member1",
			"creationTimestamp": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339),
		},
		"spec": map[string]interface{}{
			"syncMode": "Push",
			"taints": []interface{}{
				map[string]interface{}{"key": "cluster.karmada.io/not-ready", "effect": "NoSchedule"},
			},
		},
		"status": map[string]interface{}{
			"kubernetesVersion": "v1.31.2",
			"nodeSummary": map[string]interface{}{
				"totalNum": float64(5),
				"readyNum": float64(4),
			},
			"conditions": []interface{}{
				map[string]interface{}{
					"type":               "Ready",
					"status":             "False",
					"reason":             "ClusterNotReachable",
					"message":            "cluster is not reachable",
					"lastTransitionTime": "2026-12-17T08:00:00Z",
				},
			},
		},
	}}

	info := parseCluster(item)
	if info.Ready != "False" || info.ReadyReason != "ClusterNotReachable" {
		t.Fatalf("ready = %q/%q, want False/ClusterNotReachable", info.Ready, info.ReadyReason)
	}
	if info.TotalNodes != 5 || info.ReadyNodes != 4 {
		t.Fatalf("nodes = %d/%d, want 4/5", info.ReadyNodes, info.TotalNodes)
	}
	if info.SyncMode != "Push" || info.KubernetesVersion != "v1.31.2" {
		t.Fatalf("syncMode/version = %q/%q", info.SyncMode, info.KubernetesVersion)
	}
	if len(info.Taints) != 1 || info.Taints[0].Effect != "NoSchedule" {
		t.Fatalf("taints = %+v", info.Taints)
	}
	if info.LastTransitionTime != "2026-12-17T08:00:00Z" {
		t.Fatalf("lastTransitionTime = %q", info.LastTransitionTime)
	}
}

func TestParseBindingStates(t *testing.T) {
	base := func(conditions []interface{}, aggregated []interface{}) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]interface{}{
			"metadata": map[string]interface{}{"namespace": "default", "name": "web-deployment"},
			"spec": map[string]interface{}{
				"resource": map[string]interface{}{
					"apiVersion": "apps/v1",
					"kind":       "Deployment",
					"name":       "web",
					"namespace":  "default",
				},
				"clusters": []interface{}{
					map[string]interface{}{"name": "member1"},
					map[string]interface{}{"name": "member2"},
				},
			},
			"status": map[string]interface{}{
				"conditions":       conditions,
				"aggregatedStatus": aggregated,
			},
		}}
	}

	failed := parseBinding(base(
		[]interface{}{
			map[string]interface{}{"type": "Scheduled", "status": "True", "reason": "Scheduled"},
			map[string]interface{}{"type": "FullyApplied", "status": "False", "reason": "ApplyFailed", "message": "boom"},
		},
		[]interface{}{
			map[string]interface{}{"clusterName": "member1", "applied": true},
			map[string]interface{}{"clusterName": "member2", "applied": false, "appliedMessage": "boom"},
		},
	), "ResourceBinding")
	if failed.State != "Failed" || !failed.Scheduled || failed.FullyApplied {
		t.Fatalf("state = %q scheduled=%v fullyApplied=%v", failed.State, failed.Scheduled, failed.FullyApplied)
	}
	if len(failed.Clusters) != 2 || !failed.Clusters[0].Applied || failed.Clusters[1].Applied {
		t.Fatalf("clusters = %+v", failed.Clusters)
	}
	if failed.StateMessage != "boom" || failed.ResourceKind != "Deployment" || failed.ResourceName != "web" {
		t.Fatalf("binding = %+v", failed)
	}

	pending := parseBinding(base(
		[]interface{}{
			map[string]interface{}{"type": "Scheduled", "status": "False", "reason": "FailedScheduling", "message": "no cluster matches"},
		},
		nil,
	), "ResourceBinding")
	if pending.State != "Pending" || pending.Scheduled || pending.StateMessage != "no cluster matches" {
		t.Fatalf("pending = %+v", pending)
	}

	applied := parseBinding(base(
		nil,
		[]interface{}{
			map[string]interface{}{"clusterName": "member1", "applied": true},
			map[string]interface{}{"clusterName": "member2", "applied": true},
		},
	), "ClusterResourceBinding")
	if applied.State != "Applied" || !applied.FullyApplied {
		t.Fatalf("applied = %+v", applied)
	}
}

func TestParseWork(t *testing.T) {
	item := &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"namespace": "karmada-es-member1",
			"name":      "web-687d9c",
			"labels": map[string]interface{}{
				"resourcebinding.karmada.io/name":      "web-deployment",
				"resourcebinding.karmada.io/namespace": "default",
			},
		},
		"spec": map[string]interface{}{
			"manifests": []interface{}{
				map[string]interface{}{"apiVersion": "apps/v1", "kind": "Deployment"},
				map[string]interface{}{"apiVersion": "v1", "kind": "Service"},
			},
		},
		"status": map[string]interface{}{
			"conditions": []interface{}{
				map[string]interface{}{"type": "Applied", "status": "True"},
				map[string]interface{}{"type": "Available", "status": "False", "reason": "ManifestsNotAvailable", "message": "deployment not ready"},
			},
		},
	}}

	work := parseWork(item)
	if work.Manifests != 2 || !work.Applied || work.Available {
		t.Fatalf("work = %+v", work)
	}
	if work.BindingName != "web-deployment" || work.BindingNamespace != "default" {
		t.Fatalf("binding labels = %q/%q", work.BindingName, work.BindingNamespace)
	}
	if work.Message != "deployment not ready" {
		t.Fatalf("message = %q", work.Message)
	}
}

func TestCollectWithoutClient(t *testing.T) {
	report := Collect(context.Background(), nil)
	if report.Available || len(report.Notes) == 0 {
		t.Fatalf("report = %+v", report)
	}
}
