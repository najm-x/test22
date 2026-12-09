package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const VerifyEmailEndpoint = "https://www.sohobcom.ye/api/auth/verify-email"

var ErrTokenNotFound = errors.New("token not found in url")

// ExtractToken returns the `token` query parameter from a verification URL.
func ExtractToken(verifyURL string) (string, error) {
	u, err := url.Parse(verifyURL)
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}
	token := u.Query().Get("token")
	if token == "" {
		return "", ErrTokenNotFound
	}
	return token, nil
}

// VerifyEmail extracts the token from verifyURL and sends
// POST /api/auth/verify-email with JSON body {"token": "..."} and the
// cookie client_csrf=<csrf>. It returns the HTTP status and response body.
// A non-2xx status is returned as an error (status and body are still returned).
func VerifyEmail(ctx context.Context, httpClient *http.Client, verifyURL, csrf string) (int, []byte, error) {
	return verifyEmail(ctx, httpClient, VerifyEmailEndpoint, verifyURL, csrf)
}

func verifyEmail(ctx context.Context, httpClient *http.Client, endpoint, verifyURL, csrf string) (int, []byte, error) {
	if csrf == "" {
		return 0, nil, errors.New("client_csrf is empty")
	}
	token, err := ExtractToken(verifyURL)
	if err != nil {
		return 0, nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}

	payload, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return 0, nil, fmt.Errorf("encode body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.AddCookie(&http.Cookie{Name: "client_csrf", Value: csrf})

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, body, fmt.Errorf("verify-email failed: status %d: %s", resp.StatusCode, body)
	}
	return resp.StatusCode, body, nil
}
