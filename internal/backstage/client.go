// Package backstage is a tiny client for the catalog validate-entity endpoint.
package backstage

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

const (
	validatePath = "/api/catalog/validate-entity"
	maxBodyBytes = 1 << 20
)

// ErrUnauthorized is returned when Backstage answers 401 or 403.
var ErrUnauthorized = errors.New("backstage rejected the credentials")

// Problem is a single validation problem reported by Backstage.
type Problem struct {
	Name    string `json:"name"`
	Message string `json:"message"`
}

// Result is the outcome of validating one entity.
type Result struct {
	Valid    bool
	Problems []Problem
}

// Client calls the Backstage catalog backend.
type Client struct {
	endpoint string
	token    string
	http     *http.Client
}

// New creates a client. baseURL is the Backstage backend URL, for example
// https://backstage.example.com (a trailing slash is fine). token is optional.
func New(baseURL, token string, timeout time.Duration) *Client {
	return &Client{
		endpoint: strings.TrimRight(baseURL, "/") + validatePath,
		token:    token,
		http:     &http.Client{Timeout: timeout},
	}
}

type request struct {
	Location string `json:"location"`
	Entity   any    `json:"entity"`
}

// Validate sends the entity to Backstage. A validation failure is reported via
// Result (err == nil); err is only set for transport and unexpected-response
// problems.
func (c *Client) Validate(ctx context.Context, location string, entity any) (*Result, error) {
	body, err := json.Marshal(request{Location: location, Entity: entity})
	if err != nil {
		return nil, fmt.Errorf("encode entity as JSON: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", c.endpoint, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return &Result{Valid: true}, nil
	case resp.StatusCode == http.StatusBadRequest:
		return &Result{Problems: parseProblems(raw)}, nil
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w (HTTP %d): %s", ErrUnauthorized, resp.StatusCode, snippet(raw))
	default:
		return nil, fmt.Errorf("unexpected response HTTP %d: %s", resp.StatusCode, snippet(raw))
	}
}

// parseProblems understands both response shapes Backstage uses for a 400:
//
//	{"errors": [{"name": "...", "message": "..."}]}
//	{"error":  {"name": "...", "message": "..."}, ...}
//
// Anything else is reported as one problem containing the raw body.
func parseProblems(raw []byte) []Problem {
	var payload struct {
		Errors []Problem `json:"errors"`
		Error  *Problem  `json:"error"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil {
		if len(payload.Errors) > 0 {
			return payload.Errors
		}
		if payload.Error != nil {
			return []Problem{*payload.Error}
		}
	}
	return []Problem{{Name: "UnknownError", Message: snippet(raw)}}
}

func snippet(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return "<empty body>"
	}
	const max = 500
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}
