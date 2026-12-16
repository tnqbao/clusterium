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
	"math"
	randv2 "math/rand/v2"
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
	// CapturePaused marks an agent which has detached its eBPF capture.
	CapturePaused = "paused"

	defaultMaxKeys        = 4096
	defaultInterval       = 5 * time.Second
	dialTimeout           = 5 * time.Second
	credentialReadTimeout = 5 * time.Second
	ackTimeout            = 5 * time.Second
	baseBackoff           = 50 * time.Millisecond
	maxBackoff            = 5 * time.Second
	maxBatchRetries       = 5
	batchVersion          = 1
	maxCABytes            = 1 << 20
	maxTokenBytes         = 16384
	maxIdentityBytes      = 256
	maxIPBytes            = 64
	maxProtocolBytes      = 32
	maxDirectionBytes     = 16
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

	// Only Run owns these channels. A stalled refresh cannot consume the
	// independent reconnect slot; each slot retains its read until done.
	tokenRead         <-chan tokenReadResult
	tokenReadObsolete bool
	connectTokenRead  <-chan tokenReadResult
	running           atomic.Bool
	lost              atomic.Uint64
	flowsAggregated   atomic.Uint64
	batchesSent       atomic.Uint64
	batchesAcked      atomic.Uint64
	batchesDropped    atomic.Uint64
	reconnects        atomic.Uint64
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

	caPEM, err := readBoundedFile(cfg.CAFile, maxCABytes)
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
	if len(f.SrcIP) > maxIPBytes || len(f.DstIP) > maxIPBytes || len(f.BackendIP) > maxIPBytes ||
		len(f.Protocol) > maxProtocolBytes || len(f.Direction) > maxDirectionBytes {
		s.Lost(1)
		return
	}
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

	observed := f.Observed
	if observed.IsZero() {
		observed = time.Now()
	}
	obsNano := observed.UnixNano()

	s.mu.Lock()
	defer s.mu.Unlock()

	if agg, ok := s.flows[key]; ok {
		if f.Bytes > math.MaxUint64-agg.bytes || f.Packets > math.MaxUint64-agg.packets {
			s.Lost(1)
			return
		}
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
	if len(cap) > maxIdentityBytes {
		s.capability = "unknown"
	} else {
		s.capability = cap
	}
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
	if ctx == nil {
		return errors.New("sender: nil context")
	}
	if !s.running.CompareAndSwap(false, true) {
		return errors.New("sender: already running")
	}
	defer s.running.Store(false)
	var (
		pending   pendingBatch
		attempt   int
		nextToken string
	)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		token := nextToken
		nextToken = ""
		var err error
		if token == "" {
			token, err = s.awaitToken(ctx)
		}
		var conn *grpc.ClientConn
		if err == nil {
			conn, err = s.dial(ctx, token)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.log.Warn("sender dial failed", "error", err, "attempt", attempt+1)
			s.recordBatchFailure(&pending)
			if err := sleepBackoff(ctx, attempt); err != nil {
				return err
			}
			attempt++
			s.reconnects.Add(1)
			continue
		}

		acked, rotatedToken, streamErr := s.runStream(ctx, conn, token, &pending)
		nextToken = rotatedToken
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

type tokenReadResult struct {
	token string
	err   error
}

// Each of the two caller-owned slots may start only one outstanding read.
// A buffered result allows a read to complete after Run has been canceled.
func (s *Sender) startTokenRead() <-chan tokenReadResult {
	result := make(chan tokenReadResult, 1)
	go func() {
		token, err := s.readToken()
		result <- tokenReadResult{token: token, err: err}
	}()
	return result
}

func (s *Sender) requestTokenRead() {
	if s.tokenRead == nil {
		s.tokenRead = s.startTokenRead()
		s.tokenReadObsolete = false
	}
}

func (s *Sender) invalidateTokenRefresh() {
	if s.tokenRead != nil {
		s.tokenReadObsolete = true
	}
}

func (s *Sender) awaitToken(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, credentialReadTimeout)
	defer cancel()
	// Reconnect must not consume a refresh that predates stream failure.
	s.invalidateTokenRefresh()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.connectTokenRead == nil {
		s.connectTokenRead = s.startTokenRead()
	}
	select {
	case <-ctx.Done():
		// Preserve a slow but potentially usable result across wait deadlines.
		return "", ctx.Err()
	case read := <-s.connectTokenRead:
		s.connectTokenRead = nil
		return read.token, read.err
	}
}

// Poll independently of the batch ticker, with a small lower bound to avoid
// excessive filesystem reads on aggressively configured batch intervals.
func credentialRefreshInterval(batchInterval time.Duration) time.Duration {
	return min(time.Second, max(20*time.Millisecond, batchInterval/2))
}

func (s *Sender) readToken() (string, error) {
	rawToken, err := readBoundedFile(s.cfg.TokenFile, maxTokenBytes+1)
	if err != nil {
		return "", fmt.Errorf("read token file: %w", err)
	}
	token := strings.TrimSpace(string(rawToken))
	if token == "" || len(token) > maxTokenBytes {
		return "", errors.New("token file is empty or exceeds limit")
	}

	return token, nil
}

func (s *Sender) dial(ctx context.Context, token string) (*grpc.ClientConn, error) {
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

type pendingBatch struct {
	batch   *v1.Batch
	retries int
	due     bool
}

func (p *pendingBatch) clear() {
	p.batch = nil
	p.retries = 0
	p.due = false
}

type recvResult struct {
	ack *v1.Ack
	err error
}

func startRecvLoop(ctx context.Context, stream v1.Telemetry_StreamFlowsClient) (<-chan recvResult, <-chan struct{}) {
	recvCh := make(chan recvResult, 1)
	recvDone := make(chan struct{})
	go func() {
		defer close(recvDone)
		for {
			ack, err := stream.Recv()
			select {
			case recvCh <- recvResult{ack: ack, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return recvCh, recvDone
}

func (s *Sender) runStream(ctx context.Context, conn *grpc.ClientConn, token string, pending *pendingBatch) (bool, string, error) {
	streamCtx, streamCancel := context.WithCancel(ctx)
	client := v1.NewTelemetryClient(conn)
	stream, err := client.StreamFlows(streamCtx)
	if err != nil {
		streamCancel()
		s.recordBatchFailure(pending)
		return false, "", err
	}

	recvCh, recvDone := startRecvLoop(streamCtx, stream)
	defer func() {
		streamCancel()
		<-recvDone
	}()

	ackTimer := time.NewTimer(ackTimeout)
	stopTimer(ackTimer)
	defer ackTimer.Stop()

	// Only drain the aggregation map after the new stream opens.
	if pending.due && pending.batch == nil {
		pending.batch = s.buildBatch()
		pending.retries = 0
		pending.due = false
	}
	if err := s.sendPendingBatch(stream, streamCancel, ackTimer, pending); err != nil {
		return false, "", err
	}

	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	refreshTicker := time.NewTicker(credentialRefreshInterval(s.cfg.Interval))
	defer refreshTicker.Stop()
	defer s.invalidateTokenRefresh()

	ackedAny := false
	var nextToken string
	s.requestTokenRead()
	for {
		select {
		case <-ctx.Done():
			_ = stream.CloseSend()
			return ackedAny, "", ctx.Err()

		case res := <-recvCh:
			acked, err := s.handleRecvResult(res, ackTimer, pending)
			if err != nil {
				return ackedAny, "", err
			}
			if acked {
				ackedAny = true
				if nextToken != "" && nextToken != token {
					pending.due = true
					return ackedAny, nextToken, nil
				}
			}

		case <-ackTimer.C:
			if err := s.handleAckTimeout(pending); err != nil {
				return ackedAny, "", err
			}

		case result := <-s.tokenRead:
			s.tokenRead = nil
			if s.tokenReadObsolete {
				s.requestTokenRead()
				continue
			}
			if result.err != nil {
				// A failed refresh does not invalidate the current token.
				// Core continues to authenticate each batch.
				s.log.Warn("sender token refresh failed", "error", result.err)
				continue
			}
			nextToken = result.token
			if pending.batch == nil && nextToken != token {
				pending.due = true
				return ackedAny, nextToken, nil
			}
		case <-refreshTicker.C:
			s.requestTokenRead()
		case <-ticker.C:
			// gRPC metadata is immutable for an open stream. Carry the
			// due batch into the replacement stream without waiting
			// another interval, preserving session and sequence.
			if pending.batch == nil && nextToken != "" && nextToken != token {
				pending.due = true
				return ackedAny, nextToken, nil
			}
			if err := s.sendNextBatch(stream, streamCancel, ackTimer, pending); err != nil {
				return ackedAny, "", err
			}
		}
	}
}

func (s *Sender) sendPendingBatch(stream v1.Telemetry_StreamFlowsClient, streamCancel context.CancelFunc, ackTimer *time.Timer, pending *pendingBatch) error {
	if pending.batch == nil {
		return nil
	}
	s.batchesSent.Add(1)
	if err := sendWithDeadline(stream, pending.batch, streamCancel, ackTimeout); err != nil {
		s.recordBatchFailure(pending)
		return err
	}
	stopTimer(ackTimer)
	ackTimer.Reset(ackTimeout)
	return nil
}

func (s *Sender) sendNextBatch(stream v1.Telemetry_StreamFlowsClient, streamCancel context.CancelFunc, ackTimer *time.Timer, pending *pendingBatch) error {
	if pending.batch != nil {
		return nil
	}
	pending.batch = s.buildBatch()
	pending.retries = 0
	return s.sendPendingBatch(stream, streamCancel, ackTimer, pending)
}

func (s *Sender) handleRecvResult(res recvResult, ackTimer *time.Timer, pending *pendingBatch) (bool, error) {
	if res.err != nil {
		s.recordBatchFailure(pending)
		return false, res.err
	}
	if pending.batch != nil && res.ack != nil && res.ack.Sequence == pending.batch.Sequence {
		stopTimer(ackTimer)
		s.batchesAcked.Add(1)
		pending.clear()
		return true, nil
	}
	return false, nil
}

func (s *Sender) handleAckTimeout(pending *pendingBatch) error {
	if pending.batch == nil {
		return nil
	}
	s.recordBatchFailure(pending)
	return errors.New("ack timeout")
}

func (s *Sender) buildBatch() *v1.Batch {
	s.mu.Lock()
	s.sequence++
	seq := s.sequence
	capStr := s.capability
	drained := s.flows
	// Finish delivering pre-pause observations before acknowledging the pause.
	if capStr == CapturePaused && len(drained) > 0 {
		capStr = "draining"
	}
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

func (s *Sender) recordBatchFailure(pending *pendingBatch) {
	if pending.batch == nil {
		return
	}
	pending.retries++
	if pending.retries >= maxBatchRetries {
		droppedFlows := uint64(len(pending.batch.Flows))
		if droppedFlows > 0 {
			s.lost.Add(droppedFlows)
		}
		s.batchesDropped.Add(1)
		s.log.Warn("dropping unacknowledged batch after retry exhaustion",
			"sequence", pending.batch.Sequence,
			"flows", droppedFlows,
			"retries", pending.retries,
		)
		pending.clear()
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
