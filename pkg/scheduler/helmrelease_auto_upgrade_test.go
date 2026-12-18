package scheduler

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/model"
)

func TestRegisterHelmReleaseAutoUpgradeExecutor(t *testing.T) {
	manager := NewManager()
	registerHelmReleaseAutoUpgradeExecutor(manager, nil)

	executor, ok := manager.executors[HelmReleaseAutoUpgradeTaskType]
	if !ok {
		t.Fatalf("executor for task type %q was not registered", HelmReleaseAutoUpgradeTaskType)
	}
	if executor == nil {
		t.Fatal("registered executor must not be nil")
	}
	if _, ok := executor.(*helmReleaseAutoUpgradeExecutor); !ok {
		t.Fatalf("registered executor has type %T, want *helmReleaseAutoUpgradeExecutor", executor)
	}
}

func TestHelmReleaseAutoUpgradeTaskKeyAndName(t *testing.T) {
	if got := HelmReleaseAutoUpgradeTaskKey("monitoring", "prometheus"); got != "monitoring/prometheus" {
		t.Fatalf("task key = %q", got)
	}
	if got := HelmReleaseAutoUpgradeTaskName("monitoring", "prometheus"); got != "Helm release auto upgrade monitoring/prometheus" {
		t.Fatalf("task name = %q", got)
	}
}

func TestHelmReleaseAutoUpgradeExecutorRunValidation(t *testing.T) {
	// A zero-value ClusterManager has no clusters, which exercises the
	// GetClientSet failure without any network or kubeconfig dependency.
	executor := &helmReleaseAutoUpgradeExecutor{cm: &cluster.ClusterManager{}}

	cases := []struct {
		name    string
		task    model.ScheduledTask
		wantErr string
	}{
		{
			name:    "invalid payload JSON",
			task:    model.ScheduledTask{ClusterName: "c1", Payload: `{"namespace": `, CreatorID: 7},
			wantErr: "unexpected end of JSON input",
		},
		{
			name: "missing creator",
			task: model.ScheduledTask{
				ClusterName: "c1", CreatorID: 0,
				Payload: `{"namespace":"monitoring","resourceName":"prometheus"}`,
			},
			wantErr: "scheduled task creator is missing",
		},
		{
			name: "cluster not available",
			task: model.ScheduledTask{
				ClusterName: "c1", CreatorID: 7,
				Payload: `{"namespace":"monitoring","resourceName":"prometheus"}`,
			},
			wantErr: "no clusters available",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := executor.Run(context.Background(), tc.task)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestSaveHelmAutoUpgradePayloadPersistsJSON(t *testing.T) {
	setupSchedulerDB(t)
	task := seedTask(t, model.ScheduledTask{
		ClusterName: "c1", Type: HelmReleaseAutoUpgradeTaskType, Key: "monitoring/prometheus", Enabled: true,
		ScheduleType: model.ScheduledTaskScheduleTypeInterval, IntervalMinutes: 60, Payload: "{}",
	})

	upgradedAt := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	payload := HelmReleaseAutoUpgradePayload{
		Namespace:         "monitoring",
		ResourceType:      "helmreleases",
		ResourceName:      "prometheus",
		Source:            "repository",
		RepositoryName:    "prometheus-community",
		ChartName:         "kube-prometheus-stack",
		TimeoutMinutes:    15,
		RollbackOnFailure: true,
		LastUpgradedAt:    &upgradedAt,
	}
	if err := saveHelmAutoUpgradePayload(task.ID, payload); err != nil {
		t.Fatalf("saveHelmAutoUpgradePayload: %v", err)
	}

	saved := reloadTask(t, task.ID)
	var got HelmReleaseAutoUpgradePayload
	if err := json.Unmarshal([]byte(saved.Payload), &got); err != nil {
		t.Fatalf("saved payload is not valid JSON: %v (raw %q)", err, saved.Payload)
	}
	if got.Namespace != "monitoring" || got.ResourceName != "prometheus" || got.ChartName != "kube-prometheus-stack" {
		t.Fatalf("payload round-trip lost fields: %+v", got)
	}
	if got.TimeoutMinutes != 15 || !got.RollbackOnFailure {
		t.Fatalf("payload round-trip lost options: %+v", got)
	}
	if got.LastUpgradedAt == nil || !got.LastUpgradedAt.Equal(upgradedAt) {
		t.Fatalf("lastUpgradedAt = %v, want %s", got.LastUpgradedAt, upgradedAt)
	}
	if !strings.Contains(saved.Payload, `"lastUpgradedAt"`) {
		t.Fatalf("marshaled payload must include lastUpgradedAt, got %q", saved.Payload)
	}
}
