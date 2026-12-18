package notifypoller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/fadewalk/kube-osprey/pkg/alertmanager"
	"github.com/fadewalk/kube-osprey/pkg/cluster"
	"github.com/fadewalk/kube-osprey/pkg/kube"
	"github.com/fadewalk/kube-osprey/pkg/model"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// setupPollerDB swaps model.DB for an isolated sqlite database holding the
// tables the poller's notification path reads.
func setupPollerDB(t *testing.T) {
	t.Helper()
	originalDB := model.DB
	db, err := gorm.Open(sqlite.Open("file:"+t.TempDir()+"/poller.db"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	if err := db.AutoMigrate(&model.NotificationChannel{}, &model.Cluster{}); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	model.DB = db
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		model.DB = originalDB
	})
}

// webhookRecorder records every JSON body the dispatcher POSTs to a local
// webhook endpoint.
type webhookRecorder struct {
	mu     sync.Mutex
	bodies []map[string]any
	server *httptest.Server
}

func newWebhookRecorder() *webhookRecorder {
	rec := &webhookRecorder{}
	rec.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec.mu.Lock()
		rec.bodies = append(rec.bodies, body)
		rec.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	return rec
}

func (rec *webhookRecorder) snapshot() []map[string]any {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]map[string]any(nil), rec.bodies...)
}

// createWebhookChannel wires an enabled channel subscribed to the given
// events so Dispatch actually delivers somewhere observable.
func createWebhookChannel(t *testing.T, events string, url string) {
	t.Helper()
	if err := model.CreateNotificationChannel(&model.NotificationChannel{
		Name: "ops", Type: "webhook", Endpoint: url, Events: events, Enabled: true,
	}); err != nil {
		t.Fatalf("creating channel: %v", err)
	}
}

// fakeAlertmanagerServer serves a mutable alert list, standing in for a real
// Alertmanager /api/v2/alerts endpoint.
type fakeAlertmanagerServer struct {
	mu     sync.Mutex
	alerts []alertmanager.Alert
	server *httptest.Server
}

func newFakeAlertmanagerServer() *fakeAlertmanagerServer {
	f := &fakeAlertmanagerServer{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		payload, err := json.Marshal(f.alerts)
		f.mu.Unlock()
		if err != nil {
			t := http.StatusInternalServerError
			w.WriteHeader(t)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	return f
}

func (f *fakeAlertmanagerServer) setAlerts(alerts ...alertmanager.Alert) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alerts = alerts
}

func (f *fakeAlertmanagerServer) close() { f.server.Close() }

func firingAlert(fingerprint, alertname string) alertmanager.Alert {
	return alertmanager.Alert{
		Labels:      map[string]string{"alertname": alertname, "namespace": "default", "severity": "warning"},
		Annotations: map[string]string{"description": alertname + " detected"},
		StartsAt:    time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC),
		Fingerprint: fingerprint,
		Status:      alertmanager.AlertStatus{State: "active"},
	}
}

func alertClientSet(t *testing.T, url string) *cluster.ClientSet {
	t.Helper()
	client, err := alertmanager.NewClient(url, nil)
	if err != nil {
		t.Fatalf("alertmanager.NewClient: %v", err)
	}
	return &cluster.ClientSet{Name: "c1", AlertClient: client}
}

func seenHasKey(t *testing.T, p *Poller, key string) bool {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.seen[key]
	return ok
}

func TestPollAlertsPrimesSilentlyThenNotifiesOnlyNewAlerts(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing", rec.server.URL)

	am := newFakeAlertmanagerServer()
	defer am.close()
	cs := alertClientSet(t, am.server.URL)
	p := New(nil)
	ctx := context.Background()

	am.setAlerts(firingAlert("fp-a", "HighGPUThrottling"), firingAlert("fp-b", "OOMKilled"))
	p.pollAlerts(ctx, "c1", cs)
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("first poll must prime silently, dispatched %d notifications", len(bodies))
	}
	if !seenHasKey(t, p, "c1/alert/fp-a") || !seenHasKey(t, p, "c1/alert/fp-b") {
		t.Fatal("priming poll must record fingerprints of firing alerts")
	}

	// Second poll with the same alerts: everything is deduplicated.
	p.pollAlerts(ctx, "c1", cs)
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("unchanged alerts must not re-notify, dispatched %d", len(bodies))
	}

	// A newly firing alert notifies, and only that one.
	am.setAlerts(firingAlert("fp-a", "HighGPUThrottling"), firingAlert("fp-b", "OOMKilled"), firingAlert("fp-c", "NodeFilesystemFull"))
	p.pollAlerts(ctx, "c1", cs)
	bodies := rec.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("new firing alert must notify exactly once, dispatched %d", len(bodies))
	}
	title, _ := bodies[0]["title"].(string)
	text, _ := bodies[0]["text"].(string)
	if !strings.Contains(title, "[c1] Alert NodeFilesystemFull is firing") {
		t.Fatalf("title = %q", title)
	}
	for _, want := range []string{"Cluster: c1", "Alert: NodeFilesystemFull", "Namespace: default", "Severity: warning", "Started: 2026-12-18T08:00:00Z", "NodeFilesystemFull detected"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}
}

func TestPollAlertsSkipsSilencedAndInactiveStates(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing", rec.server.URL)

	am := newFakeAlertmanagerServer()
	defer am.close()
	cs := alertClientSet(t, am.server.URL)
	p := New(nil)
	ctx := context.Background()

	silenced := firingAlert("fp-s", "SilencedAlert")
	silenced.Status.SilencedBy = []string{"sil-1"}
	suppressed := firingAlert("fp-i", "SuppressedAlert")
	suppressed.Status.State = "suppressed"
	am.setAlerts(silenced, suppressed)
	p.pollAlerts(ctx, "c1", cs)

	// Silenced and inactive alerts are skipped before fingerprinting, so they
	// must not enter the seen set and must never notify.
	if seenHasKey(t, p, "c1/alert/fp-s") {
		t.Error("silenced alert must not be marked seen")
	}
	if seenHasKey(t, p, "c1/alert/fp-i") {
		t.Error("inactive alert must not be marked seen")
	}

	// Once the silenced alert goes live it is brand new and must notify.
	live := firingAlert("fp-s", "SilencedAlert")
	am.setAlerts(live)
	p.pollAlerts(ctx, "c1", cs)
	bodies := rec.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("unsilenced alert must notify exactly once, dispatched %d", len(bodies))
	}
	if title, _ := bodies[0]["title"].(string); !strings.Contains(title, "Alert SilencedAlert is firing") {
		t.Fatalf("title = %q", title)
	}
}

func TestPollAlertsRefiresAfterResolutionAndTTLExpiry(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing", rec.server.URL)

	am := newFakeAlertmanagerServer()
	defer am.close()
	cs := alertClientSet(t, am.server.URL)
	p := New(nil)
	ctx := context.Background()

	am.setAlerts(firingAlert("fp-a", "AlertA"), firingAlert("fp-b", "AlertB"))
	p.pollAlerts(ctx, "c1", cs) // prime

	// AlertB resolves: it disappears from Alertmanager but stays in seen.
	am.setAlerts(firingAlert("fp-a", "AlertA"))
	p.pollAlerts(ctx, "c1", cs)
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("no notification expected while AlertB is resolved, dispatched %d", len(bodies))
	}
	if !seenHasKey(t, p, "c1/alert/fp-b") {
		t.Fatal("resolved alert stays in seen until the TTL prunes it")
	}

	// Simulate the 24h seen TTL expiring for AlertB.
	p.mu.Lock()
	p.seen["c1/alert/fp-b"] = time.Now().Add(-seenTTL - time.Minute)
	p.mu.Unlock()
	p.forgetStale()
	if seenHasKey(t, p, "c1/alert/fp-b") {
		t.Fatal("forgetStale must prune fingerprints older than the TTL")
	}

	// AlertB fires again: it is unknown now and must re-notify.
	am.setAlerts(firingAlert("fp-a", "AlertA"), firingAlert("fp-b", "AlertB"))
	p.pollAlerts(ctx, "c1", cs)
	bodies := rec.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("re-fired alert must notify exactly once, dispatched %d", len(bodies))
	}
	if title, _ := bodies[0]["title"].(string); !strings.Contains(title, "Alert AlertB is firing") {
		t.Fatalf("title = %q", title)
	}
}

func TestPollAlertsWithoutAlertClientIsNoop(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing", rec.server.URL)

	p := New(nil)
	// No AlertClient configured for the cluster: nothing may panic or dispatch.
	p.pollAlerts(context.Background(), "c1", &cluster.ClientSet{Name: "c1"})
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("dispatched %d notifications without an alert client", len(bodies))
	}
}

func TestPollAlertsAlertManagerErrorDoesNotDispatchOrMarkSeen(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing", rec.server.URL)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	p := New(nil)
	p.pollAlerts(context.Background(), "c1", alertClientSet(t, srv.URL))
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("failed alertmanager list must not dispatch, dispatched %d", len(bodies))
	}
	if seenHasKey(t, p, "primed:alerts:c1") {
		t.Fatal("failed poll must not prime the source, otherwise the next poll would stay silent forever")
	}
}

func TestAlertFingerprintDeterministicWithoutFingerprintLabel(t *testing.T) {
	if got := alertFingerprint("c1", firingAlert("fp-explicit", "A")); got != "c1/alert/fp-explicit" {
		t.Fatalf("explicit fingerprint: got %q", got)
	}

	// Same labels inserted in different order must hash identically.
	first := alertmanager.Alert{Labels: map[string]string{"alertname": "A", "namespace": "ns", "severity": "critical"}}
	second := alertmanager.Alert{Labels: map[string]string{"severity": "critical", "namespace": "ns", "alertname": "A"}}
	fp1, fp2 := alertFingerprint("c1", first), alertFingerprint("c1", second)
	if fp1 != fp2 {
		t.Fatalf("label order changed the fingerprint: %q vs %q", fp1, fp2)
	}
	if !strings.HasPrefix(fp1, "c1/alert/") {
		t.Fatalf("fingerprint %q must keep the cluster-scoped prefix", fp1)
	}

	// Different label values, annotations, and clusters must diverge.
	changedValue := alertmanager.Alert{Labels: map[string]string{"alertname": "B", "namespace": "ns", "severity": "critical"}}
	if alertFingerprint("c1", changedValue) == fp1 {
		t.Fatal("different label values must produce different fingerprints")
	}
	onlyAnnotations := alertmanager.Alert{Labels: map[string]string{"alertname": "A", "namespace": "ns", "severity": "critical"}, Annotations: map[string]string{"description": "x"}}
	if alertFingerprint("c1", onlyAnnotations) != fp1 {
		t.Fatal("annotations must not influence the fallback fingerprint")
	}
	if alertFingerprint("c2", first) == fp1 {
		t.Fatal("different clusters must produce different fingerprints")
	}

	// Repeated calls are stable.
	if again := alertFingerprint("c1", first); again != fp1 {
		t.Fatalf("unstable fingerprint: %q vs %q", again, fp1)
	}
}

func TestEventFingerprintUsesUIDThenFallsBackToHash(t *testing.T) {
	withUID := &corev1.Event{ObjectMeta: metav1.ObjectMeta{UID: types.UID("evt-42")}}
	if got := eventFingerprint("c1", withUID); got != "c1/event/evt-42" {
		t.Fatalf("uid fingerprint = %q", got)
	}

	base := func() *corev1.Event {
		return &corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Namespace: "ns", Name: "e"},
			InvolvedObject: corev1.ObjectReference{Namespace: "ns", Name: "pod-a"},
			Message:        "back-off",
		}
	}
	fp1 := eventFingerprint("c1", base())
	if fp1 != eventFingerprint("c1", base()) {
		t.Fatal("fallback fingerprint must be deterministic")
	}
	if !strings.HasPrefix(fp1, "c1/event/") {
		t.Fatalf("fingerprint %q must keep the cluster-scoped prefix", fp1)
	}
	changed := base()
	changed.Message = "different message"
	if eventFingerprint("c1", changed) == fp1 {
		t.Fatal("different messages must produce different fallback fingerprints")
	}
	otherCluster := base()
	if eventFingerprint("c2", otherCluster) == fp1 {
		t.Fatal("different clusters must produce different fallback fingerprints")
	}
}

func TestAlertTextFormattingAndClip(t *testing.T) {
	alert := firingAlert("fp-x", "Watchdog")
	alert.Labels["namespace"] = ""
	alert.Labels["severity"] = ""
	alert.Annotations = map[string]string{"summary": "summary used when description missing"}
	text := alertText("c1", alert)
	if strings.Contains(text, "Namespace:") || strings.Contains(text, "Severity:") {
		t.Fatalf("empty labels must be omitted:\n%s", text)
	}
	if !strings.Contains(text, "Alert: Watchdog") || !strings.Contains(text, "summary used when description missing") {
		t.Fatalf("text missing expected fields:\n%s", text)
	}

	clipped := clip("  padded  ")
	if clipped != "padded" {
		t.Fatalf("clip must trim surrounding whitespace, got %q", clipped)
	}
	if got := clip(strings.Repeat("x", maxText+50)); len(got) != maxText {
		t.Fatalf("clip must cap at %d chars, got %d", maxText, len(got))
	}
}

// eventListServer builds a fake k8s clientset whose event list is served by a
// reactor that mimics the API server's type=Warning field selector, which the
// client-go fake tracker does not apply itself.
func eventListServer(events func() []corev1.Event) (*k8sfake.Clientset, func() []string) {
	var mu sync.Mutex
	var selectors []string
	clientset := k8sfake.NewSimpleClientset()
	clientset.PrependReactor("list", "events", func(action k8stesting.Action) (bool, runtime.Object, error) {
		listAction := action.(k8stesting.ListActionImpl)
		mu.Lock()
		selectors = append(selectors, listAction.ListRestrictions.Fields.String())
		mu.Unlock()
		var warnings []corev1.Event
		for _, event := range events() {
			if event.Type == corev1.EventTypeWarning {
				warnings = append(warnings, event)
			}
		}
		return true, &corev1.EventList{Items: warnings}, nil
	})
	return clientset, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), selectors...)
	}
}

func warningEvent(uid, name, message string, count int32, last time.Time) corev1.Event {
	event := corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Name: name, Namespace: "ns", UID: types.UID(uid)},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Namespace: "ns", Name: "pod-a"},
		Reason:         "FailedScheduling",
		Message:        message,
		Type:           corev1.EventTypeWarning,
		Count:          count,
	}
	if !last.IsZero() {
		event.LastTimestamp = metav1.NewTime(last)
	}
	return event
}

func TestPollEventsPrimesDedupsAndDispatches(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "event_warning", rec.server.URL)

	recent := warningEvent("evt-1", "e1", "0/3 nodes are available", 3, time.Now().Add(-time.Minute))
	stale := warningEvent("evt-2", "e2", "too old to matter", 1, time.Now().Add(-eventWindow-time.Hour))
	freshNew := warningEvent("evt-3", "e3", "newly seen warning", 5, time.Now().Add(-30*time.Second))

	var current []corev1.Event
	clientset, recordedSelectors := eventListServer(func() []corev1.Event { return current })
	cs := &cluster.ClientSet{Name: "c1", K8sClient: &kube.K8sClient{ClientSet: clientset}}
	p := New(nil)
	ctx := context.Background()

	current = []corev1.Event{recent, stale}
	p.pollEvents(ctx, "c1", cs)
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("first poll must prime silently, dispatched %d", len(bodies))
	}
	if !seenHasKey(t, p, "c1/event/evt-1") {
		t.Fatal("recent warning must be fingerprinted during priming")
	}
	if seenHasKey(t, p, "c1/event/evt-2") {
		t.Fatal("event older than the window must be skipped before fingerprinting")
	}

	// Same events again: deduplicated, still nothing dispatched.
	p.pollEvents(ctx, "c1", cs)
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("already-seen events must not re-notify, dispatched %d", len(bodies))
	}

	// A new warning event dispatches once with the documented formatting.
	current = []corev1.Event{recent, stale, freshNew}
	p.pollEvents(ctx, "c1", cs)
	bodies := rec.snapshot()
	if len(bodies) != 1 {
		t.Fatalf("new warning event must notify exactly once, dispatched %d", len(bodies))
	}
	title, _ := bodies[0]["title"].(string)
	text, _ := bodies[0]["text"].(string)
	if !strings.Contains(title, "[c1] Warning FailedScheduling on ns/pod-a") {
		t.Fatalf("title = %q", title)
	}
	if !strings.Contains(text, "newly seen warning") {
		t.Fatalf("text missing message:\n%s", text)
	}
	if !strings.Contains(text, "occurred 5 times, most recent ") {
		t.Fatalf("multi-count event must append occurrence info:\n%s", text)
	}

	selectors := recordedSelectors()
	if len(selectors) == 0 {
		t.Fatal("no list requests were recorded")
	}
	for _, selector := range selectors {
		if selector != "type=Warning" {
			t.Fatalf("event list must request only Warning events, got selector %q", selector)
		}
	}
}

func TestPollEventsUsesFirstTimestampFallbackAndUIDLessHash(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "event_warning", rec.server.URL)

	// No UID and no LastTimestamp: the fingerprint falls back to a content
	// hash and recency is judged from FirstTimestamp.
	noUID := warningEvent("", "e-no-uid", "hashed message", 1, time.Time{})
	noUID.FirstTimestamp = metav1.NewTime(time.Now().Add(-time.Minute))
	expected := eventFingerprint("c1", &noUID)

	var current []corev1.Event
	clientset, _ := eventListServer(func() []corev1.Event { return current })
	cs := &cluster.ClientSet{Name: "c1", K8sClient: &kube.K8sClient{ClientSet: clientset}}
	p := New(nil)

	current = []corev1.Event{noUID}
	p.pollEvents(context.Background(), "c1", cs) // prime
	p.pollEvents(context.Background(), "c1", cs) // dedup
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("uid-less event must still be deduplicated, dispatched %d", len(bodies))
	}
	if !seenHasKey(t, p, expected) {
		t.Fatal("uid-less event must be tracked by its hashed fingerprint")
	}
}

func TestForgetStalePrunesOnlyExpiredEntries(t *testing.T) {
	p := New(nil)
	now := time.Now()
	p.seen = map[string]time.Time{
		"fresh":   now,
		"border":  now.Add(-seenTTL + time.Minute), // inside the TTL
		"expired": now.Add(-seenTTL - time.Hour),
	}

	p.forgetStale()
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.seen["expired"]; ok {
		t.Error("expired fingerprint must be pruned")
	}
	if _, ok := p.seen["fresh"]; !ok {
		t.Error("fresh fingerprint must be kept")
	}
	if _, ok := p.seen["border"]; !ok {
		t.Error("fingerprint inside the TTL must be kept")
	}
}

func TestPollOnceSkipsWorkWhenNobodySubscribes(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()

	// No channels at all: pollOnce must return before touching the (nil)
	// cluster manager, so a fresh install without notification channels never
	// panics or dispatches.
	p := New(nil)
	p.pollOnce(context.Background())
	if bodies := rec.snapshot(); len(bodies) != 0 {
		t.Fatalf("dispatched %d notifications without subscribers", len(bodies))
	}
}

func TestPollOnceRunsFullCycleWithSubscribersButNoClusters(t *testing.T) {
	setupPollerDB(t)
	rec := newWebhookRecorder()
	defer rec.server.Close()
	createWebhookChannel(t, "alert_firing,event_warning", rec.server.URL)

	// Subscribers exist but the cluster list is empty: the loop body never
	// dereferences the nil cluster manager, and the stale sweep still runs.
	p := New(nil)
	p.mu.Lock()
	p.seen["stale-entry"] = time.Now().Add(-seenTTL - time.Minute)
	p.mu.Unlock()

	p.pollOnce(context.Background())

	if seenHasKey(t, p, "stale-entry") {
		t.Fatal("pollOnce must run forgetStale at the end of a full poll")
	}
}
