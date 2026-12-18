package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/monoid52/vyshmarket-go/internal/api"
	"golang.org/x/time/rate"
)

func proxy(service string) http.Handler {
	target := &url.URL{Scheme: "http", Host: service + ":8080"}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 7 * time.Second
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("%s: %v", service, err)
			api.JSON(w, 503, map[string]string{"error": "Сервис " + service + " временно недоступен"})
		},
	}
}

func routes() *http.ServeMux {
	mux := http.NewServeMux()
	limit := rate.NewLimiter(1, 180)
	for path, name := range map[string]string{"/orders": "orders", "/accounts": "payments"} {
		handler := proxy(name)
		if os.Getenv("PUBLIC_DEMO") == "1" {
			handler = limitWrites(handler, limit)
		}
		mux.Handle(path, handler)
		mux.Handle(path+"/", handler)
	}
	mux.Handle("/", http.FileServer(http.Dir("/web")))
	return mux
}

func limitWrites(next http.Handler, limit *rate.Limiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !limit.Allow() {
			w.Header().Set("Retry-After", "1")
			api.JSON(w, 429, map[string]string{"error": "Слишком много запросов к демо. Повторите позже"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	api.Listen(routes())
}
