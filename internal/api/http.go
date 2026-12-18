package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"time"
)

var UserID = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)
var OrderID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const MaxAmount = 1_000_000_000 // kopecks per operation

type problem struct {
	status int
	text   string
}

func (p *problem) Error() string { return p.text }

func Fail(status int, text string) error {
	return &problem{status, text}
}

func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("write response: %v", err)
	}
}

func Decode(r *http.Request, dest any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(dest) != nil || dec.Decode(new(any)) != io.EOF {
		return Fail(400, "Проверьте JSON и типы полей")
	}
	return nil
}

type Handler func(r *http.Request, user string) (any, error)

func Handle(mux *http.ServeMux, pattern string, success int, handler Handler) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		user := r.Header.Get("X-User-ID")
		if len(r.Header.Values("X-User-ID")) != 1 || !UserID.MatchString(user) {
			JSON(w, 400, map[string]string{"error": "Укажите X-User-ID: 1–64 знака (a-z, A-Z, 0-9, точка, дефис, подчёркивание)"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		body, err := handler(r.WithContext(ctx), user)
		if err == nil {
			JSON(w, success, body)
			return
		}
		var p *problem
		if !errors.As(err, &p) {
			log.Printf("%s: %v", pattern, err)
			p = &problem{503, "Не удалось выполнить операцию. Проверьте текущее состояние счёта или заказа"}
		}
		JSON(w, p.status, map[string]string{"error": p.text})
	})
}

func Listen(mux *http.ServeMux) {
	server := &http.Server{
		Addr: ":8080", Handler: mux, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 8 * time.Second, WriteTimeout: 12 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	log.Fatal(server.ListenAndServe())
}
