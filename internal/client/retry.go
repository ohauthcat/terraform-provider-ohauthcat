// Copyright (c) GENERIC TECHNOLOGIES PRIVATE LIMITED
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// maxAttempts bounds the tries of one call. Terraform runs ten calls at
	// once, so a small plan's rate limit is met on every larger apply.
	maxAttempts = 8
	// maxRetryWait is the longest single wait. A server that asks for more
	// (a spent daily quota) gets no further attempt.
	maxRetryWait = 30 * time.Second
)

// keyedCreates are the POST routes that honor Idempotency-Key, so that a
// repeated request cannot create a second object.
var keyedCreates = regexp.MustCompile(`^/v1/(organizations|organizations/[^/]+/(domains|api_keys)|connections|directories|webhook_endpoints|custom_domains|authorization/permissions|authorization/roles|feature_flags|m2m_clients|ssf_streams|trusted_issuers)$`)

// repeatable reports whether an attempt that ended in status (0: no answer)
// may be sent again. A 429 was refused before any work; every other failure
// may have happened after it.
func repeatable(method, path string, status int, err error) bool {
	if status == http.StatusTooManyRequests {
		return true
	}
	if status == 0 && !transient(err) {
		return false
	}
	switch status {
	case 0, http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, 520, 522, 524:
		return method != http.MethodPost || keyedCreates.MatchString(path) || status == 0 && notSent(err)
	}
	return false
}

// transient reports a network failure, as opposed to a canceled run.
func transient(err error) bool {
	return err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// notSent reports a failure to connect: the request never left.
func notSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// retryWait is the pause before the attempt after attempt (from 1), and
// whether to make it at all.
func retryWait(header string, attempt int) (time.Duration, bool) {
	if attempt >= maxAttempts {
		return 0, false
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds >= 0 {
		asked := time.Duration(seconds) * time.Second
		// Calls that were refused together must not come back together.
		return asked + jitter(500*time.Millisecond), asked <= maxRetryWait
	}
	limit := min(300*time.Millisecond<<(attempt-1), 8*time.Second)
	return limit/2 + jitter(limit/2), true
}

func jitter(most time.Duration) time.Duration {
	return time.Duration(rand.Int64N(int64(most))) //nolint:gosec // spreads retries out, not a secret
}

func (c *Client) pause(ctx context.Context, d time.Duration) error {
	if c.sleep != nil {
		return c.sleep(ctx, d)
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
