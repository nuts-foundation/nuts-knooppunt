package lrza

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/nuts-foundation/nuts-knooppunt/lib/logging"
)

// maxRetryAttempts is the number of retries (on top of the initial attempt) for a transient failure
// talking to the LRZA source.
const maxRetryAttempts = 5

// retryBaseDelay and retryMaxDelay bound the exponential backoff used for 5xx/network failures, and for
// 429 and 503 when the server doesn't advertise a Retry-After duration. The delays are 1s, 2s, 4s, 8s, 16s,
// capped at 30s, but each is an upper bound: the jitter (see backoffDelay) waits between half and all
// of it. retryMaxDelay is also the longest Retry-After a 429 or 503 is retried for.
const (
	retryBaseDelay = 1 * time.Second
	retryMaxDelay  = 30 * time.Second
)

// retryTransport retries requests to the LRZA source on the transient conditions the NL-GF Care
// Services spec expects a client to recover from by itself: HTTP 429 (rate limiting, honoring
// Retry-After) and HTTP 5xx or network errors (exponential backoff). Every other response - including
// 400 (malformed request), 401/403 (auth) and 404/422 - is returned to the caller on the first attempt
// unchanged, since the spec's guidance for those is to fix the request or credentials, not repeat it;
// retrying them can't succeed and would just mask the real cause.
//
// The rule is method-aware, because the registration write path shares this transport (see
// isIdempotent): a 429 means the server didn't process the request, so it is retried for every
// method, but a 5xx or network error may have come after the server applied it. Only idempotent
// methods (GET, PUT, DELETE) are retried then; a POST (a create or a transaction) is not, so a retry
// can't register a resource twice.
//
// A 429 or 503 with a Retry-After is retried after exactly that wait, never sooner: it's how long the
// server asked us to stay away (RFC 9110, section 10.2.3), so the jittered backoff, which can be shorter,
// is only used without one. A Retry-After that asks for a longer wait than maxDelay is not retried, but
// returned to the caller: waiting that long would hold a sync or an EHR request for longer than we're
// willing to, and on the registration path the EHR gets the response's status with its Retry-After (see
// upstreamError) instead.
type retryTransport struct {
	next        http.RoundTripper
	maxAttempts int           // retries on top of the initial attempt
	baseDelay   time.Duration // exponential backoff starting point
	maxDelay    time.Duration // exponential backoff cap, and the longest Retry-After that is waited for
}

func wrapRetryTransport(next http.RoundTripper) http.RoundTripper {
	return &retryTransport{
		next:        next,
		maxAttempts: maxRetryAttempts,
		baseDelay:   retryBaseDelay,
		maxDelay:    retryMaxDelay,
	}
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	newBody, err := replayableBody(req)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		attemptReq := req.Clone(req.Context())
		if newBody != nil {
			attemptReq.Body = newBody()
		}
		resp, err := t.next.RoundTrip(attemptReq)
		retryable, delay := t.classifyResponse(attempt, req.Method, resp, err)
		if !retryable || attempt >= t.maxAttempts {
			return resp, err
		}

		// On a network error there's no response to read, so status and retryAfter stay "N/A".
		status := "N/A"
		retryAfter := "N/A"
		if resp != nil {
			status = strconv.Itoa(resp.StatusCode)
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				retryAfter = ra
			}
			// resp.Body streams directly off the connection; closing it without reading to EOF first
			// leaves unread bytes on the wire, so the Transport can't safely hand that connection back
			// to the pool and opens a new one (new TCP/mTLS handshake) for the retry instead. Draining
			// it here lets the Transport reuse the existing connection.
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		slog.WarnContext(req.Context(), "Retrying LRZA request after transient failure",
			slog.String("url", req.URL.String()),
			slog.String("http status", status),
			slog.Int("attempt", attempt+1),
			slog.String("retryAfter", retryAfter),
			slog.Duration("delay", delay),
			logging.Error(err))
		if waitErr := sleep(req.Context(), delay); waitErr != nil {
			return nil, waitErr
		}
	}
}

// replayableBody returns a function yielding a fresh copy of the request body for each attempt, or
// nil if the request has no body. The FHIR client doesn't set GetBody, so without this a retried PUT
// or POST would be sent with the body the first attempt already consumed.
func replayableBody(req *http.Request) (func() io.ReadCloser, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	if req.GetBody != nil {
		return func() io.ReadCloser {
			body, err := req.GetBody()
			if err != nil {
				return io.NopCloser(&errReader{err: err})
			}
			return body
		}, nil
	}
	data, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to read request body: %w", err)
	}
	return func() io.ReadCloser { return io.NopCloser(bytes.NewReader(data)) }, nil
}

type errReader struct{ err error }

func (r *errReader) Read(_ []byte) (int, error) { return 0, r.err }

// isIdempotent reports whether a request with this method can safely be repeated after a failure
// that may have happened after the server applied it.
func isIdempotent(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

// classifyResponse decides whether a response/error is worth retrying and, if so, how long to wait
// before the next attempt. See retryTransport for why 5xx and network errors depend on the method.
func (t *retryTransport) classifyResponse(attempt int, method string, resp *http.Response, err error) (retryable bool, delay time.Duration) {
	if err != nil {
		if !isIdempotent(method) {
			return false, 0
		}
		return true, t.backoffDelay(attempt)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return t.retryAfterOrBackoff(attempt, resp)
	case resp.StatusCode == http.StatusServiceUnavailable && isIdempotent(method):
		return t.retryAfterOrBackoff(attempt, resp)
	case resp.StatusCode >= 500 && isIdempotent(method):
		return true, t.backoffDelay(attempt)
	default:
		return false, 0
	}
}

// retryAfterOrBackoff returns the wait the response's Retry-After asks for, or the backoff delay
// without one. A Retry-After longer than maxDelay is not retried (see retryTransport).
func (t *retryTransport) retryAfterOrBackoff(attempt int, resp *http.Response) (retryable bool, delay time.Duration) {
	if d, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
		if d > t.maxDelay {
			return false, 0
		}
		return true, d
	}
	return true, t.backoffDelay(attempt)
}

// backoffDelay returns the wait before retry attempt+1: exponential from baseDelay, capped at maxDelay,
// with "equal jitter" (a random delay between half and all of it). Without jitter, every Knooppunt that
// gets an error from the LRZA at the same moment would retry at the same moment too.
func (t *retryTransport) backoffDelay(attempt int) time.Duration {
	delay := t.baseDelay << attempt // 1<<attempt doublings; attempt is always small (<= maxAttempts)
	if delay <= 0 || delay > t.maxDelay {
		delay = t.maxDelay
	}
	return delay/2 + rand.N(delay/2+1)
}

// parseRetryAfter parses the Retry-After header per RFC 9110: either a non-negative number of seconds
// or an HTTP-date. ok is false when the header is absent or malformed, so the caller falls back to
// exponential backoff.
func parseRetryAfter(value string) (delay time.Duration, ok bool) {
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0, false
		}
		return time.Duration(seconds) * time.Second, true
	}
	if t, err := http.ParseTime(value); err == nil {
		if d := time.Until(t); d > 0 {
			return d, true
		}
		return 0, true
	}
	return 0, false
}

// sleep waits for delay, returning early with the context's error if it's cancelled first.
func sleep(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
