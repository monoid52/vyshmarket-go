package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monoid52/vyshmarket-go/internal/api"
	"github.com/monoid52/vyshmarket-go/internal/bus"
)

func TestInvalidOrders(t *testing.T) {
	mux := http.NewServeMux()
	api.Handle(mux, "POST /orders", 202, service{}.create)
	for _, tc := range []struct{ user, body string }{
		{"", `{"amount":1,"description":"a"}`},
		{"test", `{"amount":0,"description":"a"}`},
		{"test", `{"amount":1.2,"description":"a"}`},
		{"test", `{"amount":1,"description":"   "}`},
		{"test", `{"amount":1,"description":"a","status":"FINISHED"}`},
		{"test", `{"amount":1,"description":"a"} {}`},
	} {
		r := httptest.NewRequest("POST", "/orders", strings.NewReader(tc.body))
		r.Header.Set("X-User-ID", tc.user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatalf("%v: expected 400, got %d", tc, w.Code)
		}
	}
}

func TestInvalidResult(t *testing.T) {
	for _, body := range []string{
		`{"order_id":"00000000-0000-0000-0000-000000000001","status":"NEW"}`,
		`{"order_id":"00000000-0000-0000-0000-000000000001","status":"FINISHED","reason":"NO_ACCOUNT"}`,
		`{"order_id":"00000000-0000-0000-0000-000000000001","status":"CANCELLED"}`,
	} {
		if err := (service{}).complete(t.Context(), "id", []byte(body)); !errors.Is(err, bus.ErrInvalid) {
			t.Fatalf("%s: %v", body, err)
		}
	}
}
