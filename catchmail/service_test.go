package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWaitAndExtract(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/mailbox":
			if atomic.AddInt32(&calls, 1) < 3 {
				w.Write([]byte(`{"messages":[]}`))
				return
			}
			w.Write([]byte(`{"messages":[{"id":"m1","date":"2024-01-01T00:00:00+00:00"}]}`))
		case "/api/v1/message/m1":
			w.Write([]byte(`{"id":"m1","body":{"text":"","html":"<a href=\"https://www.sohobcom.ye/ar/verify-email?token=abc&amp;x=1\">go</a>"}}`))
		}
	}))
	defer srv.Close()

	c := NewClient()
	c.BaseURL = srv.URL
	c.PollInterval = 20 * time.Millisecond
	c.WaitTimeout = 2 * time.Second

	u, err := c.GetVerifyURL(context.Background(), "A@catchmail.io")
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://www.sohobcom.ye/ar/verify-email?token=abc&x=1"; u != want {
		t.Fatalf("got %q want %q", u, want)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"messages":[]}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	c.PollInterval = 20 * time.Millisecond
	c.WaitTimeout = 100 * time.Millisecond
	if _, err := c.GetVerifyURL(context.Background(), "a@catchmail.io"); !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected timeout, got %v", err)
	}
}

func TestBadRequestNotRetried(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"code":"bad","message":"x"}}`))
	}))
	defer srv.Close()
	c := NewClient()
	c.BaseURL = srv.URL
	_, err := c.GetVerifyURL(context.Background(), "a@catchmail.io")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 400 {
		t.Fatalf("expected APIError 400, got %v", err)
	}
}
