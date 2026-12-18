package bus

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"
)

const OutboxSchema = `
CREATE TABLE IF NOT EXISTS outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    body jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS outbox_pending ON outbox (created_at, id);
`

// Each service connects as its own role, using the PG* environment variables.
func OpenDB(schema string) *pgxpool.Pool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := pgxpool.New(ctx, "pool_max_conns=8 connect_timeout=3 sslmode=disable")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec(ctx, OutboxSchema+schema); err != nil {
		log.Fatal(err)
	}
	return db
}

func Enqueue(ctx context.Context, tx pgx.Tx, event any) error {
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO outbox (body) VALUES ($1)", body)
	return err
}

// Lock only the selected outbox row. A crash after PubAck and before commit
// means a retry with the same message ID; recipients must tolerate duplicates.
func publishOne(db *pgxpool.Pool, js jetstream.JetStream, subject string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var id string
		var body []byte
		err := tx.QueryRow(ctx, `SELECT id::text, body FROM outbox
			ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &body)
		if err != nil {
			return err
		}
		if _, err := js.Publish(ctx, subject, body, jetstream.WithMsgID(id)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM outbox WHERE id=$1", id)
		return err
	})
}

func relay(db *pgxpool.Pool, js jetstream.JetStream, subject string, closed <-chan struct{}) {
	for !js.Conn().IsClosed() {
		select {
		case <-closed:
			return
		default:
		}
		err := publishOne(db, js, subject)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			time.Sleep(250 * time.Millisecond)
		case err != nil:
			log.Printf("outbox %s: %v", subject, err)
			time.Sleep(time.Second)
		}
	}
}
