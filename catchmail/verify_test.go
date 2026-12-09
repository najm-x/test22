package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExtractToken(t *testing.T) {
	tok, err := ExtractToken("https://www.sohobcom.ye/ar/verify-email?token=abc%2Bdef")
	if err != nil || tok != "abc+def" {
		t.Fatalf("got %q, %v", tok, err)
	}
	if _, err := ExtractToken("https://x/y"); err != ErrTokenNotFound {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
}

func TestVerifyEmail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("client_csrf")
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if r.Method != "POST" || err != nil || c.Value != "CSRF" || b["token"] != "tok" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	code, body, err := verifyEmail(context.Background(), nil, srv.URL, "https://www.sohobcom.ye/ar/verify-email?token=tok", "CSRF")
	if err != nil || code != 200 || string(body) != `{"ok":true}` {
		t.Fatalf("got %d %s %v", code, body, err)
	}
}
