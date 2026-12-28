// Package kea is a small client for the Kea DHCPv4 control API over HTTP.
package kea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	ResultSuccess     = 0
	ResultError       = 1
	ResultUnsupported = 2
	ResultEmpty       = 3
)

var ErrNotFound = errors.New("kea: not found")

// Error is a Kea response with result 1 (error) or 2 (command not supported).
type Error struct {
	Command string
	Result  int
	Text    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("kea %s: %s (result %d)", e.Command, e.Text, e.Result)
}

func IsUnsupported(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Result == ResultUnsupported
}

type Client struct {
	url, user, pass, service string
	http                     *http.Client
}

// New creates a client. service is "" when talking to kea-dhcp4's own HTTP listener, or "dhcp4" for kea-ctrl-agent.
func New(url, user, pass, service string, timeout time.Duration) *Client {
	return &Client{url: url, user: user, pass: pass, service: service, http: &http.Client{Timeout: timeout}}
}

type response struct {
	Result    int             `json:"result"`
	Text      string          `json:"text"`
	Arguments json.RawMessage `json:"arguments"`
}

// call sends one command. Results 0 and 3 return the response; other results return *Error.
func (c *Client) call(ctx context.Context, command string, args any) (*response, error) {
	req := map[string]any{"command": command}
	if args != nil {
		req["arguments"] = args
	}
	if c.service != "" {
		req["service"] = []string{c.service}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.SetBasicAuth(c.user, c.pass)
	resp, err := c.http.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("kea %s: %w", command, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("kea %s: read response: %w", command, err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("kea %s: authentication failed (check KEA_USER and KEA_PASSWORD)", command)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("kea %s: HTTP %d: %s", command, resp.StatusCode, snippet(raw))
	}
	r, err := decodeResponse(raw)
	if err != nil {
		return nil, fmt.Errorf("kea %s: %w", command, err)
	}
	if r.Result != ResultSuccess && r.Result != ResultEmpty {
		return nil, &Error{Command: command, Result: r.Result, Text: r.Text}
	}
	return r, nil
}

// decodeResponse accepts the array form Kea's HTTP listeners send, and a single object.
func decodeResponse(raw []byte) (*response, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var arr []response
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		if len(arr) == 0 {
			return nil, errors.New("empty response")
		}
		return &arr[0], nil
	}
	var r response
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &r, nil
}

func snippet(b []byte) string {
	s := string(bytes.TrimSpace(b))
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
