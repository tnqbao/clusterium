package ingest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/internal/auth"
	"github.com/tnqbao/clusterium/internal/model"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

const testBufSize = 1024 * 1024

func startBufconnServer(t *testing.T, srv *Server) (v1.TelemetryClient, func()) {
	t.Helper()
	lis := bufconn.Listen(testBufSize)
	gs := grpc.NewServer()
	v1.RegisterTelemetryServer(gs, srv)

	go func() {
		_ = gs.Serve(lis)
	}()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		gs.Stop()
		_ = lis.Close()
		t.Fatalf("grpc.NewClient: %v", err)
	}

	cleanup := func() {
		_ = conn.Close()
		gs.Stop()
		_ = lis.Close()
	}
	return v1.NewTelemetryClient(conn), cleanup
}

func validFlow(now time.Time) *v1.Flow {
	return &v1.Flow{
		SrcIp:            "10.0.0.1",
		DstIp:            "10.0.0.2",
		Protocol:         "tcp",
		Direction:        "egress",
		BackendIp:        "10.0.0.3",
		SrcPort:          42310,
		DstPort:          443,
		BackendPort:      8443,
		Bytes:            1280,
		Packets:          10,
		CgroupId:         99,
		ObservedUnixNano: now.UnixNano(),
	}
}

func validBatch(seq uint64, now time.Time, flows ...*v1.Flow) *v1.Batch {
	return &v1.Batch{
		AgentId:      "agent-1",
		Node:         "node-1",
		Session:      "sess-1",
		Capability:   "ebpf",
		Sequence:     seq,
		Lost:         0,
		Version:      1,
		SentUnixNano: now.UnixNano(),
		Flows:        flows,
	}
}

func TestStreamFlows_AuthFailure(t *testing.T) {
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(prevLogger)

	const secretToken = "super-secret-jwt-token"
	const rawErrSecret = "raw-err-secret-claim-value"
	var verifyCalls int
	srv := New(
		func(_ context.Context, token, node, agentID string) error {
			verifyCalls++
			if token == secretToken && node == "node-1" && agentID == "agent-1" {
				return nil
			}
			return errors.New("bad token: " + rawErrSecret)
		},
		nil,
	)

	client, cleanup := startBufconnServer(t, srv)
	defer cleanup()

	now := time.Now().UTC()

	cases := []struct {
		name string
		ctx  context.Context
	}{
		{
			name: "missing metadata",
			ctx:  context.Background(),
		},
		{
			name: "wrong scheme",
			ctx:  metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Basic abc")),
		},
		{
			name: "rejected token",
			ctx:  metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer wrong-token")),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(tc.ctx, 2*time.Second)
			defer cancel()

			stream, err := client.StreamFlows(ctx)
			if err != nil {
				t.Fatalf("StreamFlows: %v", err)
			}
			if err := stream.Send(validBatch(1, now, validFlow(now))); err != nil {
				t.Fatalf("Send: %v", err)
			}
			_, err = stream.Recv()
			if status.Code(err) != codes.Unauthenticated {
				t.Fatalf("expected Unauthenticated, got %v", err)
			}
		})
	}

	if verifyCalls != 1 {
		t.Fatalf("expected 1 verify call for rejected token, got %d", verifyCalls)
	}

	// Verify token is never logged even when verify fails for a token.
	ctx, cancel := context.WithTimeout(
		metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+secretToken)),
		2*time.Second,
	)
	defer cancel()
	stream, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows: %v", err)
	}
	b := validBatch(1, now)
	b.Node = "wrong-node"
	if err := stream.Send(b); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, err := stream.Recv(); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expected Unauthenticated, got %v", err)
	}
	logs := logBuf.String()
	if strings.Contains(logs, secretToken) {
		t.Fatalf("bearer token leaked into logs: %s", logs)
	}
	if strings.Contains(logs, rawErrSecret) {
		t.Fatalf("raw error leaked into logs: %s", logs)
	}
	if !strings.Contains(logs, "reason=unknown") {
		t.Fatalf("expected reason=unknown in logs, got: %s", logs)
	}

	// Verify real auth.Verifier classification is logged without leaking token, claims, or headers.
	logBuf.Reset()
	v := auth.New(nil, "://invalid-api-url", "clusterium-system", "clusterium-agent", func(_, _, _, _ string) bool { return true })
	realSrv := New(v.Verify, nil)
	realClient, realCleanup := startBufconnServer(t, realSrv)
	defer realCleanup()

	ctx2, cancel2 := context.WithTimeout(
		metadata.NewOutgoingContext(context.Background(), metadata.Pairs(
			"authorization", "Bearer "+secretToken,
			"x-secret-header", "sensitive-header-val",
		)),
		2*time.Second,
	)
	defer cancel2()
	stream2, err := realClient.StreamFlows(ctx2)
	if err != nil {
		t.Fatalf("StreamFlows real: %v", err)
	}
	if err := stream2.Send(validBatch(1, now)); err != nil {
		t.Fatalf("Send real: %v", err)
	}
	_, err = stream2.Recv()
	if status.Code(err) != codes.Unauthenticated || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected generic Unauthenticated unauthorized error, got %v", err)
	}
	if strings.Contains(err.Error(), "metadata_request") {
		t.Fatalf("public error leaked failure reason: %v", err)
	}
	realLogs := logBuf.String()
	if !strings.Contains(realLogs, "reason=metadata_request") {
		t.Fatalf("expected reason=metadata_request in logs, got: %s", realLogs)
	}
	for _, secret := range []string{secretToken, "sensitive-header-val", "x-secret-header", "invalid-api-url"} {
		if strings.Contains(realLogs, secret) {
			t.Fatalf("sensitive value %q leaked into logs: %s", secret, realLogs)
		}
	}
}

func TestStreamFlows_DuplicateAcrossReconnectAndGaps(t *testing.T) {
	var (
		mu       sync.Mutex
		ingested []struct {
			agent model.Agent
			flows []model.Flow
		}
		verifyCalls int
	)

	srv := New(
		func(_ context.Context, token, node, agentID string) error {
			mu.Lock()
			verifyCalls++
			mu.Unlock()
			if token != "valid-tok" {
				return errors.New("invalid")
			}
			return nil
		},
		func(agent model.Agent, flows []model.Flow) {
			mu.Lock()
			ingested = append(ingested, struct {
				agent model.Agent
				flows []model.Flow
			}{agent: agent, flows: flows})
			mu.Unlock()
		},
	)

	serverTime := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return serverTime }

	client, cleanup := startBufconnServer(t, srv)
	defer cleanup()

	authCtx := func() (context.Context, context.CancelFunc) {
		md := metadata.Pairs("authorization", "Bearer valid-tok")
		return context.WithTimeout(metadata.NewOutgoingContext(context.Background(), md), 3*time.Second)
	}

	// First connection: send seq 1 (lost=2, 1 flow) and seq 3 (lost=5, 1 flow, gap=1).
	ctx1, cancel1 := authCtx()
	defer cancel1()
	s1, err := client.StreamFlows(ctx1)
	if err != nil {
		t.Fatalf("StreamFlows 1: %v", err)
	}

	b1 := validBatch(1, serverTime, validFlow(serverTime))
	b1.Lost = 2
	if err := s1.Send(b1); err != nil {
		t.Fatalf("Send b1: %v", err)
	}
	ack, err := s1.Recv()
	if err != nil || ack.Sequence != 1 {
		t.Fatalf("Recv ack 1: %v, %+v", err, ack)
	}

	b3 := validBatch(3, serverTime, validFlow(serverTime))
	b3.Lost = 5
	if err := s1.Send(b3); err != nil {
		t.Fatalf("Send b3: %v", err)
	}
	ack, err = s1.Recv()
	if err != nil || ack.Sequence != 3 {
		t.Fatalf("Recv ack 3: %v, %+v", err, ack)
	}
	_ = s1.CloseSend()

	// Reconnect with same agent_id and session: resend seq 3 (duplicate) then seq 4 (new, lost=1).
	ctx2, cancel2 := authCtx()
	defer cancel2()
	s2, err := client.StreamFlows(ctx2)
	if err != nil {
		t.Fatalf("StreamFlows 2: %v", err)
	}

	if err := s2.Send(b3); err != nil {
		t.Fatalf("Send dup b3: %v", err)
	}
	ack, err = s2.Recv()
	if err != nil || ack.Sequence != 3 {
		t.Fatalf("Recv ack dup 3: %v, %+v", err, ack)
	}

	b4 := validBatch(4, serverTime) // heartbeat-only, 0 flows
	b4.Lost = 1
	if err := s2.Send(b4); err != nil {
		t.Fatalf("Send b4: %v", err)
	}
	ack, err = s2.Recv()
	if err != nil || ack.Sequence != 4 {
		t.Fatalf("Recv ack 4: %v, %+v", err, ack)
	}
	_ = s2.CloseSend()

	mu.Lock()
	defer mu.Unlock()
	if verifyCalls != 4 {
		t.Fatalf("expected verify called on every batch (4), got %d", verifyCalls)
	}
	if len(ingested) != 3 {
		t.Fatalf("expected 3 non-duplicate ingests, got %d", len(ingested))
	}
	if ingested[0].agent.Lost != 2 || ingested[1].agent.Lost != 5 || ingested[2].agent.Lost != 5 {
		t.Fatalf("expected cumulative lost [2, 5, 5], got [%d, %d, %d]",
			ingested[0].agent.Lost, ingested[1].agent.Lost, ingested[2].agent.Lost)
	}
	if !ingested[0].agent.LastSeen.Equal(serverTime) {
		t.Fatalf("expected LastSeen=%v, got %v", serverTime, ingested[0].agent.LastSeen)
	}
	if ingested[0].flows[0].Node != "node-1" {
		t.Fatalf("expected flow node=node-1, got %q", ingested[0].flows[0].Node)
	}
	if srv.Accepted() != 2 {
		t.Fatalf("expected Accepted()=2, got %d", srv.Accepted())
	}
	if srv.Gaps() != 1 {
		t.Fatalf("expected Gaps()=1, got %d", srv.Gaps())
	}
}

func TestStreamFlows_InvalidTelemetry(t *testing.T) {
	srv := New(
		func(_ context.Context, token, _, _ string) error {
			if token == "ok" {
				return nil
			}
			return errors.New("bad")
		},
		nil,
	)
	now := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return now }

	client, cleanup := startBufconnServer(t, srv)
	defer cleanup()

	makeTooManyFlows := func() []*v1.Flow {
		fs := make([]*v1.Flow, maxFlowsPerBatch+1)
		for i := range fs {
			fs[i] = validFlow(now)
		}
		return fs
	}

	cases := []struct {
		name  string
		batch func() *v1.Batch
	}{
		{
			name: "bad version",
			batch: func() *v1.Batch {
				b := validBatch(1, now)
				b.Version = 2
				return b
			},
		},
		{
			name: "zero sequence",
			batch: func() *v1.Batch {
				return validBatch(0, now)
			},
		},
		{
			name: "empty session",
			batch: func() *v1.Batch {
				b := validBatch(1, now)
				b.Session = ""
				return b
			},
		},
		{
			name: "too many flows",
			batch: func() *v1.Batch {
				return validBatch(1, now, makeTooManyFlows()...)
			},
		},
		{
			name: "invalid src_ip",
			batch: func() *v1.Batch {
				f := validFlow(now)
				f.SrcIp = "not-an-ip"
				return validBatch(1, now, f)
			},
		},
		{
			name: "invalid tcp port zero",
			batch: func() *v1.Batch {
				f := validFlow(now)
				f.DstPort = 0
				return validBatch(1, now, f)
			},
		},
		{
			name: "invalid port > 65535",
			batch: func() *v1.Batch {
				f := validFlow(now)
				f.SrcPort = 70000
				return validBatch(1, now, f)
			},
		},
		{
			name: "invalid direction",
			batch: func() *v1.Batch {
				f := validFlow(now)
				f.Direction = "lateral"
				return validBatch(1, now, f)
			},
		},
		{
			name: "insane future timestamp",
			batch: func() *v1.Batch {
				return validBatch(1, now.Add(time.Hour))
			},
		},
		{
			name: "oversized capability",
			batch: func() *v1.Batch {
				b := validBatch(1, now)
				b.Capability = strings.Repeat("a", maxIDLen+1)
				return b
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer ok")),
				2*time.Second,
			)
			defer cancel()

			stream, err := client.StreamFlows(ctx)
			if err != nil {
				t.Fatalf("StreamFlows: %v", err)
			}
			if err := stream.Send(tc.batch()); err != nil {
				t.Fatalf("Send: %v", err)
			}
			_, err = stream.Recv()
			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("expected InvalidArgument, got %v", err)
			}
		})
	}

	t.Run("stream identity change", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(
			metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer ok")),
			2*time.Second,
		)
		defer cancel()

		stream, err := client.StreamFlows(ctx)
		if err != nil {
			t.Fatalf("StreamFlows: %v", err)
		}
		if err := stream.Send(validBatch(1, now)); err != nil {
			t.Fatalf("Send 1: %v", err)
		}
		if _, err := stream.Recv(); err != nil {
			t.Fatalf("Recv 1: %v", err)
		}
		b2 := validBatch(2, now)
		b2.Session = "sess-2"
		if err := stream.Send(b2); err != nil {
			t.Fatalf("Send 2: %v", err)
		}
		if _, err := stream.Recv(); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("expected InvalidArgument on identity change, got %v", err)
		}
	})
}

func TestSessionCache_BoundedCapacityAndTTL(t *testing.T) {
	c := newSessionCache(2, 10*time.Second)
	t0 := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)

	c.record(sessionKey{agentID: "a1", session: "s1"}, 1, 0, t0)
	c.record(sessionKey{agentID: "a2", session: "s2"}, 1, 0, t0.Add(time.Second))
	// Capacity is 2; adding a3 evicts a1 (oldest).
	c.record(sessionKey{agentID: "a3", session: "s3"}, 1, 0, t0.Add(2*time.Second))

	if _, ok := c.entries[sessionKey{agentID: "a1", session: "s1"}]; ok {
		t.Fatal("expected a1 to be evicted at capacity")
	}

	// Advance past TTL for a2 and a3; recording a4 evicts expired entries.
	c.record(sessionKey{agentID: "a4", session: "s4"}, 1, 0, t0.Add(20*time.Second))
	if len(c.entries) != 1 {
		t.Fatalf("expected 1 entry after TTL eviction, got %d", len(c.entries))
	}
}

func TestStreamFlows_CumulativeLostRegression(t *testing.T) {
	serverTime := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)

	var mu sync.Mutex
	var gotLost []uint64

	srv := New(
		func(ctx context.Context, token, node, agentID string) error { return nil },
		func(agent model.Agent, flows []model.Flow) {
			mu.Lock()
			gotLost = append(gotLost, agent.Lost)
			mu.Unlock()
		},
	)
	srv.now = func() time.Time { return serverTime }

	client, cleanup := startBufconnServer(t, srv)
	defer cleanup()

	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer valid-token"))

	s1, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows s1: %v", err)
	}
	for seq, lost := range []uint64{3, 3} {
		b := validBatch(uint64(seq+1), serverTime)
		b.Lost = lost
		if err := s1.Send(b); err != nil {
			t.Fatalf("Send seq %d: %v", seq+1, err)
		}
		if _, err := s1.Recv(); err != nil {
			t.Fatalf("Recv seq %d: %v", seq+1, err)
		}
	}
	_ = s1.CloseSend()

	// Reconnect with same session and send Lost=5.
	s2, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows s2: %v", err)
	}
	b3 := validBatch(3, serverTime, validFlow(serverTime))
	b3.Lost = 5
	if err := s2.Send(b3); err != nil {
		t.Fatalf("Send seq 3: %v", err)
	}
	if _, err := s2.Recv(); err != nil {
		t.Fatalf("Recv seq 3: %v", err)
	}
	_ = s2.CloseSend()

	mu.Lock()
	defer mu.Unlock()
	want := []uint64{3, 3, 5}
	if len(gotLost) != len(want) {
		t.Fatalf("expected %d ingests, got %d (%v)", len(want), len(gotLost), gotLost)
	}
	for i := range want {
		if gotLost[i] != want[i] {
			t.Fatalf("lost[%d] = %d, want %d (all=%v)", i, gotLost[i], want[i], gotLost)
		}
	}
}

type eofStream struct {
	v1.Telemetry_StreamFlowsServer
	ctx context.Context
}

func (e eofStream) Context() context.Context { return e.ctx }
func (e eofStream) Recv() (*v1.Batch, error) { return nil, io.EOF }

func TestStreamFlows_EOF(t *testing.T) {
	srv := New(nil, nil)
	if err := srv.StreamFlows(eofStream{ctx: context.Background()}); err != nil {
		t.Fatalf("expected nil on io.EOF, got %v", err)
	}
}

func TestStreamFlows_ProtocolNormalizationAndRejection(t *testing.T) {
	serverTime := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)

	var mu sync.Mutex
	var protocols []string

	srv := New(
		func(ctx context.Context, token, node, agentID string) error { return nil },
		func(agent model.Agent, flows []model.Flow) {
			mu.Lock()
			for _, f := range flows {
				protocols = append(protocols, f.Protocol)
			}
			mu.Unlock()
		},
	)
	srv.now = func() time.Time { return serverTime }

	client, cleanup := startBufconnServer(t, srv)
	defer cleanup()

	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer valid-token"))
	s, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows: %v", err)
	}

	b1 := validBatch(1, serverTime, validFlow(serverTime))
	b1.Flows[0].Protocol = "tcp"
	if err := s.Send(b1); err != nil {
		t.Fatalf("Send tcp: %v", err)
	}
	if _, err := s.Recv(); err != nil {
		t.Fatalf("Recv tcp: %v", err)
	}

	b2 := validBatch(2, serverTime, validFlow(serverTime))
	b2.Flows[0].Protocol = "Udp"
	if err := s.Send(b2); err != nil {
		t.Fatalf("Send Udp: %v", err)
	}
	if _, err := s.Recv(); err != nil {
		t.Fatalf("Recv Udp: %v", err)
	}

	b3 := validBatch(3, serverTime, validFlow(serverTime))
	b3.Flows[0].Protocol = "icmp"
	if err := s.Send(b3); err != nil {
		t.Fatalf("Send icmp: %v", err)
	}
	_, err = s.Recv()
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected InvalidArgument for unsupported protocol, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(protocols) != 2 || protocols[0] != "TCP" || protocols[1] != "UDP" {
		t.Fatalf("expected normalized protocols [TCP UDP], got %v", protocols)
	}
}
