package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/monoid52/vyshmarket-go/internal/api"
	"github.com/monoid52/vyshmarket-go/internal/bus"
)

//go:embed schema.sql
var schema string

type service struct{ db *pgxpool.Pool }

type account struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

func (s service) create(r *http.Request, user string) (any, error) {
	tag, err := s.db.Exec(r.Context(), `INSERT INTO accounts (user_id) VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING`, user)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, api.Fail(409, "Счёт уже открыт")
	}
	return account{UserID: user}, nil
}

func (s service) balance(r *http.Request, user string) (any, error) {
	a := account{UserID: user}
	err := s.db.QueryRow(r.Context(), "SELECT balance FROM accounts WHERE user_id=$1", user).Scan(&a.Balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, api.Fail(404, "Счёт не открыт")
	}
	return a, err
}

func (s service) topUp(r *http.Request, user string) (any, error) {
	var input struct {
		Amount int64 `json:"amount"`
	}
	if err := api.Decode(r, &input); err != nil {
		return nil, err
	}
	if input.Amount < 1 || input.Amount > api.MaxAmount {
		return nil, api.Fail(400, "Сумма пополнения должна быть от 1 до 1 000 000 000 копеек")
	}
	a := account{UserID: user}
	err := s.db.QueryRow(r.Context(), `UPDATE accounts SET balance=balance+$2
		WHERE user_id=$1 AND balance+$2<=1000000000000 RETURNING balance`, user, input.Amount).Scan(&a.Balance)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.balance(r, user); err != nil {
			return nil, err
		}
		return nil, api.Fail(409, "Превышен лимит баланса")
	}
	return a, err
}

// The inbox, payment decision, debit and result event commit together.
func (s service) pay(ctx context.Context, eventID string, body []byte) error {
	var req bus.Request
	if json.Unmarshal(body, &req) != nil || !api.OrderID.MatchString(req.OrderID) ||
		!api.UserID.MatchString(req.UserID) || req.Amount < 1 || req.Amount > api.MaxAmount || eventID == "" {
		return bus.ErrInvalid
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO inbox (event_id, order_id)
			VALUES ($1,$2) ON CONFLICT (event_id) DO NOTHING`, eventID, req.OrderID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// A producer can send a new event ID for the same order. Claim the
		// business key before touching the account, even for a declined order.
		tag, err = tx.Exec(ctx, `INSERT INTO payments (order_id, user_id, amount)
			VALUES ($1,$2,$3) ON CONFLICT (order_id) DO NOTHING`, req.OrderID, req.UserID, req.Amount)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}

		result := bus.Result{OrderID: req.OrderID, Status: bus.Finished}
		err = tx.QueryRow(ctx, `WITH debit AS (
			UPDATE accounts SET balance=balance-$2 WHERE user_id=$1 AND balance>=$2 RETURNING user_id
		) SELECT CASE WHEN EXISTS (SELECT FROM debit) THEN ''
			WHEN EXISTS (SELECT FROM accounts WHERE user_id=$1) THEN $3::text ELSE $4::text END`,
			req.UserID, req.Amount, bus.NoFunds, bus.NoAccount).Scan(&result.Reason)
		if err != nil {
			return err
		}
		if result.Reason != "" {
			result.Status = bus.Cancelled
			if _, err := tx.Exec(ctx, "UPDATE payments SET reason=$2 WHERE order_id=$1", req.OrderID, result.Reason); err != nil {
				return err
			}
		}
		return bus.Enqueue(ctx, tx, result)
	})
}

func main() {
	s := service{bus.OpenDB(schema)}
	go bus.Run(s.db, bus.Completed, bus.Requested, s.pay)
	mux := http.NewServeMux()
	api.Handle(mux, "POST /accounts", 201, s.create)
	api.Handle(mux, "GET /accounts/balance", 200, s.balance)
	api.Handle(mux, "POST /accounts/top-up", 200, s.topUp)
	api.Listen(mux)
}
