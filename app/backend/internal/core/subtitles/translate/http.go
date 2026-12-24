package translate

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
)

func exchange(ctx context.Context, client *http.Client, method, endpoint string, headers http.Header, payload []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, nil, errors.New("could not construct translation request")
	}
	req.Header = headers
	resp, err := client.Do(req)
	if err != nil {
		// Transport errors can include the URL and its subtitle text.
		if ctx.Err() != nil {
			return 0, nil, nil, ctx.Err()
		}
		return 0, nil, nil, &callError{failure: Unreachable, err: errors.New("translation request failed")}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		// Only used to classify the failure, so a truncated or unreadable body is acceptable.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return resp.StatusCode, resp.Header, body, nil
	}
	const maxResponseBytes = 2 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes {
		return resp.StatusCode, nil, nil, invalidResponse("could not read bounded translation response")
	}
	return resp.StatusCode, resp.Header, body, nil
}
