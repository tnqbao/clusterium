package ingest

import (
	"container/list"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	v1 "github.com/tnqbao/clusterium/api/proto/v1"
	"github.com/tnqbao/clusterium/internal/auth"
	"github.com/tnqbao/clusterium/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	protoVersion      = 1
	maxFlowsPerBatch  = 4096
	maxIDLen          = 256
	maxIPLen          = 64
	maxShortLen       = 32
	maxTokenLen       = 16384
	maxPort           = 65535
	maxPastSkew       = 24 * time.Hour
	maxFutureSkew     = 5 * time.Minute
	defaultMaxSession = 4096
	defaultSessionTTL = 15 * time.Minute
	maxActiveStreams  = 512
)

// VerifyFunc validates a bearer token for the given node and agent ID.
type VerifyFunc func(ctx context.Context, token, node, agentID string) error

// IngestFunc consumes a validated, non-duplicate agent heartbeat and its flows.
type IngestFunc func(agent model.Agent, flows []model.Flow)

// Server implements v1.TelemetryServer for clusterium-core gRPC ingestion.
type Server struct {
	v1.UnimplementedTelemetryServer

	verify          VerifyFunc
	authorize       func(context.Context, string, string, string) (func() bool, error)
	ingest          IngestFunc
	sessions        *sessionCache
	streamSlots     chan struct{}
	commitSlot      chan struct{}
	rejectedStreams atomic.Uint64
	accepted        atomic.Uint64
	gaps            atomic.Uint64
	now             func() time.Time
}

// New constructs a TelemetryServer with explicit auth verification and ingest callbacks.
func New(verify func(context.Context, string, string, string) error, ingest func(model.Agent, []model.Flow)) *Server {
	return &Server{
		verify:      verify,
		ingest:      ingest,
		sessions:    newSessionCache(defaultMaxSession, defaultSessionTTL),
		streamSlots: make(chan struct{}, maxActiveStreams),
		commitSlot:  make(chan struct{}, 1),
		now:         func() time.Time { return time.Now().UTC() },
	}
}

// NewWithCommitGuard checks authenticated local identity again at commit time.
func NewWithCommitGuard(authorize func(context.Context, string, string, string) (func() bool, error), ingest IngestFunc) *Server {
	s := New(nil, ingest)
	s.authorize = authorize
	return s
}

// Accepted returns the total number of accepted flow records.
func (s *Server) Accepted() uint64 {
	return s.accepted.Load()
}

// Gaps returns the total number of detected sequence gaps.
func (s *Server) Gaps() uint64 {
	return s.gaps.Load()
}

type streamIdentity struct {
	initialized bool
	agentID     string
	node        string
	session     string
}

func (id *streamIdentity) checkOrBind(batch *v1.Batch) error {
	if !id.initialized {
		id.initialized = true
		id.agentID = batch.AgentId
		id.node = batch.Node
		id.session = batch.Session
		return nil
	}
	if batch.AgentId != id.agentID || batch.Node != id.node || batch.Session != id.session {
		return status.Error(codes.InvalidArgument, "stream identity mismatch")
	}
	return nil
}

// StreamFlows handles bidirectional agent telemetry streams.
// RejectedStreams counts streams rejected at the global admission limit.
func (s *Server) RejectedStreams() uint64 { return s.rejectedStreams.Load() }

func (s *Server) StreamFlows(stream v1.Telemetry_StreamFlowsServer) error {
	select {
	case s.streamSlots <- struct{}{}:
		defer func() { <-s.streamSlots }()
	default:
		s.rejectedStreams.Add(1)
		return status.Error(codes.ResourceExhausted, "stream capacity exceeded")
	}
	var id streamIdentity
	ctx := stream.Context()

	for {
		batch, err := stream.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := s.processBatch(ctx, batch, &id); err != nil {
			return err
		}
		if err := stream.Send(&v1.Ack{Sequence: batch.Sequence}); err != nil {
			return err
		}
	}
}

func (s *Server) processBatch(ctx context.Context, batch *v1.Batch, id *streamIdentity) error {
	if batch == nil {
		return status.Error(codes.InvalidArgument, "empty batch")
	}
	guard, err := s.authenticateBatch(ctx, batch)
	if err != nil {
		return err
	}

	now := s.now()
	if err := validateBatch(batch, now); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if err := id.checkOrBind(batch); err != nil {
		return err
	}

	// Commit deduplication and its synchronous callback in the same order.
	// Otherwise concurrent reconnects can publish a newer heartbeat before
	// an older one, or acknowledge a duplicate before its original callback.
	select {
	case s.commitSlot <- struct{}{}:
		defer func() { <-s.commitSlot }()
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	}
	if err := ctx.Err(); err != nil {
		return status.FromContextError(err).Err()
	}
	if guard != nil && !guard() {
		return status.Error(codes.Unauthenticated, "authorization no longer valid")
	}
	dup, gap, totalLost := s.sessions.record(
		sessionKey{agentID: batch.AgentId, session: batch.Session},
		batch.Sequence,
		batch.Lost,
		now,
	)
	if gap > 0 {
		s.gaps.Add(gap)
	}
	if !dup {
		s.ingestBatch(batch, totalLost, now)
	}
	return nil
}

func (s *Server) authenticateBatch(ctx context.Context, batch *v1.Batch) (func() bool, error) {
	token, err := extractBearerToken(ctx)
	if err != nil {
		return nil, err
	}
	if !validateBoundString(batch.AgentId, maxIDLen, false) || !validateBoundString(batch.Node, maxIDLen, false) {
		return nil, status.Error(codes.InvalidArgument, "invalid agent_id or node")
	}
	var guard func() bool
	if s.authorize != nil {
		guard, err = s.authorize(ctx, token, batch.Node, batch.AgentId)
		if err == nil && guard == nil {
			err = errors.New("authorization guard not configured")
		}
	} else if s.verify != nil {
		err = s.verify(ctx, token, batch.Node, batch.AgentId)
	} else {
		return nil, status.Error(codes.Unauthenticated, "verifier not configured")
	}
	if err != nil {
		slog.Warn("telemetry batch authentication failed",
			"node", batch.Node,
			"agent_id", batch.AgentId,
			"reason", auth.FailureReason(err),
		)
		return nil, status.Error(codes.Unauthenticated, "unauthorized")
	}
	return guard, nil
}

func (s *Server) ingestBatch(batch *v1.Batch, totalLost uint64, now time.Time) {
	flows := mapFlows(batch.Node, batch.Flows)
	agent := mapAgent(batch, totalLost, now)
	s.accepted.Add(uint64(len(flows)))
	if s.ingest != nil {
		s.ingest(agent, flows)
	}
}

func extractBearerToken(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing authorization metadata")
	}
	vals := md.Get("authorization")
	if len(vals) != 1 {
		return "", status.Error(codes.Unauthenticated, "expected exactly one authorization header")
	}
	raw := vals[0]
	const prefix = "bearer "
	if len(raw) <= len(prefix) || !strings.EqualFold(raw[:len(prefix)], prefix) {
		return "", status.Error(codes.Unauthenticated, "invalid authorization scheme")
	}
	token := strings.TrimSpace(raw[len(prefix):])
	if token == "" || len(token) > maxTokenLen {
		return "", status.Error(codes.Unauthenticated, "invalid bearer token")
	}
	return token, nil
}

func validateBatch(batch *v1.Batch, now time.Time) error {
	if batch.Version != protoVersion {
		return errInvalid("unsupported version")
	}
	if !validateBoundString(batch.Session, maxIDLen, false) {
		return errInvalid("invalid session")
	}
	if !validateBoundString(batch.Capability, maxIDLen, true) {
		return errInvalid("invalid capability")
	}
	if batch.Sequence == 0 {
		return errInvalid("sequence must be nonzero")
	}
	if len(batch.Flows) > maxFlowsPerBatch {
		return errInvalid("too many flows in batch")
	}
	if !validateTime(batch.SentUnixNano, now) {
		return errInvalid("invalid sent_unix_nano")
	}
	for _, f := range batch.Flows {
		if err := validateFlow(f, now); err != nil {
			return err
		}
	}
	return nil
}

func validateFlow(f *v1.Flow, now time.Time) error {
	if f == nil {
		return errInvalid("nil flow")
	}
	if err := validateFlowEndpoints(f); err != nil {
		return err
	}
	if err := validateFlowTransport(f); err != nil {
		return err
	}
	if !validateTime(f.ObservedUnixNano, now) {
		return errInvalid("invalid observed_unix_nano")
	}
	return nil
}

func validateFlowEndpoints(f *v1.Flow) error {
	if !isValidBoundIP(f.SrcIp) {
		return errInvalid("invalid src_ip")
	}
	if !isValidBoundIP(f.DstIp) {
		return errInvalid("invalid dst_ip")
	}
	if f.BackendIp == "" {
		if f.BackendPort != 0 {
			return errInvalid("backend_port without backend_ip")
		}
		return nil
	}
	if !isValidBoundIP(f.BackendIp) {
		return errInvalid("invalid backend_ip")
	}
	return nil
}

func validateFlowTransport(f *v1.Flow) error {
	if f.Direction != "egress" && f.Direction != "ingress" {
		return errInvalid("invalid direction")
	}
	if !validateBoundString(f.Protocol, maxShortLen, false) {
		return errInvalid("invalid protocol")
	}
	if !strings.EqualFold(f.Protocol, "tcp") && !strings.EqualFold(f.Protocol, "udp") {
		return errInvalid("unsupported protocol")
	}
	if !isValidPort(f.SrcPort) || !isValidPort(f.DstPort) {
		return errInvalid("invalid tcp/udp port")
	}
	if f.BackendPort > maxPort {
		return errInvalid("backend_port out of range")
	}
	return nil
}

func isValidBoundIP(s string) bool {
	return validateBoundString(s, maxIPLen, false) && isValidIP(s)
}

func isValidPort(port uint32) bool {
	return port > 0 && port <= maxPort
}

func isValidIP(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Zone() == ""
}

func validateTime(unixNano int64, now time.Time) bool {
	if unixNano <= 0 {
		return false
	}
	t := time.Unix(0, unixNano)
	return !t.Before(now.Add(-maxPastSkew)) && !t.After(now.Add(maxFutureSkew))
}

func validateBoundString(s string, maxLen int, allowEmpty bool) bool {
	if !allowEmpty && len(s) == 0 {
		return false
	}
	if len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

func mapAgent(batch *v1.Batch, totalLost uint64, now time.Time) model.Agent {
	return model.Agent{
		ID:         batch.AgentId,
		Node:       batch.Node,
		Session:    batch.Session,
		Capability: batch.Capability,
		Lost:       totalLost,
		Sequence:   batch.Sequence,
		LastSeen:   now,
	}
}

func mapFlows(node string, in []*v1.Flow) []model.Flow {
	if len(in) == 0 {
		return nil
	}
	out := make([]model.Flow, len(in))
	for i, f := range in {
		out[i] = model.Flow{
			SrcIP:       f.SrcIp,
			DstIP:       f.DstIp,
			Protocol:    strings.ToUpper(f.Protocol),
			Direction:   f.Direction,
			Node:        node,
			BackendIP:   f.BackendIp,
			SrcPort:     f.SrcPort,
			DstPort:     f.DstPort,
			BackendPort: f.BackendPort,
			Bytes:       f.Bytes,
			Packets:     f.Packets,
			CgroupID:    f.CgroupId,
			Observed:    time.Unix(0, f.ObservedUnixNano).UTC(),
		}
	}
	return out
}

type errInvalid string

func (e errInvalid) Error() string { return string(e) }

type sessionKey struct {
	agentID string
	session string
}

type sessionState struct {
	key      sessionKey
	lastSeq  uint64
	seenMask uint64
	lost     uint64
	lastSeen time.Time
}

type sessionCache struct {
	mu      sync.Mutex
	maxCap  int
	ttl     time.Duration
	lru     *list.List
	entries map[sessionKey]*list.Element
}

func newSessionCache(maxCap int, ttl time.Duration) *sessionCache {
	return &sessionCache{
		maxCap:  maxCap,
		ttl:     ttl,
		lru:     list.New(),
		entries: make(map[sessionKey]*list.Element, maxCap),
	}
}

func (c *sessionCache) record(key sessionKey, seq, batchLost uint64, now time.Time) (dup bool, gap uint64, totalLost uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.evictExpiredLocked(now)

	elem, ok := c.entries[key]
	if !ok {
		if c.lru.Len() >= c.maxCap {
			c.evictOldestLocked()
		}
		st := &sessionState{
			key:      key,
			lastSeq:  seq,
			seenMask: 1,
			lost:     batchLost,
			lastSeen: now,
		}
		elem = c.lru.PushFront(st)
		c.entries[key] = elem
		return false, 0, st.lost
	}

	st := elem.Value.(*sessionState)
	c.lru.MoveToFront(elem)
	st.lastSeen = now

	if seq > st.lastSeq {
		shift := seq - st.lastSeq
		gap = shift - 1
		if shift >= 64 {
			st.seenMask = 1
		} else {
			st.seenMask = (st.seenMask << shift) | 1
		}
		st.lastSeq = seq
		if batchLost > st.lost {
			st.lost = batchLost
		}
		return false, gap, st.lost
	}

	diff := st.lastSeq - seq
	if diff >= 64 {
		return true, 0, st.lost
	}
	bit := uint64(1) << diff
	if (st.seenMask & bit) != 0 {
		return true, 0, st.lost
	}
	st.seenMask |= bit
	if batchLost > st.lost {
		st.lost = batchLost
	}
	return false, 0, st.lost
}

func (c *sessionCache) evictExpiredLocked(now time.Time) {
	for c.lru.Len() > 0 {
		back := c.lru.Back()
		st := back.Value.(*sessionState)
		if now.Sub(st.lastSeen) <= c.ttl {
			break
		}
		c.lru.Remove(back)
		delete(c.entries, st.key)
	}
}

func (c *sessionCache) evictOldestLocked() {
	if back := c.lru.Back(); back != nil {
		st := back.Value.(*sessionState)
		c.lru.Remove(back)
		delete(c.entries, st.key)
	}
}
