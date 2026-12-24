package translate

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

// retry repeats send after each delay while its failure is temporary. It stops when the provider
// asks to wait longer than the next delay.
func retry[T any](ctx context.Context, delays []time.Duration, temporary func(*callError) bool, send func() (T, error)) (T, error) {
	for _, delay := range delays {
		result, err := send()
		var failure *callError
		if !errors.As(err, &failure) || !temporary(failure) || failure.retryAfter > delay {
			return result, err
		}
		if err := sleep(ctx, delay); err != nil {
			return result, err
		}
	}
	return send()
}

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

func exchange(ctx context.Context, client *http.Client, method, endpoint string, headers http.Header, payload []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, nil, errors.New("could not construct translation request")
	}
	req.Header = headers
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, transportError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		// Only used to classify the failure, so a truncated or unreadable body is acceptable.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return resp.StatusCode, resp.Header, body, nil
	}
	const maxResponseBytes = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return 0, nil, nil, transportError(ctx, err)
	}
	if len(body) > maxResponseBytes {
		return resp.StatusCode, nil, nil, invalidResponse("translation response is too large")
	}
	return resp.StatusCode, resp.Header, body, nil
}

// transportError hides the cause, which can include the URL and its subtitle text.
func transportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	message := "translation connection failed"
	var network net.Error
	if errors.As(err, &network) && network.Timeout() {
		message = "translation request timed out"
	}
	return &callError{failure: Unreachable, err: errors.New(message)}
}
