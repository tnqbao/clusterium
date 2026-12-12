package sender

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	randv2 "math/rand/v2"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/internal/model"
	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials"
)

const (
	defaultMaxKeys  = 4096
	defaultInterval = 5 * time.Second
	dialTimeout     = 5 * time.Second
	ackTimeout      = 5 * time.Second
	baseBackoff     = 50 * time.Millisecond
	maxBackoff      = 5 * time.Second
	maxBatchRetries = 5
	batchVersion    = 1
)

// Config configures the node telemetry sender.
type Config struct {
	Address   string
	CAFile    string
	TokenFile string
	AgentID   string
	Node      string
	Interval  time.Duration
	MaxKeys   int
}

type flowKey struct {
	srcIP       string
	dstIP       string
	protocol    string
	direction   string
	backendIP   string
	srcPort     uint32
	dstPort     uint32
	backendPort uint32
	cgroupID    uint64
}

type flowAgg struct {
	bytes            uint64
	packets          uint64
	observedUnixNano int64
}

type tokenCredentials struct {
	token string
}

func (t tokenCredentials) GetRequestMetadata(_ context.Context, _ ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + t.token}, nil
}

func (t tokenCredentials) RequireTransportSecurity() bool {
	return true
}

// Sender aggregates node-local flows and streams sequenced batches over TLS gRPC.
type Sender struct {
	cfg     Config
	log     *slog.Logger
	caPool  *x509.CertPool
	session string

	mu         sync.Mutex
	flows      map[flowKey]*flowAgg
	capability string
	sequence   uint64

	lost            atomic.Uint64
	flowsAggregated atomic.Uint64
	batchesSent     atomic.Uint64
	batchesAcked    atomic.Uint64
	batchesDropped  atomic.Uint64
	reconnects      atomic.Uint64
}

// New constructs a validated Sender with bounded aggregation and TLS CA verification.
func New(cfg Config, log *slog.Logger) (*Sender, error) {
	if strings.TrimSpace(cfg.Address) == "" {
		return nil, errors.New("sender: address is required")
	}
	if strings.TrimSpace(cfg.CAFile) == "" {
		return nil, errors.New("sender: ca file is required")
	}
	if strings.TrimSpace(cfg.TokenFile) == "" {
		return nil, errors.New("sender: token file is required")
	}

	caPEM, err := os.ReadFile(cfg.CAFile)
	if err != nil {
		return nil, fmt.Errorf("sender: read ca file: %w", err)
	}
	caPool := x509.NewCertPool()
	if !caPool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("sender: invalid ca certificate PEM")
	}

	if cfg.Interval <= 0 {
		cfg.Interval = defaultInterval
	}
	if cfg.MaxKeys <= 0 || cfg.MaxKeys > defaultMaxKeys {
		cfg.MaxKeys = defaultMaxKeys
	}
	if log == nil {
		log = slog.Default()
	}

	session, err := randomSessionID()
	if err != nil {
		return nil, fmt.Errorf("sender: generate session id: %w", err)
	}

	return &Sender{
		cfg:     cfg,
		log:     log,
		caPool:  caPool,
		session: session,
		flows:   make(map[flowKey]*flowAgg),
	}, nil
}

func randomSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Add aggregates a flow observation by tuple including cgroup ID, accounting overflow as lost.
func (s *Sender) Add(f model.Flow) {
	key := flowKey{
		srcIP:       f.SrcIP,
		dstIP:       f.DstIP,
		protocol:    f.Protocol,
		direction:   f.Direction,
		backendIP:   f.BackendIP,
		srcPort:     f.SrcPort,
		dstPort:     f.DstPort,
		backendPort: f.BackendPort,
		cgroupID:    f.CgroupID,
	}

	var obsNano int64
	if !f.Observed.IsZero() {
		obsNano = f.Observed.UnixNano()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if agg, ok := s.flows[key]; ok {
		agg.bytes += f.Bytes
		agg.packets += f.Packets
		if obsNano > agg.observedUnixNano {
			agg.observedUnixNano = obsNano
		}
		s.flowsAggregated.Add(1)
		return
	}

	if len(s.flows) >= s.cfg.MaxKeys {
		s.lost.Add(1)
		return
	}

	s.flows[key] = &flowAgg{
		bytes:            f.Bytes,
		packets:          f.Packets,
		observedUnixNano: obsNano,
	}
	s.flowsAggregated.Add(1)
}

// Lost increments the cumulative lost flow counter.
func (s *Sender) Lost(n uint64) {
	if n > 0 {
		s.lost.Add(n)
	}
}

// Capability updates the agent observation capability string reported in batches.
func (s *Sender) Capability(cap string) {
	s.mu.Lock()
	s.capability = cap
	s.mu.Unlock()
}

// Metrics returns sender operational metrics in Prometheus text exposition format.
func (s *Sender) Metrics() string {
	s.mu.Lock()
	activeFlows := len(s.flows)
	s.mu.Unlock()

	var b strings.Builder
	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_flows_aggregated_total Total flow observations aggregated.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_flows_aggregated_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_flows_aggregated_total %d\n", s.flowsAggregated.Load())

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_flows_active Current active aggregated flow keys.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_flows_active gauge\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_flows_active %d\n", activeFlows)

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_lost_total Cumulative lost flow count.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_lost_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_lost_total %d\n", s.lost.Load())

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_batches_sent_total Total telemetry batches sent.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_batches_sent_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_batches_sent_total %d\n", s.batchesSent.Load())

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_batches_acked_total Total telemetry batches acknowledged.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_batches_acked_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_batches_acked_total %d\n", s.batchesAcked.Load())

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_batches_dropped_total Total telemetry batches dropped after retry exhaustion.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_batches_dropped_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_batches_dropped_total %d\n", s.batchesDropped.Load())

	fmt.Fprintf(&b, "# HELP clusterium_agent_sender_reconnects_total Total gRPC stream reconnect attempts.\n")
	fmt.Fprintf(&b, "# TYPE clusterium_agent_sender_reconnects_total counter\n")
	fmt.Fprintf(&b, "clusterium_agent_sender_reconnects_total %d\n", s.reconnects.Load())

	return b.String()
}

// Run streams aggregated flow batches and heartbeats until ctx is cancelled.
func (s *Sender) Run(ctx context.Context) error {
	var (
		pending        *v1.Batch
		pendingRetries int
		attempt        int
	)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		conn, err := s.dial(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.log.Warn("sender dial failed", "error", err, "attempt", attempt+1)
			if pending != nil {
				s.recordBatchFailure(&pending, &pendingRetries)
			}
			if err := sleepBackoff(ctx, attempt); err != nil {
				return err
			}
			attempt++
			s.reconnects.Add(1)
			continue
		}

		acked, streamErr := s.runStream(ctx, conn, &pending, &pendingRetries)
		_ = conn.Close()

		if ctx.Err() != nil {
			return ctx.Err()
		}

		if acked {
			attempt = 0
		}
		if streamErr != nil {
			s.log.Warn("sender stream ended", "error", streamErr)
		}
		if err := sleepBackoff(ctx, attempt); err != nil {
			return err
		}
		attempt++
		s.reconnects.Add(1)
	}
}

func (s *Sender) dial(ctx context.Context) (*grpc.ClientConn, error) {
	rawToken, err := os.ReadFile(s.cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("read token file: %w", err)
	}
	token := strings.TrimSpace(string(rawToken))
	if token == "" {
		return nil, errors.New("token file is empty")
	}

	tlsCfg := &tls.Config{
		RootCAs:    s.caPool,
		MinVersion: tls.VersionTLS12,
	}
	conn, err := grpc.NewClient(
		s.cfg.Address,
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithPerRPCCredentials(tokenCredentials{token: token}),
	)
	if err != nil {
		return nil, fmt.Errorf("create grpc client: %w", err)
	}

	connectCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	conn.Connect()
	for {
		state := conn.GetState()
		if state == connectivity.Ready {
			return conn, nil
		}
		if !conn.WaitForStateChange(connectCtx, state) {
			_ = conn.Close()
			return nil, fmt.Errorf("connect timeout: %w", connectCtx.Err())
		}
	}
}

type recvResult struct {
	ack *v1.Ack
	err error
}

func (s *Sender) runStream(ctx context.Context, conn *grpc.ClientConn, pending **v1.Batch, pendingRetries *int) (bool, error) {
	streamCtx, streamCancel := context.WithCancel(ctx)
	client := v1.NewTelemetryClient(conn)
	stream, err := client.StreamFlows(streamCtx)
	if err != nil {
		streamCancel()
		if *pending != nil {
			s.recordBatchFailure(pending, pendingRetries)
		}
		return false, err
	}

	recvCh := make(chan recvResult, 1)
	recvDone := make(chan struct{})
	go func() {
		defer close(recvDone)
		for {
			ack, rErr := stream.Recv()
			select {
			case recvCh <- recvResult{ack: ack, err: rErr}:
			case <-streamCtx.Done():
				return
			}
			if rErr != nil {
				return
			}
		}
	}()
	defer func() {
		streamCancel()
		<-recvDone
	}()

	ackTimer := time.NewTimer(ackTimeout)
	stopTimer(ackTimer)
	defer ackTimer.Stop()

	ackedAny := false
	if *pending != nil {
		s.batchesSent.Add(1)
		if err := stream.Send(*pending); err != nil {
			s.recordBatchFailure(pending, pendingRetries)
			return false, err
		}
		ackTimer.Reset(ackTimeout)
	}

	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = stream.CloseSend()
			return ackedAny, ctx.Err()

		case res := <-recvCh:
			if res.err != nil {
				if *pending != nil {
					s.recordBatchFailure(pending, pendingRetries)
				}
				return ackedAny, res.err
			}
			if *pending != nil && res.ack != nil && res.ack.Sequence == (*pending).Sequence {
				stopTimer(ackTimer)
				s.batchesAcked.Add(1)
				*pending = nil
				*pendingRetries = 0
				ackedAny = true
			}

		case <-ackTimer.C:
			if *pending != nil {
				s.recordBatchFailure(pending, pendingRetries)
				return ackedAny, errors.New("ack timeout")
			}

		case <-ticker.C:
			if *pending != nil {
				continue
			}
			batch := s.buildBatch()
			*pending = batch
			*pendingRetries = 0
			s.batchesSent.Add(1)
			if err := stream.Send(batch); err != nil {
				s.recordBatchFailure(pending, pendingRetries)
				return ackedAny, err
			}
			stopTimer(ackTimer)
			ackTimer.Reset(ackTimeout)
		}
	}
}

func (s *Sender) buildBatch() *v1.Batch {
	s.mu.Lock()
	s.sequence++
	seq := s.sequence
	capStr := s.capability
	drained := s.flows
	s.flows = make(map[flowKey]*flowAgg)
	s.mu.Unlock()

	flows := make([]*v1.Flow, 0, len(drained))
	for k, agg := range drained {
		flows = append(flows, &v1.Flow{
			SrcIp:            k.srcIP,
			DstIp:            k.dstIP,
			Protocol:         k.protocol,
			Direction:        k.direction,
			BackendIp:        k.backendIP,
			SrcPort:          k.srcPort,
			DstPort:          k.dstPort,
			BackendPort:      k.backendPort,
			Bytes:            agg.bytes,
			Packets:          agg.packets,
			CgroupId:         k.cgroupID,
			ObservedUnixNano: agg.observedUnixNano,
		})
	}

	return &v1.Batch{
		AgentId:      s.cfg.AgentID,
		Node:         s.cfg.Node,
		Session:      s.session,
		Capability:   capStr,
		Sequence:     seq,
		Lost:         s.lost.Load(),
		Version:      batchVersion,
		SentUnixNano: time.Now().UnixNano(),
		Flows:        flows,
	}
}

func (s *Sender) recordBatchFailure(pending **v1.Batch, retries *int) {
	if *pending == nil {
		return
	}
	*retries++
	if *retries >= maxBatchRetries {
		droppedFlows := uint64(len((*pending).Flows))
		if droppedFlows > 0 {
			s.lost.Add(droppedFlows)
		}
		s.batchesDropped.Add(1)
		s.log.Warn("dropping unacknowledged batch after retry exhaustion",
			"sequence", (*pending).Sequence,
			"flows", droppedFlows,
			"retries", *retries,
		)
		*pending = nil
		*retries = 0
	}
}

func stopTimer(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}

func sleepBackoff(ctx context.Context, attempt int) error {
	d := baseBackoff
	for i := 0; i < attempt && d < maxBackoff; i++ {
		d *= 2
		if d > maxBackoff {
			d = maxBackoff
		}
	}
	half := d / 2
	jittered := half + time.Duration(randv2.Int64N(int64(half)+1))

	t := time.NewTimer(jittered)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
