package translate

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// The endpoint serves browsers, so requests rotate between common desktop agents.
var browserAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0",
	"Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0",
}

func challenge(headers http.Header) error {
	return &callError{failure: Blocked, retryAfter: retryAfter(headers.Get("Retry-After")), err: ErrLimit}
}

func googleWeb(ctx context.Context, client *http.Client, from, to string, texts []string) ([]string, error) {
	// Check all encoded URLs before sending a request. A later oversized line
	// must not be masked by an earlier request hitting a limit.
	requests := make([][]string, len(texts))
	params := url.Values{"sl": {from}, "tl": {to}}
	for i, cue := range texts {
		lines := strings.Split(cue, "\n")
		for lineIndex, line := range lines {
			if strings.TrimSpace(line) == "" {
				lines[lineIndex] = ""
				continue
			}
			params.Set("q", line)
			endpoint := "https://translate.google.com/m?" + params.Encode()
			if len(endpoint) > 8192 {
				return nil, errOversize
			}
			lines[lineIndex] = endpoint
		}
		requests[i] = lines
	}
	delays := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
	temporary := func(failure *callError) bool {
		return errors.Is(failure, ErrLimit) || failure.status >= http.StatusInternalServerError
	}
	translated := make([]string, len(texts))
	for i, lines := range requests {
		for lineIndex, endpoint := range lines {
			if endpoint == "" {
				continue
			}
			output, err := retry(ctx, delays, temporary, func() (string, error) { return googleLine(ctx, client, endpoint) })
			if err != nil {
				return nil, err
			}
			lines[lineIndex] = output
		}
		translated[i] = strings.Join(lines, "\n")
	}
	return translated, nil
}

func googleLine(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	agent := http.Header{"User-Agent": {browserAgents[rand.IntN(len(browserAgents))]}} //nolint:gosec // Not a secret.
	status, headers, body, err := exchange(ctx, client, http.MethodGet, endpoint, agent, nil)
	if err != nil {
		return "", err
	}
	if status/100 == 3 && googleTrafficChallenge(headers.Get("Location")) {
		return "", challenge(headers)
	}
	if status/100 != 2 {
		return "", statusError(status, headers)
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", invalidResponse("invalid translation page")
	}
	var result *html.Node
	for node := range doc.Descendants() {
		for _, attr := range node.Attr {
			if node.Data == "form" && attr.Key == "id" && attr.Val == "captcha-form" {
				return "", challenge(headers)
			}
			if result != nil || node.Data != "div" || attr.Key != "class" {
				continue
			}
			for class := range strings.FieldsSeq(attr.Val) {
				if class == "t0" || class == "result-container" {
					result = node
					break
				}
			}
		}
	}
	if result == nil {
		return "", invalidResponse("translation page has no result")
	}
	var output strings.Builder
	for node := range result.Descendants() {
		if node.Type == html.TextNode {
			output.WriteString(node.Data)
		}
	}
	line := strings.TrimSpace(output.String())
	if line == "" || strings.ContainsAny(output.String(), "\r\n") {
		return "", invalidContent("invalid cue text")
	}
	return line, nil
}

func googleTrafficChallenge(location string) bool {
	parsed, err := url.Parse(location)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "www.google.com" && strings.HasPrefix(parsed.Path, "/sorry/")
}
