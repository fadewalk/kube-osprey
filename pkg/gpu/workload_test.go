package gpu

import (
	"context"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func jobPod() corev1.Pod {
	return corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: "ml",
			Name:      "train-resnet-worker-0",
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "batch/v1",
				Kind:       "Job",
				Name:       "train-resnet-worker",
			}},
		},
	}
}

func TestWorkloadWalkResolvesTopLevel(t *testing.T) {
	pod := jobPod()
	index := &workloadIndex{
		owners: map[objectRef][]metav1.OwnerReference{
			{group: "batch", kind: "Job", namespace: "ml", name: "train-resnet-worker"}: {{
				APIVersion: "jobset.x-k8s.io/v1alpha2",
				Kind:       "JobSet",
				Name:       "train-resnet",
			}},
		},
		seen: map[objectRef]bool{},
	}

	got := index.walk(&pod)
	if got.Kind != "JobSet" || got.Name != "train-resnet" {
		t.Fatalf("want JobSet/train-resnet, got %s/%s", got.Kind, got.Name)
	}
	if got.Group != "jobset.x-k8s.io" {
		t.Fatalf("want group jobset.x-k8s.io, got %q", got.Group)
	}
	if len(got.Chain) != 2 || got.Chain[0] != "Job/train-resnet-worker" {
		t.Fatalf("unexpected chain %v", got.Chain)
	}
}

func TestWorkloadWalkStopsWhenParentUnknown(t *testing.T) {
	pod := jobPod()
	index := &workloadIndex{
		owners: map[objectRef][]metav1.OwnerReference{},
		seen:   map[objectRef]bool{},
	}

	got := index.walk(&pod)
	// The Job is still on the object list even when we cannot read it, so it is
	// the most specific honest answer.
	if got.Kind != "Job" || got.Name != "train-resnet-worker" {
		t.Fatalf("want Job/train-resnet-worker, got %s/%s", got.Kind, got.Name)
	}
}

func TestWorkloadWalkBarePod(t *testing.T) {
	pod := corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "ml", Name: "debug"}}
	index := &workloadIndex{owners: map[objectRef][]metav1.OwnerReference{}, seen: map[objectRef]bool{}}
	got := index.walk(&pod)
	if got.Kind != "Pod" || got.Name != "debug" {
		t.Fatalf("want Pod/debug, got %s/%s", got.Kind, got.Name)
	}
}

func TestResolveWorkloadsDegradesWithoutDynamicClient(t *testing.T) {
	pod := jobPod()
	got := resolveWorkloads(context.Background(), &cluster.ClientSet{}, []corev1.Pod{pod})
	ref, ok := got["ml/train-resnet-worker-0"]
	if !ok {
		t.Fatal("pod missing from result")
	}
	// Without a dynamic client the CRDs are unreadable, but the owner reference
	// itself still names the Job — better than showing the pod name alone.
	if ref.Kind != "Job" {
		t.Fatalf("want Job, got %s", ref.Kind)
	}
}

func TestGroupOf(t *testing.T) {
	cases := map[string]string{
		"apps/v1":                "apps",
		"v1":                     "",
		"kubeflow.org/v1":        "kubeflow.org",
		"jobset.x-k8s.io/v1beta": "jobset.x-k8s.io",
	}
	for apiVersion, want := range cases {
		if got := groupOf(apiVersion); got != want {
			t.Fatalf("groupOf(%q)=%q want %q", apiVersion, got, want)
		}
	}
}
