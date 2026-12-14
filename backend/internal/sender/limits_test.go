package sender

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/internal/model"
)

type blockedSend struct{ ctx context.Context }

func (s blockedSend) Send(*v1.Batch) error { <-s.ctx.Done(); return s.ctx.Err() }

func TestSendDeadlineCancelsBlockedStream(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := sendWithDeadline(blockedSend{ctx}, &v1.Batch{}, cancel, 10*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() == nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBoundedCredentialRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := readBoundedFile(path, 4); err != nil || string(b) != "1234" {
		t.Fatalf("valid read: %q %v", b, err)
	}
	if _, err := readBoundedFile(path, 3); err == nil {
		t.Fatal("oversized file accepted")
	}
	if _, err := readBoundedFile(filepath.Dir(path), 100); err == nil {
		t.Fatal("directory accepted")
	}
}

func TestSenderRejectsOversizedFlowAndCounterOverflow(t *testing.T) {
	s, _ := newTestSender(t, "127.0.0.1:443", 4, time.Second)
	s.Add(model.Flow{SrcIP: strings.Repeat("x", maxIPBytes+1)})
	f := model.Flow{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", Protocol: "TCP", Direction: "egress", Bytes: math.MaxUint64}
	s.Add(f)
	f.Bytes = 1
	s.Add(f)
	b := s.buildBatch()
	if len(b.Flows) != 1 || b.Flows[0].Bytes != math.MaxUint64 || b.Flows[0].ObservedUnixNano <= 0 || b.Lost != 2 {
		t.Fatalf("unexpected batch: %+v", b)
	}
	s.running.Store(true)
	if err := s.Run(context.Background()); err == nil {
		t.Fatal("concurrent Run accepted")
	}
}
