// Package adguard is a small client for the AdGuard Home DNS rewrite and client APIs.
package adguard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Rewrite struct {
	Domain  string `json:"domain"`
	Answer  string `json:"answer"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type HTTPError struct {
	Op     string
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("adguard %s: HTTP %d", e.Op, e.Status)
	}
	return fmt.Sprintf("adguard %s: HTTP %d: %s", e.Op, e.Status, e.Body)
}

type Client struct {
	base, user, pass string
	http             *http.Client
}

func New(baseURL, user, pass string, timeout time.Duration) *Client {
	return &Client{base: strings.TrimRight(baseURL, "/"), user: user, pass: pass, http: &http.Client{Timeout: timeout}}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth(c.user, c.pass)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("adguard %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("adguard %s: read response: %w", path, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("adguard %s: authentication failed (check ADGUARD_USER and ADGUARD_PASSWORD)", path)
	}
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return &HTTPError{Op: path, Status: resp.StatusCode, Body: msg}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("adguard %s: decode: %w", path, err)
		}
	}
	return nil
}

func (c *Client) Status(ctx context.Context) (string, error) {
	var s struct {
		Version string `json:"version"`
	}
	if err := c.do(ctx, http.MethodGet, "/control/status", nil, &s); err != nil {
		return "", err
	}
	return s.Version, nil
}

func (c *Client) ListRewrites(ctx context.Context) ([]Rewrite, error) {
	var rws []Rewrite
	if err := c.do(ctx, http.MethodGet, "/control/rewrite/list", nil, &rws); err != nil {
		return nil, err
	}
	if rws == nil {
		rws = []Rewrite{}
	}
	return rws, nil
}

func (c *Client) AddRewrite(ctx context.Context, r Rewrite) error {
	return c.do(ctx, http.MethodPost, "/control/rewrite/add", r, nil)
}

func (c *Client) DeleteRewrite(ctx context.Context, r Rewrite) error {
	return c.do(ctx, http.MethodPost, "/control/rewrite/delete", r, nil)
}

// UpdateRewrite replaces old with new. Older AdGuard versions have no update endpoint; then it deletes old and adds new, restoring old if the add fails.
func (c *Client) UpdateRewrite(ctx context.Context, old, new Rewrite) error {
	err := c.do(ctx, http.MethodPut, "/control/rewrite/update", map[string]Rewrite{"target": old, "update": new}, nil)
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusNotFound && he.Status != http.StatusMethodNotAllowed) {
		return err
	}
	if err := c.DeleteRewrite(ctx, old); err != nil {
		return err
	}
	if err := c.AddRewrite(ctx, new); err != nil {
		if rerr := c.AddRewrite(ctx, old); rerr != nil {
			return fmt.Errorf("%w (restoring the old rewrite also failed: %v)", err, rerr)
		}
		return err
	}
	return nil
}

// PersistentClient is a client from AdGuard's Settings → Clients. Raw keeps every field AdGuard sent, so an update doesn't drop settings this app doesn't know.
type PersistentClient struct {
	Name string
	IDs  []string
	Raw  map[string]json.RawMessage
}

// NewPersistentClient returns a client that follows AdGuard's global settings.
func NewPersistentClient(name string, ids ...string) PersistentClient {
	t := json.RawMessage("true")
	return PersistentClient{Name: name, IDs: ids, Raw: map[string]json.RawMessage{
		"use_global_settings":         t,
		"use_global_blocked_services": t,
	}}
}

func (p *PersistentClient) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	var known struct {
		Name string   `json:"name"`
		IDs  []string `json:"ids"`
	}
	if err := json.Unmarshal(b, &known); err != nil {
		return err
	}
	*p = PersistentClient{Name: known.Name, IDs: known.IDs, Raw: raw}
	return nil
}

func (p PersistentClient) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(p.Raw)+2)
	for k, v := range p.Raw {
		out[k] = v
	}
	out["name"] = p.Name
	ids := p.IDs
	if ids == nil {
		ids = []string{}
	}
	out["ids"] = ids
	return json.Marshal(out)
}

func (c *Client) ListClients(ctx context.Context) ([]PersistentClient, error) {
	var resp struct {
		Clients []PersistentClient `json:"clients"`
	}
	if err := c.do(ctx, http.MethodGet, "/control/clients", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Clients == nil {
		resp.Clients = []PersistentClient{}
	}
	return resp.Clients, nil
}

func (c *Client) AddClient(ctx context.Context, p PersistentClient) error {
	return c.do(ctx, http.MethodPost, "/control/clients/add", p, nil)
}

// UpdateClient replaces the client named oldName with p.
func (c *Client) UpdateClient(ctx context.Context, oldName string, p PersistentClient) error {
	return c.do(ctx, http.MethodPost, "/control/clients/update", map[string]any{"name": oldName, "data": p}, nil)
}
