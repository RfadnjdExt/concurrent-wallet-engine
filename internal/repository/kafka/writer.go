package kafka

import (
	"context"
	"strconv"
	"time"

	kafkago "github.com/segmentio/kafka-go"

	"github.com/RfadnjdExt/concurrent-wallet-engine/internal/domain"
)

type Publisher struct {
	writer *kafkago.Writer
}

func NewPublisher(brokers []string, topic string) *Publisher {
	return &Publisher{writer: &kafkago.Writer{
		Addr:         kafkago.TCP(brokers...),
		Topic:        topic,
		Balancer:     &kafkago.Hash{},
		RequiredAcks: kafkago.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
		WriteTimeout: 5 * time.Second,
		MaxAttempts:  3,
	}}
}

func (p *Publisher) Publish(ctx context.Context, events []domain.OutboxEvent) error {
	messages := make([]kafkago.Message, len(events))
	for i, e := range events {
		messages[i] = kafkago.Message{
			Key:   []byte(e.TransactionID.String()),
			Value: e.Payload,
			Headers: []kafkago.Header{
				{Key: "event_type", Value: []byte(e.EventType)},
				{Key: "event_id", Value: []byte(strconv.FormatInt(e.ID, 10))},
			},
		}
	}
	return p.writer.WriteMessages(ctx, messages...)
}

func (p *Publisher) Close() error {
	return p.writer.Close()
}
