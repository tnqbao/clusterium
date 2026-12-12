package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tnqbao/clusterium/internal/model"
)

type wsMessage struct {
	Type     string          `json:"type"`
	Snapshot *model.Snapshot `json:"snapshot,omitempty"`
	Deltas   []model.Delta   `json:"deltas,omitempty"`
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	resumeEpoch, resumeAfter, err := parseStreamResume(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !s.acquireSubscriberSlot() {
		writeError(w, http.StatusServiceUnavailable, "too many stream subscribers")
		return
	}
	defer s.wsSubscribers.Add(-1)

	upgrader := websocket.Upgrader{
		CheckOrigin: checkSameOrigin,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	sendCh := make(chan wsMessage, s.sendBuffer)
	var wg sync.WaitGroup

	wg.Add(2)
	go s.runStreamReader(conn, cancel, &wg)
	go s.runStreamWriter(ctx, conn, sendCh, cancel, &wg)

	s.runStreamLoop(ctx, sendCh, resumeEpoch, resumeAfter)

	cancel()
	_ = conn.Close()
	wg.Wait()
}

func parseStreamResume(r *http.Request) (string, uint64, error) {
	q := r.URL.Query()
	epoch := strings.TrimSpace(q.Get("epoch"))
	rawAfter := strings.TrimSpace(q.Get("after"))
	if rawAfter == "" {
		return epoch, 0, nil
	}
	after, err := strconv.ParseUint(rawAfter, 10, 64)
	if err != nil {
		return "", 0, errors.New("invalid after cursor")
	}
	return epoch, after, nil
}

type streamCursor struct {
	epoch       string
	seq         uint64
	needsResync bool
}

func (s *Server) runStreamReader(conn *websocket.Conn, cancel context.CancelFunc, wg *sync.WaitGroup) {
	defer wg.Done()
	defer cancel()
	conn.SetReadLimit(maxWSReadBytes)
	_ = conn.SetReadDeadline(time.Now().Add(s.pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(s.pongWait))
	})
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (s *Server) runStreamWriter(ctx context.Context, conn *websocket.Conn, sendCh <-chan wsMessage, cancel context.CancelFunc, wg *sync.WaitGroup) {
	defer wg.Done()
	defer cancel()
	pingTicker := time.NewTicker(s.pingPeriod)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = s.writeWSControl(conn, websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
			return
		case msg := <-sendCh:
			_ = conn.SetWriteDeadline(time.Now().Add(s.writeWait))
			if err := conn.WriteJSON(msg); err != nil {
				return
			}
		case <-pingTicker.C:
			if err := s.writeWSControl(conn, websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Server) writeWSControl(conn *websocket.Conn, msgType int, data []byte) error {
	_ = conn.SetWriteDeadline(time.Now().Add(s.writeWait))
	return conn.WriteMessage(msgType, data)
}

func (s *Server) runStreamLoop(ctx context.Context, sendCh chan<- wsMessage, resumeEpoch string, resumeAfter uint64) {
	if s.store == nil {
		<-ctx.Done()
		return
	}

	cur := s.initStreamCursor(sendCh, resumeEpoch, resumeAfter)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.stepStreamCursor(sendCh, &cur)
		}
	}
}

func (s *Server) initStreamCursor(sendCh chan<- wsMessage, resumeEpoch string, resumeAfter uint64) streamCursor {
	var cur streamCursor
	if resumeEpoch == "" {
		s.enqueueSnapshot(sendCh, &cur)
		return cur
	}
	deltas, ok := s.store.Since(resumeEpoch, resumeAfter, s.deltaBatch)
	if !ok {
		s.enqueueSnapshot(sendCh, &cur)
		return cur
	}
	cur.epoch = resumeEpoch
	cur.seq = resumeAfter
	s.enqueueDeltas(sendCh, &cur, deltas)
	return cur
}

func (s *Server) stepStreamCursor(sendCh chan<- wsMessage, cur *streamCursor) {
	if cur.needsResync {
		s.enqueueSnapshot(sendCh, cur)
		return
	}
	deltas, ok := s.store.Since(cur.epoch, cur.seq, s.deltaBatch)
	if !ok {
		s.enqueueSnapshot(sendCh, cur)
		return
	}
	s.enqueueDeltas(sendCh, cur, deltas)
}

func (s *Server) enqueueSnapshot(sendCh chan<- wsMessage, cur *streamCursor) {
	if s.sendQueueFull(sendCh) {
		cur.needsResync = true
		return
	}
	snap := normalizeSnapshotSlices(s.store.Snapshot())
	if !s.enqueue(sendCh, wsMessage{Type: "snapshot", Snapshot: &snap}) {
		cur.needsResync = true
		return
	}
	cur.epoch = snap.Epoch
	cur.seq = snap.Sequence
	cur.needsResync = false
}

func (s *Server) enqueueDeltas(sendCh chan<- wsMessage, cur *streamCursor, deltas []model.Delta) {
	if len(deltas) == 0 {
		return
	}
	if !s.enqueue(sendCh, wsMessage{Type: "deltas", Deltas: deltas}) {
		cur.needsResync = true
		return
	}
	cur.seq = deltas[len(deltas)-1].Sequence
}

func (s *Server) sendQueueFull(sendCh chan<- wsMessage) bool {
	if cap(sendCh) > 0 && len(sendCh) >= cap(sendCh) {
		s.wsDrops.Add(1)
		return true
	}
	return false
}

func (s *Server) enqueue(sendCh chan<- wsMessage, msg wsMessage) bool {
	select {
	case sendCh <- msg:
		return true
	default:
		s.wsDrops.Add(1)
		return false
	}
}

func (s *Server) acquireSubscriberSlot() bool {
	for {
		cur := s.wsSubscribers.Load()
		if cur >= s.maxSubscribers {
			return false
		}
		if s.wsSubscribers.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

func checkSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if u.Host == "" || r.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}
