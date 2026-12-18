package bus

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

var ErrInvalid = errors.New("invalid payment event")

type Handler func(ctx context.Context, eventID string, body []byte) error

// HTTP and the database remain available while the broker is offline.
func Run(db *pgxpool.Pool, outgoing, incoming string, handler Handler) {
	for {
		if err := connect(db, outgoing, incoming, handler); err != nil {
			log.Printf("JetStream: %v", err)
		}
		time.Sleep(time.Second)
	}
}

func connect(db *pgxpool.Pool, outgoing, incoming string, handler Handler) error {
	nc, err := nats.Connect(os.Getenv("NATS_URL"), nats.NoReconnect(), nats.Timeout(3*time.Second))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ensureStream := func(subject string) (jetstream.Stream, error) {
		return js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
			Name: strings.ReplaceAll(subject, ".", "_"), Subjects: []string{subject},
			Storage: jetstream.FileStorage, Retention: jetstream.WorkQueuePolicy,
			MaxBytes: 64 << 20, Discard: jetstream.DiscardNew,
		})
	}
	if _, err := ensureStream(outgoing); err != nil {
		return err
	}
	stream, err := ensureStream(incoming)
	if err != nil {
		return err
	}
	consumer, err := stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable: "processor", AckPolicy: jetstream.AckExplicitPolicy, AckWait: 15 * time.Second,
	})
	if err != nil {
		return err
	}
	cc, err := consumer.Consume(func(m jetstream.Msg) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		id := m.Headers().Get(jetstream.MsgIDHeader)
		err := handler(ctx, id, m.Data())
		switch {
		case errors.Is(err, ErrInvalid):
			log.Printf("malformed %s: %q", incoming, id)
			err = m.Term()
		case err != nil:
			log.Printf("processing %s: %v", incoming, err)
			err = m.NakWithDelay(time.Second)
		default:
			err = m.Ack() // Only after the handler has committed.
		}
		if err != nil {
			log.Printf("ack %s: %v", incoming, err)
		}
	}, jetstream.PullMaxMessages(8))
	if err != nil {
		return err
	}
	defer cc.Stop()
	log.Printf("consuming %s, publishing %s", incoming, outgoing)
	relay(db, js, outgoing, cc.Closed())
	return nil
}
