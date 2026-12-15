package chat

import (
	"context"
	"testing"
	"time"
)

type ctxCapturePublisher struct {
	ctxErr error
}

func (p *ctxCapturePublisher) Publish(ctx context.Context, event Event, recipients []int64) error {
	p.ctxErr = ctx.Err()
	return nil
}

func TestEmitDetachesCanceledRequestContext(t *testing.T) {
	pub := &ctxCapturePublisher{}
	svc := &Service{publisher: pub, now: time.Now}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.emit(ctx, EventMessageCreated, 1, map[string]any{}, []int64{1})
	if pub.ctxErr != nil {
		t.Fatalf("publish context was canceled after commit: %v", pub.ctxErr)
	}
}
