package alertmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewClientValidation(t *testing.T) {
	if _, err := NewClient("", nil); err == nil || !strings.Contains(err.Error(), "alertmanager URL cannot be empty") {
		t.Fatalf("empty URL: err = %v, want empty-URL error", err)
	}
	if _, err := NewClient("http://exa mple.com", nil); err == nil || !strings.Contains(err.Error(), "invalid alertmanager URL") {
		t.Fatalf("malformed URL: err = %v, want invalid-URL error", err)
	}

	c, err := NewClient("http://127.0.0.1:9093///", nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if c.base != "http://127.0.0.1:9093" {
		t.Fatalf("base = %q, want trailing slashes trimmed", c.base)
	}
	if c.http.Timeout != requestTimeout {
		t.Fatalf("http.Timeout = %s, want %s", c.http.Timeout, requestTimeout)
	}
}

// roundTripperFunc adapts a function to http.RoundTripper so tests can
// observe or break the transport layer without a real network.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestNewClientUsesCustomRoundTripper(t *testing.T) {
	called := false
	rt := roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		called = true
		return nil, fmt.Errorf("transport exploded")
	})
	c, err := NewClient("http://am.example.com", rt)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := c.ListAlerts(context.Background()); err == nil || !strings.Contains(err.Error(), "transport exploded") {
		t.Fatalf("ListAlerts err = %v, want transport error to propagate", err)
	}
	if !called {
		t.Fatal("custom RoundTripper was not used")
	}
}

func TestListAlertsDecodesFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/v2/alerts" {
			t.Errorf("path = %s, want /api/v2/alerts", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{
			"labels": {"alertname": "HighGPUMemory", "namespace": "gpu-jobs", "severity": "warning"},
			"annotations": {"description": "memory pressure"},
			"startsAt": "2026-12-18T01:02:03Z",
			"endsAt": "0001-01-01T00:00:00Z",
			"generatorURL": "http://prom/graph",
			"fingerprint": "abc123",
			"status": {"state": "active", "silencedBy": ["sil-1"], "inhibitedBy": []}
		}]`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	alerts, err := c.ListAlerts(context.Background())
	if err != nil {
		t.Fatalf("ListAlerts: %v", err)
	}
	if len(alerts) != 1 {
		t.Fatalf("got %d alerts, want 1", len(alerts))
	}
	a := alerts[0]
	if a.Labels["alertname"] != "HighGPUMemory" || a.Labels["namespace"] != "gpu-jobs" {
		t.Fatalf("labels = %v", a.Labels)
	}
	if a.Annotations["description"] != "memory pressure" {
		t.Fatalf("annotations = %v", a.Annotations)
	}
	if want := time.Date(2026, 12, 18, 1, 2, 3, 0, time.UTC); !a.StartsAt.Equal(want) {
		t.Fatalf("startsAt = %s, want %s", a.StartsAt, want)
	}
	if a.Fingerprint != "abc123" || a.GeneratorURL != "http://prom/graph" {
		t.Fatalf("fingerprint/generatorURL = %q/%q", a.Fingerprint, a.GeneratorURL)
	}
	if a.Status.State != "active" || len(a.Status.SilencedBy) != 1 || a.Status.SilencedBy[0] != "sil-1" {
		t.Fatalf("status = %+v", a.Status)
	}
}

func TestListAlertsEmptyAndNullResponses(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	body = "[]"
	alerts, err := c.ListAlerts(context.Background())
	if err != nil || len(alerts) != 0 {
		t.Fatalf("empty array: alerts = %v err = %v", alerts, err)
	}

	body = "null"
	alerts, err = c.ListAlerts(context.Background())
	if err != nil || len(alerts) != 0 {
		t.Fatalf("null response: alerts = %v err = %v", alerts, err)
	}
}

func TestListSilencesDecodesFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/silences" {
			t.Errorf("path = %s, want /api/v2/silences", r.URL.Path)
		}
		_, _ = w.Write([]byte(`[{
			"id": "sil-9",
			"matchers": [{"name": "alertname", "value": "NodeDown", "isRegex": false}],
			"startsAt": "2026-12-18T00:00:00Z",
			"endsAt": "2026-12-19T00:00:00Z",
			"createdBy": "ops@example.com",
			"comment": "maintenance window",
			"status": {"state": "active"}
		}]`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	silences, err := c.ListSilences(context.Background())
	if err != nil {
		t.Fatalf("ListSilences: %v", err)
	}
	if len(silences) != 1 {
		t.Fatalf("got %d silences, want 1", len(silences))
	}
	s := silences[0]
	if s.ID != "sil-9" || s.CreatedBy != "ops@example.com" || s.Comment != "maintenance window" {
		t.Fatalf("silence = %+v", s)
	}
	if len(s.Matchers) != 1 || s.Matchers[0].Name != "alertname" || s.Matchers[0].Value != "NodeDown" || s.Matchers[0].IsRegex {
		t.Fatalf("matchers = %+v", s.Matchers)
	}
	if s.Status.State != "active" {
		t.Fatalf("status = %+v", s.Status)
	}
	if !s.EndsAt.Equal(time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("endsAt = %s", s.EndsAt)
	}
}

func TestCreateSilenceSendsPayloadAndReturnsID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/v2/silences" {
			t.Errorf("path = %s, want /api/v2/silences", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %q, want application/json", ct)
		}
		raw, _ := io.ReadAll(r.Body)
		var got SilencePayload
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("decoding request body %q: %v", raw, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if len(got.Matchers) != 1 || got.Matchers[0].Name != "node" || got.Matchers[0].Value != "gpu-.*" || !got.Matchers[0].IsRegex {
			t.Errorf("matchers = %+v", got.Matchers)
		}
		if got.CreatedBy != "tester" || got.Comment != "drain" {
			t.Errorf("createdBy/comment = %q/%q", got.CreatedBy, got.Comment)
		}
		_, _ = w.Write([]byte(`{"silenceID": "sid-77"}`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	id, err := c.CreateSilence(context.Background(), SilencePayload{
		Matchers:  []Matcher{{Name: "node", Value: "gpu-.*", IsRegex: true}},
		StartsAt:  time.Now(),
		EndsAt:    time.Now().Add(time.Hour),
		CreatedBy: "tester",
		Comment:   "drain",
	})
	if err != nil {
		t.Fatalf("CreateSilence: %v", err)
	}
	if id != "sid-77" {
		t.Fatalf("silenceID = %q, want sid-77", id)
	}
}

func TestDeleteSilenceEscapesIDAndSucceeds(t *testing.T) {
	var gotEscapedPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// EscapedPath reports the wire form; URL.Path would decode %2F back
		// into "/" and hide whether the client escaped the silence ID.
		gotEscapedPath, gotMethod = r.URL.EscapedPath(), r.Method
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := c.DeleteSilence(context.Background(), "a/b?c"); err != nil {
		t.Fatalf("DeleteSilence: %v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Fatalf("method = %s, want DELETE", gotMethod)
	}
	if want := "/api/v2/silence/a%2Fb%3Fc"; gotEscapedPath != want {
		t.Fatalf("escaped path = %s, want %s", gotEscapedPath, want)
	}
}

func TestGetStatusMapsResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/status" {
			t.Errorf("path = %s, want /api/v2/status", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{
			"versionInfo": {"version": "0.27.0"},
			"cluster": {"name": "ha-cluster", "status": "ready", "peers": [{"name": "p1"}, {"name": "p2"}, {"name": "p3"}]}
		}`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	status, err := c.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status.Version != "0.27.0" || status.ClusterName != "ha-cluster" || status.Peers != 3 {
		t.Fatalf("status = %+v", status)
	}
}

func TestBaseURLWithPrefixJoinsPathWithoutDoubleSlash(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	// A base URL that already carries a path prefix and a trailing slash must
	// still produce a single clean /am/api/v2/alerts path.
	c, err := NewClient(srv.URL+"/am/", nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if _, err := c.ListAlerts(context.Background()); err != nil {
		t.Fatalf("ListAlerts: %v", err)
	}
	if want := "/am/api/v2/alerts"; gotPath != want {
		t.Fatalf("path = %s, want %s", gotPath, want)
	}
}

func TestNon2xxResponsesSurfaceServerError(t *testing.T) {
	const status = http.StatusServiceUnavailable
	const bodyText = "alertmanager is starting up"

	assertAPIError := func(t *testing.T, err error, method, path string) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s %s: expected error, got nil", method, path)
		}
		msg := err.Error()
		if !strings.Contains(msg, fmt.Sprintf("alertmanager API %s %s", method, path)) {
			t.Errorf("%s %s: error %q missing endpoint context", method, path, msg)
		}
		if !strings.Contains(msg, bodyText) {
			t.Errorf("%s %s: error %q missing server body %q", method, path, msg, bodyText)
		}
	}

	t.Run("list alerts", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(bodyText))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		_, err := c.ListAlerts(context.Background())
		assertAPIError(t, err, http.MethodGet, "/api/v2/alerts")
	})

	t.Run("list silences", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(bodyText))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		_, err := c.ListSilences(context.Background())
		assertAPIError(t, err, http.MethodGet, "/api/v2/silences")
	})

	t.Run("create silence", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(bodyText))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		_, err := c.CreateSilence(context.Background(), SilencePayload{Matchers: []Matcher{{Name: "a", Value: "b"}}})
		assertAPIError(t, err, http.MethodPost, "/api/v2/silences")
	})

	t.Run("delete silence", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("silence not found"))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		err := c.DeleteSilence(context.Background(), "missing-id")
		if err == nil || !strings.Contains(err.Error(), "silence not found") {
			t.Fatalf("DeleteSilence err = %v, want body text surfaced", err)
		}
	})

	t.Run("get status", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(bodyText))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		_, err := c.GetStatus(context.Background())
		assertAPIError(t, err, http.MethodGet, "/api/v2/status")
	})
}

func TestInvalidJSONResponsesReturnDecodeError(t *testing.T) {
	t.Run("garbage body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("this is not json{"))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		if _, err := c.ListAlerts(context.Background()); err == nil {
			t.Fatal("expected decode error for garbage body")
		}
	})

	t.Run("type mismatch", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// peers must be an array; a number forces a decode failure.
			_, _ = w.Write([]byte(`{"versionInfo":{"version":"1"},"cluster":{"peers": 3}}`))
		}))
		defer srv.Close()
		c, _ := NewClient(srv.URL, nil)
		if _, err := c.GetStatus(context.Background()); err == nil {
			t.Fatal("expected decode error for type-mismatched body")
		}
	})
}

func TestRequestHonorsCancelledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	c, err := NewClient(srv.URL, nil)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.ListAlerts(ctx); err == nil {
		t.Fatal("expected error for cancelled context")
	}
}
