package ingest

import (
	"context"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestGlobalStreamAdmission(t *testing.T) {
	s := New(nil, nil)
	for i := 0; i < cap(s.streamSlots); i++ {
		s.streamSlots <- struct{}{}
	}
	if err := s.StreamFlows(eofStream{ctx: context.Background()}); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("expected capacity rejection, got %v", err)
	}
	if s.RejectedStreams() != 1 {
		t.Fatal("missing rejection accounting")
	}
	<-s.streamSlots
	if err := s.StreamFlows(eofStream{ctx: context.Background()}); err != nil {
		t.Fatal(err)
	}
	if len(s.streamSlots) != cap(s.streamSlots)-1 {
		t.Fatal("stream slot was not reclaimed")
	}
}

func TestRejectDuplicateAuthorization(t *testing.T) {
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer a", "authorization", "Bearer b"))
	if _, err := extractBearerToken(ctx); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("ambiguous header: %v", err)
	}
}

func TestCommitWaitCancellationDoesNotRecordBatch(t *testing.T) {
	calls := 0
	s := New(func(context.Context, string, string, string) error { return nil }, func(model.Agent, []model.Flow) { calls++ })
	s.commitSlot <- struct{}{}
	ctx, cancel := context.WithTimeout(metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer token")), 10*time.Millisecond)
	defer cancel()
	err := s.processBatch(ctx, validBatch(1, time.Now().UTC()), &streamIdentity{})
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls != 0 || len(s.sessions.entries) != 0 {
		t.Fatal("canceled batch was committed")
	}
	<-s.commitSlot
}
