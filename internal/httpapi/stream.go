package httpapi

import (
	"context"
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
	q := r.URL.Query()
	resumeEpoch := strings.TrimSpace(q.Get("epoch"))
	var resumeAfter uint64
	if rawAfter := strings.TrimSpace(q.Get("after")); rawAfter != "" {
		v, err := strconv.ParseUint(rawAfter, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid after cursor")
			return
		}
		resumeAfter = v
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

	// Reader consumes pongs/close frames and cancels ctx when the peer disconnects.
	wg.Add(1)
	go func() {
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
	}()

	// Writer owns all writes to conn with bounded write deadlines and ping heartbeats.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer cancel()
		pingTicker := time.NewTicker(s.pingPeriod)
		defer pingTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				_ = conn.SetWriteDeadline(time.Now().Add(s.writeWait))
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
				return
			case msg := <-sendCh:
				_ = conn.SetWriteDeadline(time.Now().Add(s.writeWait))
				if err := conn.WriteJSON(msg); err != nil {
					return
				}
			case <-pingTicker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(s.writeWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	s.runStreamLoop(ctx, sendCh, resumeEpoch, resumeAfter)

	cancel()
	_ = conn.Close()
	wg.Wait()
}

func (s *Server) runStreamLoop(ctx context.Context, sendCh chan<- wsMessage, resumeEpoch string, resumeAfter uint64) {
	if s.store == nil {
		<-ctx.Done()
		return
	}

	var curEpoch string
	var curSeq uint64
	var dropResync bool

	enqueue := func(msg wsMessage) bool {
		select {
		case sendCh <- msg:
			return true
		default:
			s.wsDrops.Add(1)
			return false
		}
	}

	if resumeEpoch != "" {
		if deltas, ok := s.store.Since(resumeEpoch, resumeAfter, s.deltaBatch); ok {
			curEpoch = resumeEpoch
			curSeq = resumeAfter
			if len(deltas) > 0 {
				if enqueue(wsMessage{Type: "deltas", Deltas: deltas}) {
					curSeq = deltas[len(deltas)-1].Sequence
				} else {
					dropResync = true
				}
			}
		} else {
			snap := normalizeSnapshotSlices(s.store.Snapshot())
			if enqueue(wsMessage{Type: "snapshot", Snapshot: &snap}) {
				curEpoch = snap.Epoch
				curSeq = snap.Sequence
			} else {
				dropResync = true
			}
		}
	} else {
		snap := normalizeSnapshotSlices(s.store.Snapshot())
		if enqueue(wsMessage{Type: "snapshot", Snapshot: &snap}) {
			curEpoch = snap.Epoch
			curSeq = snap.Sequence
		} else {
			dropResync = true
		}
	}

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if dropResync {
				snap := normalizeSnapshotSlices(s.store.Snapshot())
				if enqueue(wsMessage{Type: "snapshot", Snapshot: &snap}) {
					curEpoch = snap.Epoch
					curSeq = snap.Sequence
					dropResync = false
				}
				continue
			}

			deltas, ok := s.store.Since(curEpoch, curSeq, s.deltaBatch)
			if !ok {
				snap := normalizeSnapshotSlices(s.store.Snapshot())
				if enqueue(wsMessage{Type: "snapshot", Snapshot: &snap}) {
					curEpoch = snap.Epoch
					curSeq = snap.Sequence
				} else {
					dropResync = true
				}
				continue
			}

			if len(deltas) > 0 {
				if enqueue(wsMessage{Type: "deltas", Deltas: deltas}) {
					curSeq = deltas[len(deltas)-1].Sequence
				} else {
					dropResync = true
				}
			}
		}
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
