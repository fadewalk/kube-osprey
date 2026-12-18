package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// fakeStatusError mimics the provider SDKs' internal API error shape: an
// exported StatusCode field on a struct pointer, which errorHTTPStatus reads
// via reflection.
type fakeStatusError struct {
	StatusCode int
	Message    string
}

func (e *fakeStatusError) Error() string { return e.Message }

type fakeTimeoutError struct{}

func (fakeTimeoutError) Error() string   { return "i/o timeout" }
func (fakeTimeoutError) Timeout() bool   { return true }
func (fakeTimeoutError) Temporary() bool { return true }

type stubProvider struct {
	stream func(ctx context.Context, request providerRequest, sendEvent func(AgentEvent)) (AgentMessage, error)
}

func (p *stubProvider) Stream(ctx context.Context, request providerRequest, sendEvent func(AgentEvent)) (AgentMessage, error) {
	return p.stream(ctx, request, sendEvent)
}

func fastRetryDelays(t *testing.T) {
	t.Helper()
	original := providerRetryDelays
	providerRetryDelays = []time.Duration{2 * time.Millisecond, 4 * time.Millisecond}
	t.Cleanup(func() { providerRetryDelays = original })
}

func TestStreamWithRetryTransientErrorRetriedUntilSuccess(t *testing.T) {
	fastRetryDelays(t)
	calls := 0
	provider := &stubProvider{stream: func(_ context.Context, _ providerRequest, sendEvent func(AgentEvent)) (AgentMessage, error) {
		calls++
		if calls <= 2 {
			return AgentMessage{}, &fakeStatusError{StatusCode: 503, Message: "bad gateway"}
		}
		sendEvent(AgentEvent{Type: "message_delta", Data: MessageDeltaEvent{BlockType: contentBlockText, Content: "hi"}})
		return AgentMessage{Role: messageRoleAssistant, Content: []ContentBlock{{Type: contentBlockText, Text: "hi"}}}, nil
	}}
	agent := &Agent{provider: provider}

	var events []AgentEvent
	message, err := agent.streamWithRetry(context.Background(), providerRequest{}, func(event AgentEvent) {
		events = append(events, event)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 3 {
		t.Fatalf("provider calls = %d, want 3 (initial + 2 retries)", calls)
	}
	if messageText(message) != "hi" {
		t.Fatalf("message text = %q", messageText(message))
	}
	if len(events) != 1 || events[0].Type != "message_delta" {
		t.Fatalf("events = %+v, want a single message_delta", events)
	}
}

func TestStreamWithRetryExhaustsAfterMaxAttempts(t *testing.T) {
	fastRetryDelays(t)
	calls := 0
	gatewayErr := &fakeStatusError{StatusCode: 504, Message: "gateway timeout"}
	provider := &stubProvider{stream: func(context.Context, providerRequest, func(AgentEvent)) (AgentMessage, error) {
		calls++
		return AgentMessage{}, gatewayErr
	}}
	agent := &Agent{provider: provider}

	_, err := agent.streamWithRetry(context.Background(), providerRequest{}, func(AgentEvent) {})
	if !errors.Is(err, gatewayErr) {
		t.Fatalf("error = %v, want the original gateway error", err)
	}
	if calls != 1+len(providerRetryDelays) {
		t.Fatalf("provider calls = %d, want %d", calls, 1+len(providerRetryDelays))
	}
}

func TestStreamWithRetryNoRetryAfterStreamedDelta(t *testing.T) {
	fastRetryDelays(t)
	calls := 0
	provider := &stubProvider{stream: func(_ context.Context, _ providerRequest, sendEvent func(AgentEvent)) (AgentMessage, error) {
		calls++
		sendEvent(AgentEvent{Type: "message_delta", Data: MessageDeltaEvent{BlockType: contentBlockText, Content: "partial"}})
		return AgentMessage{}, &fakeStatusError{StatusCode: 429, Message: "rate limited"}
	}}
	agent := &Agent{provider: provider}

	_, err := agent.streamWithRetry(context.Background(), providerRequest{}, func(AgentEvent) {})
	if err == nil {
		t.Fatal("expected the transient error to surface once a delta was streamed")
	}
	if calls != 1 {
		t.Fatalf("provider calls = %d, want 1 (no retry after output)", calls)
	}
}

func TestStreamWithRetryAuthErrorNotRetried(t *testing.T) {
	fastRetryDelays(t)
	calls := 0
	authErr := &fakeStatusError{StatusCode: 401, Message: "invalid api key"}
	provider := &stubProvider{stream: func(context.Context, providerRequest, func(AgentEvent)) (AgentMessage, error) {
		calls++
		return AgentMessage{}, authErr
	}}
	agent := &Agent{provider: provider}

	_, err := agent.streamWithRetry(context.Background(), providerRequest{}, func(AgentEvent) {})
	if !errors.Is(err, authErr) {
		t.Fatalf("error = %v, want the original auth error", err)
	}
	if calls != 1 {
		t.Fatalf("provider calls = %d, want 1 (auth errors are permanent)", calls)
	}
}

func TestStreamWithRetryContextCancelAbortsBackoff(t *testing.T) {
	fastRetryDelays(t)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	provider := &stubProvider{stream: func(context.Context, providerRequest, func(AgentEvent)) (AgentMessage, error) {
		calls++
		cancel()
		return AgentMessage{}, &fakeStatusError{StatusCode: 429, Message: "rate limited"}
	}}
	agent := &Agent{provider: provider}

	_, err := agent.streamWithRetry(ctx, providerRequest{}, func(AgentEvent) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if calls != 1 {
		t.Fatalf("provider calls = %d, want 1 (backoff aborted by ctx.Done)", calls)
	}
}

func TestTransientProviderError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "429", err: &fakeStatusError{StatusCode: 429}, want: true},
		{name: "502", err: &fakeStatusError{StatusCode: 502}, want: true},
		{name: "503", err: &fakeStatusError{StatusCode: 503}, want: true},
		{name: "504", err: &fakeStatusError{StatusCode: 504}, want: true},
		{name: "400", err: &fakeStatusError{StatusCode: 400}, want: false},
		{name: "401", err: &fakeStatusError{StatusCode: 401}, want: false},
		{name: "403", err: &fakeStatusError{StatusCode: 403}, want: false},
		{name: "404", err: &fakeStatusError{StatusCode: 404}, want: false},
		{name: "wrapped 503", err: fmt.Errorf("stream failed: %w", &fakeStatusError{StatusCode: 503}), want: true},
		{name: "context canceled", err: context.Canceled, want: false},
		{name: "context deadline", err: context.DeadlineExceeded, want: false},
		{name: "net timeout", err: fakeTimeoutError{}, want: true},
		{name: "url error wrapping timeout", err: &net.OpError{Op: "read", Err: fakeTimeoutError{}}, want: true},
		{name: "connection reset", err: fmt.Errorf("read tcp: %w", &net.OpError{Op: "read", Err: &os.SyscallError{Syscall: "read", Err: syscall.ECONNRESET}}), want: true},
		{name: "eof", err: io.EOF, want: true},
		{name: "unexpected eof", err: io.ErrUnexpectedEOF, want: true},
		{name: "generic", err: errors.New("boom"), want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := transientProviderError(tc.err); got != tc.want {
				t.Fatalf("transientProviderError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestErrorHTTPStatus(t *testing.T) {
	if got := errorHTTPStatus(fmt.Errorf("outer: %w", &fakeStatusError{StatusCode: 502, Message: "x"})); got != 502 {
		t.Fatalf("status = %d, want 502", got)
	}
	if got := errorHTTPStatus(errors.New("plain")); got != 0 {
		t.Fatalf("status = %d, want 0", got)
	}
	if got := errorHTTPStatus(nil); got != 0 {
		t.Fatalf("status = %d, want 0", got)
	}
}
