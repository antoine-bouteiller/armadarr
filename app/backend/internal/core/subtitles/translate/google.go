package translate

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

var errChallenge = &callError{failure: Blocked, err: ErrLimit}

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
	translated := make([]string, len(texts))
	for i, lines := range requests {
		for lineIndex, endpoint := range lines {
			if endpoint == "" {
				continue
			}
			output, err := googleLine(ctx, client, endpoint)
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
	status, headers, body, err := exchange(ctx, client, http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return "", err
	}
	if status/100 == 3 && googleTrafficChallenge(headers.Get("Location")) {
		return "", errChallenge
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
				return "", errChallenge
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
