package discobox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// Exchange is one request the proxy recorded.
type Exchange struct {
	ID        string    `json:"id"`
	SandboxID string    `json:"sandboxId"`
	CreatedAt LooseTime `json:"createdAt"`
	Status    int       `json:"status"`
	URL       string    `json:"url"`
	Blocked   bool      `json:"blocked"`
}

// AuditQuery narrows `discobox admin audit http`.
type AuditQuery struct {
	Host  string
	Box   string
	Since string
	Limit int
}

// AuditHTTP lists recorded exchanges, newest first.
func (c *Client) AuditHTTP(ctx context.Context, q AuditQuery) ([]Exchange, error) {
	args := []string{"admin", "audit", "http"}
	if q.Box != "" {
		args = append(args, "--discobox", q.Box)
	}
	if q.Host != "" {
		args = append(args, "--host", q.Host)
	}
	if q.Limit > 0 {
		args = append(args, "--limit", strconv.Itoa(q.Limit))
	}
	if q.Since != "" {
		args = append(args, "--since", q.Since)
	}
	args = append(args, "-o", "json")
	out, err := c.R.Run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Exchanges []Exchange `json:"exchanges"`
	}
	if len(bytes.TrimSpace(out)) > 0 {
		if err := json.Unmarshal(out, &doc); err != nil {
			return nil, fmt.Errorf("discobox admin audit http: %w", err)
		}
	}
	return doc.Exchanges, nil
}

// AuditRecord is one exchange in full; only its response headers are read.
type AuditRecord struct {
	ResponseHeaders map[string]json.RawMessage `json:"responseHeaders"`
}

// Header is a response header's first value, matched case-insensitively.
func (r *AuditRecord) Header(name string) (string, bool) {
	for k, v := range r.ResponseHeaders {
		if !equalFold(k, name) {
			continue
		}
		var list []string
		if json.Unmarshal(v, &list) == nil {
			if len(list) == 0 {
				return "", false
			}
			return list[0], true
		}
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s, true
		}
	}
	return "", false
}

func equalFold(a, b string) bool { return len(a) == len(b) && bytes.EqualFold([]byte(a), []byte(b)) }

// AuditGet reads one exchange.
func (c *Client) AuditGet(ctx context.Context, box, id string) (*AuditRecord, error) {
	out, err := c.R.Run(ctx, "admin", "audit", "get", box, id, "-o", "json")
	if err != nil {
		return nil, err
	}
	var r AuditRecord
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("discobox admin audit get: %w", err)
	}
	return &r, nil
}

// AuditBody is an exchange's response body, as text. A failure yields what was
// printed, as scripts/claude-usage reads it (check=False).
func (c *Client) AuditBody(ctx context.Context, box, id string) string {
	out, _ := c.R.Run(ctx, "admin", "audit", "http", "--discobox", box, "--body", id)
	return string(out)
}
