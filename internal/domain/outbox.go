package domain

import "github.com/google/uuid"

type OutboxEvent struct {
	ID            int64
	TransactionID uuid.UUID
	EventType     string
	Payload       []byte
}
