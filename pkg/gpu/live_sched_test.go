//go:build live

package gpu

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/tools/clientcmd"
)

func TestLiveScheduling(t *testing.T) {
	home, _ := os.UserHomeDir()
	cfg, err := clientcmd.BuildConfigFromFlags("", filepath.Join(home, ".kube", "config"))
	if err != nil {
		t.Fatal(err)
	}
	kc, err := kube.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cs := &cluster.ClientSet{Name: "live", K8sClient: kc, DynamicClient: dyn}
	report := collectScheduling(context.Background(), cs)
	out, _ := json.MarshalIndent(report, "", "  ")
	t.Logf("report: %s", string(out))
	if report.Kueue == nil || len(report.Kueue.ClusterQueues) == 0 {
		t.Fatal("kueue cluster queue missing")
	}
	if len(report.Kueue.Pending) == 0 {
		t.Fatal("kueue pending workload missing")
	}
	if report.Volcano == nil || len(report.Volcano.PodGroups) == 0 {
		t.Fatal("volcano pod group missing")
	}
}
