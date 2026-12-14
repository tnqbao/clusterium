package v1_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

func TestBatchProtoRoundtrip(t *testing.T) {
	want := &v1.Batch{
		AgentId:      "agent-pod-uid-123",
		Node:         "worker-node-01",
		Session:      "sess-abc-001",
		Capability:   "ebpf:cgroup_skb",
		Sequence:     42,
		Lost:         3,
		Version:      1,
		SentUnixNano: 1734050000123456789,
		Flows: []*v1.Flow{
			{
				SrcIp:            "10.244.1.15",
				DstIp:            "10.96.0.10",
				Protocol:         "tcp",
				Direction:        "egress",
				BackendIp:        "10.244.2.20",
				SrcPort:          45122,
				DstPort:          443,
				BackendPort:      8443,
				Bytes:            4096,
				Packets:          12,
				CgroupId:         987654321,
				ObservedUnixNano: 1734050000000000000,
			},
			{
				SrcIp:            "10.244.2.20",
				DstIp:            "10.244.1.15",
				Protocol:         "udp",
				Direction:        "ingress",
				BackendIp:        "",
				SrcPort:          53,
				DstPort:          51234,
				BackendPort:      0,
				Bytes:            256,
				Packets:          2,
				CgroupId:         123456789,
				ObservedUnixNano: 1734050000100000000,
			},
		},
	}

	raw, err := proto.Marshal(want)
	if err != nil {
		t.Fatalf("proto.Marshal(Batch) failed: %v", err)
	}

	var got v1.Batch
	if err := proto.Unmarshal(raw, &got); err != nil {
		t.Fatalf("proto.Unmarshal(Batch) failed: %v", err)
	}

	if !proto.Equal(want, &got) {
		t.Fatalf("Batch roundtrip mismatch:\nwant: %v\ngot:  %v", want, &got)
	}

	ackWant := &v1.Ack{Sequence: 42}
	ackRaw, err := proto.Marshal(ackWant)
	if err != nil {
		t.Fatalf("proto.Marshal(Ack) failed: %v", err)
	}
	var ackGot v1.Ack
	if err := proto.Unmarshal(ackRaw, &ackGot); err != nil {
		t.Fatalf("proto.Unmarshal(Ack) failed: %v", err)
	}
	if !proto.Equal(ackWant, &ackGot) {
		t.Fatalf("Ack roundtrip mismatch: want %v, got %v", ackWant, &ackGot)
	}
}

type mockTelemetryServer struct {
	v1.UnimplementedTelemetryServer
	received chan *v1.Batch
}

func (s *mockTelemetryServer) StreamFlows(stream grpc.BidiStreamingServer[v1.Batch, v1.Ack]) error {
	for {
		batch, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		// Clone before sending across goroutines to avoid concurrent mutation.
		s.received <- proto.CloneOf(batch)

		if err := stream.Send(&v1.Ack{Sequence: batch.GetSequence()}); err != nil {
			return err
		}
	}
}

func TestStreamFlowsGRPCRoundtrip(t *testing.T) {
	const bufSize = 1024 * 1024
	lis := bufconn.Listen(bufSize)
	defer lis.Close()

	srv := grpc.NewServer()
	mock := &mockTelemetryServer{
		received: make(chan *v1.Batch, 4),
	}
	v1.RegisterTelemetryServer(srv, mock)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(lis)
	}()
	defer func() {
		srv.GracefulStop()
		if err := <-serveErr; err != nil {
			t.Errorf("grpc server exited with error: %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient failed: %v", err)
	}
	defer conn.Close()

	client := v1.NewTelemetryClient(conn)
	stream, err := client.StreamFlows(ctx)
	if err != nil {
		t.Fatalf("StreamFlows failed: %v", err)
	}

	batches := []*v1.Batch{
		{
			AgentId:      "agent-1",
			Node:         "node-a",
			Session:      "sess-1",
			Capability:   "ebpf:cgroup_skb",
			Sequence:     1,
			Lost:         0,
			Version:      1,
			SentUnixNano: 1734050001000000000,
			Flows: []*v1.Flow{
				{
					SrcIp:            "10.0.0.1",
					DstIp:            "10.0.0.2",
					Protocol:         "tcp",
					Direction:        "egress",
					BackendIp:        "10.0.0.3",
					SrcPort:          12345,
					DstPort:          80,
					BackendPort:      8080,
					Bytes:            1024,
					Packets:          8,
					CgroupId:         42,
					ObservedUnixNano: 1734050000900000000,
				},
			},
		},
		{
			AgentId:      "agent-1",
			Node:         "node-a",
			Session:      "sess-1",
			Capability:   "discovery-only",
			Sequence:     2,
			Lost:         5,
			Version:      1,
			SentUnixNano: 1734050002000000000,
		},
	}

	for _, want := range batches {
		if err := stream.Send(want); err != nil {
			t.Fatalf("stream.Send(seq=%d) failed: %v", want.GetSequence(), err)
		}

		ack, err := stream.Recv()
		if err != nil {
			t.Fatalf("stream.Recv(seq=%d) failed: %v", want.GetSequence(), err)
		}
		if ack.GetSequence() != want.GetSequence() {
			t.Fatalf("Ack sequence mismatch: want %d, got %d", want.GetSequence(), ack.GetSequence())
		}

		select {
		case got := <-mock.received:
			if !proto.Equal(want, got) {
				t.Fatalf("server received Batch mismatch:\nwant: %v\ngot:  %v", want, got)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for server to receive batch seq=%d", want.GetSequence())
		}
	}

	if err := stream.CloseSend(); err != nil {
		t.Fatalf("stream.CloseSend failed: %v", err)
	}
	if _, err := stream.Recv(); err != io.EOF {
		t.Fatalf("expected io.EOF after CloseSend, got %v", err)
	}
}
