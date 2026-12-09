package tmp_mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultBaseURL      = "https://api.catchmail.io"
	DefaultWaitTimeout  = 60 * time.Second
	DefaultPollInterval = 3 * time.Second
)

var (
	ErrTimeout     = errors.New("timed out waiting for a message")
	ErrURLNotFound = errors.New("verification url not found in message")
	ErrRateLimited = errors.New("rate limit exceeded")
)

// APIError represents a non-2xx response from the API.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("catchmail api error: status=%d code=%q message=%q", e.Status, e.Code, e.Message)
}

type MessageSummary struct {
	ID      string `json:"id"`
	Mailbox string `json:"mailbox"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Date    string `json:"date"`
	Size    int    `json:"size"`
}

type mailboxResponse struct {
	Address  string           `json:"address"`
	Messages []MessageSummary `json:"messages"`
	Count    int              `json:"count"`
	Total    int              `json:"total"`
}

type Message struct {
	ID      string   `json:"id"`
	Mailbox string   `json:"mailbox"`
	From    string   `json:"from"`
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	Date    string   `json:"date"`
	Body    struct {
		Text string `json:"text"`
		HTML string `json:"html"`
	} `json:"body"`
}

type Client struct {
	BaseURL      string
	HTTPClient   *http.Client
	WaitTimeout  time.Duration // total wait, default 30s
	PollInterval time.Duration // default 3s
}

func NewClient() *Client {
	return &Client{
		BaseURL:      DefaultBaseURL,
		HTTPClient:   &http.Client{Timeout: 10 * time.Second},
		WaitTimeout:  DefaultWaitTimeout,
		PollInterval: DefaultPollInterval,
	}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return fmt.Errorf("read body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		apiErr := &APIError{Status: resp.StatusCode}
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil {
			apiErr.Code, apiErr.Message = e.Error.Code, e.Error.Message
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("%w: %v", ErrRateLimited, apiErr)
		}
		return apiErr
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *Client) listMessages(ctx context.Context, address string) ([]MessageSummary, error) {
	var r mailboxResponse
	q := url.Values{"address": {address}, "page": {"1"}, "page_size": {"50"}}
	if err := c.get(ctx, "/api/v1/mailbox", q, &r); err != nil {
		return nil, err
	}
	return r.Messages, nil
}

func (c *Client) getMessage(ctx context.Context, address, id string) (*Message, error) {
	var m Message
	q := url.Values{"mailbox": {address}}
	if err := c.get(ctx, "/api/v1/message/"+url.PathEscape(id), q, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// WaitForFirstMessage polls the mailbox every PollInterval until a message
// arrives or WaitTimeout (total) elapses, then returns the full message.
// Transient errors (network, 429, 5xx) are retried until the deadline;
// permanent ones (e.g. 400) are returned immediately.
func (c *Client) WaitForFirstMessage(ctx context.Context, address string) (*Message, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	if !strings.Contains(address, "@") {
		return nil, fmt.Errorf("invalid email address %q", address)
	}

	ctx, cancel := context.WithTimeout(ctx, c.WaitTimeout)
	defer cancel()

	ticker := time.NewTicker(c.PollInterval)
	defer ticker.Stop()

	var lastErr error
	for {
		msgs, err := c.listMessages(ctx, address)
		if err == nil && len(msgs) > 0 {
			// Oldest message = first received (list order is not guaranteed).
			first := msgs[0]
			for _, m := range msgs[1:] {
				if t1, e1 := time.Parse(time.RFC3339, m.Date); e1 == nil {
					if t0, e0 := time.Parse(time.RFC3339, first.Date); e0 == nil && t1.Before(t0) {
						first = m
					}
				}
			}
			msg, err := c.getMessage(ctx, address, first.ID)
			if err == nil {
				return msg, nil
			}
			lastErr = err
		} else if err != nil {
			lastErr = err
			if !isRetryable(err) {
				return nil, err
			}
		}

		select {
		case <-ctx.Done():
			if lastErr != nil {
				return nil, fmt.Errorf("%w (last error: %v)", ErrTimeout, lastErr)
			}
			return nil, ErrTimeout
		case <-ticker.C:
		}
	}
}

func isRetryable(err error) bool {
	if errors.Is(err, ErrRateLimited) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500
	}
	return true // network/decode errors: retry until deadline
}

var verifyURLRe = regexp.MustCompile(`https://www\.sohobcom\.ye/ar/verify-email\?token=[^\s"'<>\)\]]+`)

// ExtractVerifyURL finds the sohobcom verification URL in the message.
func ExtractVerifyURL(m *Message) (string, error) {
	for _, src := range []string{m.Body.Text, m.Body.HTML} {
		if src == "" {
			continue
		}
		src = html.UnescapeString(src) // turns &amp; into &
		if u := verifyURLRe.FindString(src); u != "" {
			return u, nil
		}
	}
	return "", ErrURLNotFound
}

// GetVerifyURL waits for the first message and returns the verification URL.
func (c *Client) GetVerifyURL(ctx context.Context, address string) (string, error) {
	msg, err := c.WaitForFirstMessage(ctx, address)
	if err != nil {
		return "", err
	}
	return ExtractVerifyURL(msg)
}

func VerifyEmail(address string) (string, error) {

	fmt.Println("Mailbox:", address, "(waiting up to 30s)")
	u, err := NewClient().GetVerifyURL(context.Background(), address)
	switch {
	case errors.Is(err, ErrTimeout):
		return "", fmt.Errorf("no message received:")

	case errors.Is(err, ErrURLNotFound):
		return "", fmt.Errorf("message received but no verify url:")
	case err != nil:
		return "", fmt.Errorf("error:")
	}
	return u, nil
}
