package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/monoid52/vyshmarket-go/internal/api"
	"github.com/monoid52/vyshmarket-go/internal/bus"
)

//go:embed schema.sql
var schema string

type service struct{ db *pgxpool.Pool }

type order struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id" db:"user_id"`
	Amount      int64     `json:"amount"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Reason      string    `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

const columns = "id::text AS id, user_id, amount, description, status, reason, created_at"

func (s service) create(r *http.Request, user string) (any, error) {
	var input struct {
		Amount      int64  `json:"amount"`
		Description string `json:"description"`
	}
	if err := api.Decode(r, &input); err != nil {
		return nil, err
	}
	input.Description = strings.TrimSpace(input.Description)
	if input.Amount < 1 || input.Amount > api.MaxAmount {
		return nil, api.Fail(400, "Сумма заказа должна быть от 1 до 1 000 000 000 копеек")
	}
	if input.Description == "" || utf8.RuneCountInString(input.Description) > 200 || strings.ContainsRune(input.Description, 0) {
		return nil, api.Fail(400, "В описании должно быть от 1 до 200 символов")
	}
	ctx := r.Context()
	var o order
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `INSERT INTO orders (user_id, amount, description)
			VALUES ($1, $2, $3) RETURNING `+columns, user, input.Amount, input.Description)
		if err != nil {
			return err
		}
		o, err = pgx.CollectOneRow(rows, pgx.RowToStructByName[order])
		if err != nil {
			return err
		}
		return bus.Enqueue(ctx, tx, bus.Request{OrderID: o.ID, UserID: user, Amount: o.Amount})
	})
	return o, err
}

func (s service) get(r *http.Request, user string) (any, error) {
	id := r.PathValue("id")
	if !api.OrderID.MatchString(id) {
		return nil, api.Fail(400, "Некорректный ID заказа")
	}
	rows, err := s.db.Query(r.Context(), "SELECT "+columns+" FROM orders WHERE id=$1 AND user_id=$2", id, user)
	if err != nil {
		return nil, err
	}
	o, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[order])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, api.Fail(404, "Заказ не найден")
	}
	return o, err
}

func (s service) list(r *http.Request, user string) (any, error) {
	limit, offset := 100, 0
	q := r.URL.Query()
	if q.Has("limit") {
		limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if q.Has("offset") {
		var err error
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil {
			return nil, api.Fail(400, "Некорректный offset")
		}
	}
	if limit < 1 || limit > 200 || offset < 0 {
		return nil, api.Fail(400, "Допустимы limit от 1 до 200 и offset от 0")
	}
	rows, err := s.db.Query(r.Context(), "SELECT "+columns+` FROM orders WHERE user_id=$1
		ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3`, user, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[order])
}

func (s service) complete(ctx context.Context, _ string, body []byte) error {
	var event bus.Result
	if json.Unmarshal(body, &event) != nil || !api.OrderID.MatchString(event.OrderID) {
		return bus.ErrInvalid
	}
	ok := event.Status == bus.Finished && event.Reason == ""
	failed := event.Status == bus.Cancelled && (event.Reason == bus.NoFunds || event.Reason == bus.NoAccount)
	if !ok && !failed {
		return bus.ErrInvalid
	}
	// The conditional transition is idempotent, including late redeliveries.
	_, err := s.db.Exec(ctx, `UPDATE orders SET status=$2, reason=$3
		WHERE id=$1 AND status='NEW'`, event.OrderID, event.Status, event.Reason)
	return err
}

func main() {
	s := service{bus.OpenDB(schema)}
	go bus.Run(s.db, bus.Requested, bus.Completed, s.complete)
	mux := http.NewServeMux()
	api.Handle(mux, "POST /orders", 202, s.create)
	api.Handle(mux, "GET /orders", 200, s.list)
	api.Handle(mux, "GET /orders/{id}", 200, s.get)
	api.Listen(mux)
}
