package ai

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"reflect"
	"syscall"
	"time"

	"k8s.io/klog/v2"
)

// providerRetryDelays bounds and spaces the retries after a transient
// provider failure. Retries only happen before any output reached the client.
var providerRetryDelays = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond}

// transientProviderStatusCodes lists HTTP statuses worth another attempt.
// Client errors such as 400/401/403/404 are permanent and never retried.
var transientProviderStatusCodes = map[int]bool{
	429: true,
	502: true,
	503: true,
	504: true,
}

// streamWithRetry wraps provider.Stream with at most len(providerRetryDelays)
// retries on transient errors (rate limit, gateway errors, timeouts,
// connection resets). A restart is only safe while nothing was streamed to
// the client: once a delta or tool event was emitted, retrying would
// duplicate output, so the error surfaces instead. Backoff waits strictly
// respect ctx.Done().
func (a *Agent) streamWithRetry(ctx context.Context, request providerRequest, sendEvent func(AgentEvent)) (AgentMessage, error) {
	var streamed bool
	trackedSend := func(event AgentEvent) {
		switch event.Type {
		case "message_delta", "tool_call":
			streamed = true
		}
		sendEvent(event)
	}
	for attempt := 0; ; attempt++ {
		message, err := a.provider.Stream(ctx, request, trackedSend)
		if err == nil {
			return message, nil
		}
		if streamed || attempt >= len(providerRetryDelays) || !transientProviderError(err) {
			return AgentMessage{}, err
		}
		klog.V(2).Infof("AI provider transient error (attempt %d/%d), retrying in %s: %v",
			attempt+1, len(providerRetryDelays), providerRetryDelays[attempt], err)
		timer := time.NewTimer(providerRetryDelays[attempt])
		select {
		case <-ctx.Done():
			timer.Stop()
			return AgentMessage{}, ctx.Err()
		case <-timer.C:
		}
	}
}

// transientProviderError reports whether err looks like a transient provider
// failure worth retrying: HTTP 429/502/503/504, timeouts and connection
// resets. Auth and validation failures (400/401/403/404) are permanent, and
// an already-canceled context cannot succeed on another attempt either.
func transientProviderError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if status := errorHTTPStatus(err); status != 0 {
		return transientProviderStatusCodes[status]
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return transientProviderError(urlErr.Err)
	}
	return false
}

// errorHTTPStatus extracts the HTTP status code carried by provider SDK API
// errors. Both the OpenAI and Anthropic SDKs expose an exported StatusCode
// field on an internal error type, so reflection is the only portable read.
func errorHTTPStatus(err error) int {
	for err != nil {
		value := reflect.ValueOf(err)
		if value.Kind() == reflect.Pointer && !value.IsNil() && value.Elem().Kind() == reflect.Struct {
			if field := value.Elem().FieldByName("StatusCode"); field.IsValid() && field.Kind() == reflect.Int {
				if status := int(field.Int()); status != 0 {
					return status
				}
			}
		}
		err = errors.Unwrap(err)
	}
	return 0
}
