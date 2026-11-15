package llm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// sseEvent is one Server-Sent Events record.
type sseEvent struct {
	Name string
	Data string
}

// readSSE parses a text/event-stream body and calls handle for every event.
// Comments, empty lines and unknown fields are ignored; multiline data is
// joined with newlines as the SSE spec requires.
func readSSE(r io.Reader, handle func(sseEvent) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var name string
	var data []string
	flush := func() error {
		if len(data) == 0 {
			name = ""
			return nil
		}
		event := sseEvent{Name: name, Data: strings.Join(data, "\n")}
		name = ""
		data = data[:0]
		return handle(event)
	}

	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				return err
			}
		case strings.HasPrefix(line, ":"):
			// Comment/keep-alive.
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			value := strings.TrimPrefix(line, "data:")
			value = strings.TrimPrefix(value, " ")
			data = append(data, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return flush()
}

// sendDelta is a helper that respects cancellation while writing to the
// consumer channel.
func sendDelta(ctx context.Context, out chan<- Delta, delta Delta) bool {
	select {
	case out <- delta:
		return true
	case <-ctx.Done():
		return false
	}
}

// statusError converts a non-2xx response into a structured error.
func statusError(provider string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	detail := strings.TrimSpace(string(body))
	// Provider error payloads are JSON; keep the message readable in the UI.
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		if payload.Error.Message != "" {
			detail = payload.Error.Message
		} else if payload.Message != "" {
			detail = payload.Message
		}
	}
	if detail == "" {
		detail = http.StatusText(resp.StatusCode)
	}
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}

	code := CodeStreamFailed
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		code = CodeAuthFailed
	case http.StatusTooManyRequests:
		code = CodeStreamFailed
	}
	return &Error{
		Code:    code,
		Message: fmt.Sprintf("%s rejected the request (HTTP %d): %s", provider, resp.StatusCode, detail),
	}
}

// newHTTPClient returns a client with sane connection and header timeouts.
// The overall request lifetime is controlled by the caller's context.
func newHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          10,
			IdleConnTimeout:       30 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
		},
	}
}

// wrapTransportError turns a request failure into a structured error.
func wrapTransportError(provider string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	return &Error{Code: CodeConnectFailed, Message: fmt.Sprintf("cannot reach %s: %v", provider, err)}
}
