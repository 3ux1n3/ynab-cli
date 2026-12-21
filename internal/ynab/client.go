// Package ynab is a small client for the parts of the YNAB API this CLI uses.
package ynab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

const BaseURL = "https://api.ynab.com/v1"

// ErrReadOnly is returned for any edit while read-only mode is on.
var ErrReadOnly = errors.New("read-only mode is on, so nothing was changed")

// APIError is an error response from YNAB.
type APIError struct {
	Status int
	Detail string
}

func (e *APIError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "YNAB rejected the access token; run `ynab-cli auth login` with a new one"
	case http.StatusTooManyRequests:
		return "YNAB's limit of 200 requests per hour was reached; wait a while and try again"
	}
	return fmt.Sprintf("YNAB returned HTTP %d: %s", e.Status, e.Detail)
}

type Client struct {
	token    string
	baseURL  string
	agent    string
	readOnly bool
	http     *http.Client
}

func New(token, baseURL, version string, readOnly bool) *Client {
	return &Client{
		token: token, baseURL: baseURL, agent: "ynab-cli/" + version, readOnly: readOnly,
		http: &http.Client{
			Timeout: 60 * time.Second,
			// The API never redirects. Refusing keeps the token on this host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// do sends one request. Nothing is retried: repeating an edit whose response
// was lost could apply it twice.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	edit := method != http.MethodGet
	if edit && c.readOnly {
		return ErrReadOnly
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return err
	}
	if edit {
		// Without GetBody, net/http cannot silently resend the request.
		req.GetBody = nil
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.agent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return unsure(edit, fmt.Errorf("could not reach YNAB: %w", err))
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 256<<20))
	if err != nil {
		return unsure(edit, fmt.Errorf("reading YNAB's response: %w", err))
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var e struct {
			Error struct {
				Detail string `json:"detail"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) != nil || e.Error.Detail == "" {
			e.Error.Detail = http.StatusText(res.StatusCode)
		}
		apiErr := &APIError{Status: res.StatusCode, Detail: e.Error.Detail}
		return unsure(edit && res.StatusCode >= 500, apiErr)
	}
	wrapper := struct {
		Data any `json:"data"`
	}{out}
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return unsure(edit, fmt.Errorf("unexpected response from YNAB: %w", err))
	}
	return nil
}

func unsure(edit bool, err error) error {
	if edit {
		return fmt.Errorf("%w. The change may or may not have been saved. Check YNAB before trying again", err)
	}
	return err
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// path joins URL segments, refusing any that could point somewhere else.
func path(segments ...string) (string, error) {
	p := ""
	for _, s := range segments {
		if !idPattern.MatchString(s) {
			return "", fmt.Errorf("invalid id %q", s)
		}
		p += "/" + s
	}
	return p, nil
}

func (c *Client) call(ctx context.Context, method string, query url.Values, body, out any, segments ...string) error {
	p, err := path(segments...)
	if err != nil {
		return err
	}
	return c.do(ctx, method, p, query, body, out)
}

func (c *Client) Plans(ctx context.Context) ([]Plan, error) {
	var out struct{ Plans []Plan }
	err := c.call(ctx, "GET", nil, nil, &out, "plans")
	return out.Plans, err
}

func (c *Client) Accounts(ctx context.Context, plan string) ([]Account, error) {
	var out struct{ Accounts []Account }
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "accounts")
	return out.Accounts, err
}

func (c *Client) Categories(ctx context.Context, plan string) ([]CategoryGroup, error) {
	var out struct {
		Groups []CategoryGroup `json:"category_groups"`
	}
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "categories")
	return out.Groups, err
}

func (c *Client) Payees(ctx context.Context, plan string) ([]Payee, error) {
	var out struct{ Payees []Payee }
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "payees")
	return out.Payees, err
}

func (c *Client) Months(ctx context.Context, plan string) ([]Month, error) {
	var out struct{ Months []Month }
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "months")
	return out.Months, err
}

func (c *Client) Month(ctx context.Context, plan, month string) (Month, error) {
	var out struct{ Month Month }
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "months", month)
	return out.Month, err
}

func (c *Client) MonthCategory(ctx context.Context, plan, month, id string) (Category, error) {
	var out struct{ Category Category }
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "months", month, "categories", id)
	return out.Category, err
}

func (c *Client) Assign(ctx context.Context, plan, month, id string, amount int64) (Category, error) {
	var out struct{ Category Category }
	body := map[string]any{"category": map[string]any{"budgeted": amount}}
	err := c.call(ctx, "PATCH", nil, body, &out, "plans", plan, "months", month, "categories", id)
	return out.Category, err
}

// Transactions lists transactions. kind is "", "uncategorized" or "unapproved".
func (c *Client) Transactions(ctx context.Context, plan, since, until, kind string) ([]Transaction, error) {
	q := url.Values{"since_date": {since}}
	if until != "" {
		q.Set("until_date", until)
	}
	if kind != "" {
		q.Set("type", kind)
	}
	var out struct{ Transactions []Transaction }
	err := c.call(ctx, "GET", q, nil, &out, "plans", plan, "transactions")
	return out.Transactions, err
}

func (c *Client) transaction(ctx context.Context, method string, body any, segments ...string) (Transaction, error) {
	var out struct{ Transaction Transaction }
	err := c.call(ctx, method, nil, body, &out, segments...)
	return out.Transaction, err
}

func (c *Client) Transaction(ctx context.Context, plan, id string) (Transaction, error) {
	return c.transaction(ctx, "GET", nil, "plans", plan, "transactions", id)
}

func (c *Client) CreateTransaction(ctx context.Context, plan string, fields map[string]any) (Transaction, error) {
	return c.transaction(ctx, "POST", map[string]any{"transaction": fields}, "plans", plan, "transactions")
}

func (c *Client) UpdateTransaction(ctx context.Context, plan, id string, fields map[string]any) (Transaction, error) {
	return c.transaction(ctx, "PUT", map[string]any{"transaction": fields}, "plans", plan, "transactions", id)
}

func (c *Client) DeleteTransaction(ctx context.Context, plan, id string) (Transaction, error) {
	return c.transaction(ctx, "DELETE", nil, "plans", plan, "transactions", id)
}

func (c *Client) ScheduledList(ctx context.Context, plan string) ([]Scheduled, error) {
	var out struct {
		Items []Scheduled `json:"scheduled_transactions"`
	}
	err := c.call(ctx, "GET", nil, nil, &out, "plans", plan, "scheduled_transactions")
	return out.Items, err
}

func (c *Client) scheduled(ctx context.Context, method string, body any, segments ...string) (Scheduled, error) {
	var out struct {
		Item Scheduled `json:"scheduled_transaction"`
	}
	err := c.call(ctx, method, nil, body, &out, segments...)
	return out.Item, err
}

func (c *Client) Scheduled(ctx context.Context, plan, id string) (Scheduled, error) {
	return c.scheduled(ctx, "GET", nil, "plans", plan, "scheduled_transactions", id)
}

func (c *Client) CreateScheduled(ctx context.Context, plan string, fields map[string]any) (Scheduled, error) {
	return c.scheduled(ctx, "POST", map[string]any{"scheduled_transaction": fields}, "plans", plan, "scheduled_transactions")
}

func (c *Client) UpdateScheduled(ctx context.Context, plan, id string, fields map[string]any) (Scheduled, error) {
	return c.scheduled(ctx, "PUT", map[string]any{"scheduled_transaction": fields}, "plans", plan, "scheduled_transactions", id)
}

func (c *Client) DeleteScheduled(ctx context.Context, plan, id string) (Scheduled, error) {
	return c.scheduled(ctx, "DELETE", nil, "plans", plan, "scheduled_transactions", id)
}
