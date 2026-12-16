package sender

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/internal/model"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type testPKI struct {
	caFile     string
	serverCert tls.Certificate
}

func generateTestPKI(t *testing.T, dir string) testPKI {
	t.Helper()

	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "clusterium-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA cert: %v", err)
	}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caFile := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("write CA file: %v", err)
	}

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	srvKeyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		t.Fatalf("marshal server key: %v", err)
	}
	srvCert, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: srvKeyDER}),
	)
	if err != nil {
		t.Fatalf("load server keypair: %v", err)
	}

	return testPKI{caFile: caFile, serverCert: srvCert}
}

func newTestSender(t *testing.T, addr string, maxKeys int, interval time.Duration) (*Sender, string) {
	t.Helper()
	dir := t.TempDir()
	pki := generateTestPKI(t, dir)
	tokFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokFile, []byte("initial-token\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	s, err := New(Config{
		Address:   addr,
		CAFile:    pki.caFile,
		TokenFile: tokFile,
		AgentID:   "agent-1",
		Node:      "node-1",
		Interval:  interval,
		MaxKeys:   maxKeys,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return s, tokFile
}

func TestConfigValidationAndMaxKeysCap(t *testing.T) {
	dir := t.TempDir()
	pki := generateTestPKI(t, dir)
	tokFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokFile, []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := New(Config{CAFile: pki.caFile, TokenFile: tokFile}, nil); err == nil {
		t.Fatal("expected error for empty address")
	}
	if _, err := New(Config{Address: "127.0.0.1:443", CAFile: filepath.Join(dir, "missing.crt"), TokenFile: tokFile}, nil); err == nil {
		t.Fatal("expected error for missing CAFile")
	}

	s, err := New(Config{
		Address:   "127.0.0.1:443",
		CAFile:    pki.caFile,
		TokenFile: tokFile,
		MaxKeys:   99999,
	}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.cfg.MaxKeys != 4096 {
		t.Fatalf("expected MaxKeys capped to 4096, got %d", s.cfg.MaxKeys)
	}
	if s.session == "" {
		t.Fatal("expected non-empty random session")
	}
}

func TestAggregationAndOverflow(t *testing.T) {
	s, _ := newTestSender(t, "127.0.0.1:443", 3, time.Second)

	t1 := time.Unix(1700000000, 100)
	t2 := time.Unix(1700000000, 200)

	// Concurrent adds on the same tuple (including cgroup) should aggregate.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			obs := t1
			if idx%2 == 0 {
				obs = t2
			}
			s.Add(model.Flow{
				SrcIP:     "10.0.0.1",
				DstIP:     "10.0.0.2",
				Protocol:  "tcp",
				Direction: "egress",
				SrcPort:   1234,
				DstPort:   443,
				Bytes:     100,
				Packets:   2,
				CgroupID:  42,
				Observed:  obs,
			})
		}(i)
	}
	wg.Wait()

	// Distinct cgroup ID creates a second key.
	s.Add(model.Flow{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", Protocol: "tcp", Direction: "egress", SrcPort: 1234, DstPort: 443, Bytes: 50, Packets: 1, CgroupID: 43, Observed: t1})
	s.Add(model.Flow{SrcIP: "10.0.0.3", DstIP: "10.0.0.4", Protocol: "udp", Direction: "ingress", SrcPort: 53, DstPort: 5000, Bytes: 60, Packets: 1, CgroupID: 44, Observed: t1})
	// Fourth and fifth distinct keys exceed MaxKeys=3 -> overflow lost=2.
	s.Add(model.Flow{SrcIP: "10.0.0.5", DstIP: "10.0.0.6", Protocol: "tcp", Direction: "egress", SrcPort: 80, DstPort: 8080, Bytes: 10, Packets: 1, CgroupID: 45})
	s.Add(model.Flow{SrcIP: "10.0.0.7", DstIP: "10.0.0.8", Protocol: "tcp", Direction: "egress", SrcPort: 80, DstPort: 8081, Bytes: 10, Packets: 1, CgroupID: 46})
	s.Lost(5)
	s.Capability("ebpf:cgroup_skb")

	batch := s.buildBatch()
	if batch.Sequence != 1 {
		t.Fatalf("expected sequence 1, got %d", batch.Sequence)
	}
	if batch.Capability != "ebpf:cgroup_skb" {
		t.Fatalf("expected capability ebpf:cgroup_skb, got %q", batch.Capability)
	}
	if batch.Lost != 7 {
		t.Fatalf("expected cumulative lost 7 (2 overflow + 5 explicit), got %d", batch.Lost)
	}
	if len(batch.Flows) != 3 {
		t.Fatalf("expected 3 aggregated flows, got %d", len(batch.Flows))
	}

	var foundCgroup42 *v1.Flow
	for _, f := range batch.Flows {
		if f.CgroupId == 42 {
			foundCgroup42 = f
			break
		}
	}
	if foundCgroup42 == nil {
		t.Fatal("missing aggregated flow for cgroup 42")
	}
	if foundCgroup42.Bytes != 1000 || foundCgroup42.Packets != 20 || foundCgroup42.ObservedUnixNano != t2.UnixNano() {
		t.Fatalf("unexpected aggregated values: %+v", foundCgroup42)
	}

	metrics := s.Metrics()
	if !strings.Contains(metrics, "clusterium_agent_sender_lost_total 7\n") {
		t.Fatalf("unexpected metrics output:\n%s", metrics)
	}
}

type receivedBatch struct {
	token string
	batch *v1.Batch
}

type loopbackServer struct {
	v1.UnimplementedTelemetryServer
	mu          sync.Mutex
	streams     int
	batches     []receivedBatch
	dropFirst   bool
	dropAll     bool
	notifyCh    chan struct{}
	tokensSeen  []string
	ackSequence atomic.Uint64
}

func (srv *loopbackServer) StreamFlows(stream grpc.BidiStreamingServer[v1.Batch, v1.Ack]) error {
	md, _ := metadata.FromIncomingContext(stream.Context())
	auths := md.Get("authorization")
	tok := ""
	if len(auths) > 0 {
		tok = strings.TrimPrefix(auths[0], "Bearer ")
	}

	srv.mu.Lock()
	srv.streams++
	streamIdx := srv.streams
	srv.tokensSeen = append(srv.tokensSeen, tok)
	srv.mu.Unlock()

	for {
		batch, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		srv.mu.Lock()
		srv.batches = append(srv.batches, receivedBatch{token: tok, batch: batch})
		srv.mu.Unlock()

		select {
		case srv.notifyCh <- struct{}{}:
		default:
		}

		if srv.dropAll || (srv.dropFirst && streamIdx == 1) {
			// Simulate lost ack / abrupt stream failure before Ack is sent.
			return status.Error(codes.Unavailable, "simulated lost ack")
		}

		if err := stream.Send(&v1.Ack{Sequence: batch.Sequence}); err != nil {
			return err
		}
		srv.ackSequence.Store(batch.Sequence)
	}
}

func TestTLSReconnectAfterLostAckAndCancellation(t *testing.T) {
	dir := t.TempDir()
	pki := generateTestPKI(t, dir)
	tokFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokFile, []byte("token-v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer lis.Close()

	srv := &loopbackServer{
		dropFirst: true,
		notifyCh:  make(chan struct{}, 16),
	}
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&pki.serverCert)))
	v1.RegisterTelemetryServer(grpcSrv, srv)
	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	defer grpcSrv.Stop()

	s, err := New(Config{
		Address:   lis.Addr().String(),
		CAFile:    pki.caFile,
		TokenFile: tokFile,
		AgentID:   "agent-tls",
		Node:      "node-tls",
		Interval:  40 * time.Millisecond,
		MaxKeys:   16,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	s.Capability("ebpf:active")
	s.Add(model.Flow{
		SrcIP:     "10.1.0.1",
		DstIP:     "10.1.0.2",
		Protocol:  "tcp",
		Direction: "egress",
		SrcPort:   10000,
		DstPort:   443,
		Bytes:     512,
		Packets:   4,
		CgroupID:  99,
	})

	ctx, cancel := context.WithCancel(context.Background())
	runErrCh := make(chan error, 1)
	go func() {
		runErrCh <- s.Run(ctx)
	}()

	// Wait for first batch (stream 1, which drops without Ack).
	select {
	case <-srv.notifyCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first batch")
	}

	// Rotate token before reconnect completes.
	if err := os.WriteFile(tokFile, []byte("token-v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Wait until sequence 2 (heartbeat empty batch) is acknowledged after seq 1 retry.
	deadline := time.After(5 * time.Second)
	for srv.ackSequence.Load() < 2 {
		select {
		case <-srv.notifyCh:
		case <-deadline:
			t.Fatalf("timed out waiting for seq 2 ack; acked=%d", srv.ackSequence.Load())
		}
	}

	cancel()
	select {
	case err := <-runErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Run() cancellation")
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()

	if len(srv.batches) < 3 {
		t.Fatalf("expected at least 3 received batches (seq1 dropped, seq1 resent, seq2 heartbeat), got %d", len(srv.batches))
	}
	b0, b1, b2 := srv.batches[0], srv.batches[1], srv.batches[2]
	if b0.token != "token-v1" {
		t.Fatalf("expected first stream token-v1, got %q", b0.token)
	}
	if b1.token != "token-v2" {
		t.Fatalf("expected reconnected stream token-v2, got %q", b1.token)
	}
	if b0.batch.Sequence != 1 || b1.batch.Sequence != 1 {
		t.Fatalf("expected retained batch sequence 1 across reconnect, got %d then %d", b0.batch.Sequence, b1.batch.Sequence)
	}
	if b0.batch.Session != b1.batch.Session || b1.batch.Session != b2.batch.Session {
		t.Fatal("expected consistent session ID across reconnect")
	}
	if len(b1.batch.Flows) != 1 || b1.batch.Flows[0].CgroupId != 99 {
		t.Fatalf("expected retained flow on resend, got %+v", b1.batch.Flows)
	}
	if b2.batch.Sequence != 2 || len(b2.batch.Flows) != 0 {
		t.Fatalf("expected seq 2 empty heartbeat batch, got seq=%d flows=%d", b2.batch.Sequence, len(b2.batch.Flows))
	}
}

func TestRetryExhaustionAccountsLoss(t *testing.T) {
	dir := t.TempDir()
	pki := generateTestPKI(t, dir)
	tokFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokFile, []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()

	srv := &loopbackServer{
		dropAll:  true,
		notifyCh: make(chan struct{}, 32),
	}
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&pki.serverCert)))
	v1.RegisterTelemetryServer(grpcSrv, srv)
	go func() {
		_ = grpcSrv.Serve(lis)
	}()
	defer grpcSrv.Stop()

	s, err := New(Config{
		Address:   lis.Addr().String(),
		CAFile:    pki.caFile,
		TokenFile: tokFile,
		AgentID:   "agent-drop",
		Node:      "node-drop",
		Interval:  30 * time.Millisecond,
		MaxKeys:   16,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}

	s.Add(model.Flow{SrcIP: "10.0.0.1", DstIP: "10.0.0.2", Protocol: "tcp", Direction: "egress", CgroupID: 1})
	s.Add(model.Flow{SrcIP: "10.0.0.3", DstIP: "10.0.0.4", Protocol: "tcp", Direction: "egress", CgroupID: 2})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- s.Run(ctx)
	}()

	deadline := time.After(5 * time.Second)
	for s.batchesDropped.Load() < 1 {
		select {
		case <-srv.notifyCh:
		case <-deadline:
			t.Fatalf("timed out waiting for batch drop after retry exhaustion")
		}
	}
	cancel()
	<-done

	if s.lost.Load() != 2 {
		t.Fatalf("expected 2 lost flows accounted on retry exhaustion, got %d", s.lost.Load())
	}
	if !strings.Contains(s.Metrics(), "clusterium_agent_sender_batches_dropped_total 1\n") {
		t.Fatalf("expected dropped batch metric, got:\n%s", s.Metrics())
	}
}

func TestTLSRotatesTokenOnHealthyStream(t *testing.T) {
	dir := t.TempDir()
	pki := generateTestPKI(t, dir)
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("token-v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()
	srv := &loopbackServer{notifyCh: make(chan struct{}, 32)}
	grpcSrv := grpc.NewServer(grpc.Creds(credentials.NewServerTLSFromCert(&pki.serverCert)))
	v1.RegisterTelemetryServer(grpcSrv, srv)
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()
	s, err := New(Config{
		Address: lis.Addr().String(), CAFile: pki.caFile, TokenFile: tokenFile,
		AgentID: "agent-rotation", Node: "node-rotation", Interval: 30 * time.Millisecond,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Run: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("sender did not stop")
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for s.batchesAcked.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.batchesAcked.Load() == 0 {
		t.Fatal("initial stream never acknowledged")
	}
	// An empty projected file must not interrupt a stream whose token
	// is still accepted. Allow several refresh/heartbeat intervals.
	if err := os.WriteFile(tokenFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	target := s.batchesAcked.Load() + 5
	deadline = time.Now().Add(5 * time.Second)
	for s.batchesAcked.Load() < target && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.batchesAcked.Load() < target {
		t.Fatal("transient token read failure interrupted healthy stream")
	}
	srv.mu.Lock()
	streams := srv.streams
	srv.mu.Unlock()
	if streams != 1 {
		t.Fatalf("transient token read failure opened %d streams", streams)
	}
	// Atomic replacement simulates a projected credential update.
	next := tokenFile + ".next"
	if err := os.WriteFile(next, []byte("token-v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, tokenFile); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		var rotatedSequence uint64
		for _, received := range srv.batches {
			if received.token == "token-v2" {
				rotatedSequence = received.batch.Sequence
				break
			}
		}
		srv.mu.Unlock()
		if rotatedSequence > 0 && s.batchesAcked.Load() >= rotatedSequence {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			for i, b := range srv.batches {
				if b.batch.Session != srv.batches[0].batch.Session || b.batch.Sequence != uint64(i+1) {
					t.Fatal("rotation changed session or sequence")
				}
			}
			if s.batchesDropped.Load() != 0 {
				t.Fatal("rotation dropped a batch")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("healthy stream did not adopt rotated token")
}

func TestAwaitTokenDiscardsPreviousStreamRefresh(t *testing.T) {
	s, tokenFile := newTestSender(t, "127.0.0.1:1", 16, time.Second)
	if err := os.WriteFile(tokenFile, []byte("fresh-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale := make(chan tokenReadResult, 1)
	stale <- tokenReadResult{token: "stale-token"}
	s.tokenRead = stale
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	token, err := s.awaitToken(ctx)
	if err != nil || token != "fresh-token" {
		t.Fatalf("expected fresh credential after reconnect, error=%v", err)
	}
}

func TestAwaitTokenRecoversWhilePreviousRefreshIsStalled(t *testing.T) {
	s, tokenFile := newTestSender(t, "127.0.0.1:1", 16, time.Second)
	if err := os.WriteFile(tokenFile, []byte("replacement-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.tokenRead = make(chan tokenReadResult)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	token, err := s.awaitToken(ctx)
	if err != nil || token != "replacement-token" {
		t.Fatalf("reconnect could not read replacement token: %v", err)
	}
}

func TestAwaitTokenPreservesSlowReconnectRead(t *testing.T) {
	s, _ := newTestSender(t, "127.0.0.1:1", 16, time.Second)
	slow := make(chan tokenReadResult, 1)
	s.connectTokenRead = slow
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := s.awaitToken(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
	if s.connectTokenRead != slow {
		t.Fatal("slow reconnect read was discarded")
	}
	slow <- tokenReadResult{token: "replacement-token"}
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	token, err := s.awaitToken(ctx2)
	if err != nil || token != "replacement-token" {
		t.Fatalf("slow credential result not recovered: %v", err)
	}
}

func TestRefreshReservesReconnectSlot(t *testing.T) {
	s, _ := newTestSender(t, "127.0.0.1:1", 16, time.Second)
	blocked := make(chan tokenReadResult)
	s.tokenRead = blocked
	for i := 0; i < 5; i++ {
		s.requestTokenRead()
	}
	if s.tokenRead != blocked || s.connectTokenRead != nil {
		t.Fatal("refresh attempted to consume reconnect capacity")
	}
}

func TestRotationDueBatchSurvivesFailedDialAttempts(t *testing.T) {
	s, _ := newTestSender(t, "127.0.0.1:1", 16, time.Second)
	s.Add(model.Flow{SrcIP: "10.1.0.1", DstIP: "10.1.0.2", Protocol: "tcp", Direction: "egress", Bytes: 64, Packets: 1})
	pending := pendingBatch{due: true}
	for i := 0; i < maxBatchRetries+1; i++ {
		s.recordBatchFailure(&pending)
	}
	if !pending.due || pending.batch != nil || pending.retries != 0 || s.batchesDropped.Load() != 0 || len(s.flows) != 1 {
		t.Fatal("unsent rotation batch drained or charged against retry budget")
	}
}

func TestCapturePauseDrainsBeforeHeartbeat(t *testing.T) {
	s := &Sender{cfg: Config{MaxKeys: 1}, flows: make(map[flowKey]*flowAgg)}
	s.Add(model.Flow{Bytes: 12, Packets: 1})
	s.Capability(CapturePaused)
	last := s.buildBatch()
	if last.Capability != "draining" || len(last.Flows) != 1 {
		t.Fatal("pre-pause observation must drain before acknowledging pause")
	}
	paused := s.buildBatch()
	if paused.Capability != CapturePaused || len(paused.Flows) != 0 || paused.Sequence != last.Sequence+1 {
		t.Fatal("pause must keep sending flow-free sequenced heartbeats")
	}
}
