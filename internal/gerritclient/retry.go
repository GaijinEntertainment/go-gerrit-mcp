package gerritclient

import (
	"context"
	"net/http"
	"time"
)

const (
	// firstRetryDelay is the wait before the first retry; each later wait
	// is twice the one before it.
	firstRetryDelay = 250 * time.Millisecond
	maxRetries      = 3
)

// retryTransport sends a GET request again when the transport beneath it
// fails before Gerrit answers. A short loss of the connection then costs a
// caller a delay and not an error.
type retryTransport struct {
	next http.RoundTripper
}

// RoundTrip implements [http.RoundTripper].
func (t retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.next.RoundTrip(req)

	for attempt := range maxRetries {
		// constraint: a write that failed in the transport may have reached Gerrit, and a second send would
		// publish its comment or its vote twice
		if err == nil || req.Method != http.MethodGet || !sleep(req.Context(), firstRetryDelay<<attempt) {
			break
		}

		resp, err = t.next.RoundTrip(req)
	}

	return resp, err //nolint:wrapcheck // http.Client wraps the error of its transport itself
}

// sleep waits for d and reports true, or reports false when ctx ends first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
