package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/time/rate"
)

func TestRouting(t *testing.T) {
	mux := routes()
	for path, want := range map[string]string{
		"/orders": "/orders", "/orders/123": "/orders/", "/accounts/balance": "/accounts/",
		"/accounts": "/accounts", "/swagger/": "/", "/": "/",
	} {
		if _, got := mux.Handler(httptest.NewRequest("GET", path, nil)); got != want {
			t.Errorf("%s matched %q, want %q", path, got, want)
		}
	}
}

func TestDemoQuotaPermitsReads(t *testing.T) {
	h := limitWrites(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}), rate.NewLimiter(0, 1))
	for _, step := range []struct {
		method string
		status int
	}{{"POST", 200}, {"POST", 429}, {"GET", 200}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(step.method, "/orders", nil))
		if w.Code != step.status {
			t.Fatalf("%s: got %d, want %d", step.method, w.Code, step.status)
		}
	}
}
