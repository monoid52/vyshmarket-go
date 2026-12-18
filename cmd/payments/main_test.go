package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/monoid52/vyshmarket-go/internal/bus"
)

func TestRejectMalformedPayment(t *testing.T) {
	for _, body := range []string{
		`{}`, `{"user_id":"test","order_id":"invalid","amount":1}`,
		`{"user_id":"test","order_id":"00000000-0000-0000-0000-000000000001","amount":-1}`,
	} {
		if err := (service{}).pay(t.Context(), "a", []byte(body)); !errors.Is(err, bus.ErrInvalid) {
			t.Fatalf("%s: %v", body, err)
		}
	}
}

// Use real PostgreSQL transactions and a fresh schema, without a live broker.
func TestConcurrentPayments(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run the PostgreSQL tests")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(context.Background())
	name := pgx.Identifier{"test_" + rand.Text()}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(context.Background(), "DROP SCHEMA "+name+" CASCADE")
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	cfg.MaxConns = 12
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db}
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	check := func(balance, inbox, payments, outbox int) {
		t.Helper()
		var got [4]int
		err := db.QueryRow(ctx, `SELECT balance, (SELECT count(*) FROM inbox),
			(SELECT count(*) FROM payments), (SELECT count(*) FROM outbox)
			FROM accounts WHERE user_id='test'`).Scan(&got[0], &got[1], &got[2], &got[3])
		if err != nil || got != [4]int{balance, inbox, payments, outbox} {
			t.Fatalf("balance/inbox/payments/outbox: %v, %v", got, err)
		}
	}
	request := func(n int) []byte {
		body, _ := json.Marshal(bus.Request{
			UserID: "test", Amount: 100, OrderID: fmt.Sprintf("00000000-0000-0000-0000-%012d", n),
		})
		return body
	}
	race := func(f func(int) error) {
		t.Helper()
		errs := make(chan error, 100)
		for i := range 100 {
			go func() { errs <- f(i) }()
		}
		for range 100 {
			if err := <-errs; err != nil {
				t.Error(err)
			}
		}
	}
	exec(bus.OutboxSchema + schema)
	exec("INSERT INTO accounts VALUES ('test', 1100)")
	exec("ALTER TABLE outbox ADD CONSTRAINT fail_publish CHECK (false)")
	if err := s.pay(ctx, "retry", request(0)); err == nil {
		t.Fatal("expected simulated outbox failure")
	}
	check(1100, 0, 0, 0)
	exec("ALTER TABLE outbox DROP CONSTRAINT fail_publish")
	race(func(i int) error { return s.pay(ctx, "retry", request(0)) })
	check(1000, 1, 1, 1)
	race(func(i int) error { return s.pay(ctx, "copy"+strconv.Itoa(i), request(0)) })
	check(1000, 101, 1, 1)
	race(func(i int) error { return s.pay(ctx, strconv.Itoa(i), request(i+1)) })
	check(0, 201, 101, 101)
	// Refused payments must not turn into charges after a later deposit.
	exec("UPDATE accounts SET balance=10000")
	race(func(i int) error { return s.pay(ctx, "late"+strconv.Itoa(i), request(i+1)) })
	check(10000, 301, 101, 101)
}
