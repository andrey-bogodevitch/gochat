package chat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"time"
)

func newEventID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b)
}

func (s *Service) emit(ctx context.Context, kind EventType, conversationID int64, payload any, recipients []int64) {
	if s.publisher == nil {
		return
	}
	event := Event{
		ID: newEventID(), Type: kind, ConversationID: conversationID,
		Timestamp: s.now().UTC(), Payload: payload,
	}
	if err := s.publisher.Publish(ctx, event, recipients); err != nil {
		log.Printf("realtime publish %s: %v", kind, err)
	}
}
