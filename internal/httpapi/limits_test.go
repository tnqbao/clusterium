package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestSnapshotAdmissionSharedWithStreams(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	s := New(store, nil, nil, nil, 0)
	for i := 0; i < cap(s.workSlots); i++ {
		if !s.acquireWork() {
			t.Fatal("early capacity rejection")
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil))
	if rec.Code != http.StatusServiceUnavailable || s.workRejects.Load() != 1 || store.snapCalls.Load() != 0 {
		t.Fatal("snapshot request did work above capacity")
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatal("health probe blocked by snapshot capacity")
	}
	ch := make(chan wsMessage, 1)
	cur := s.initStreamCursor(ch, "", 0)
	if len(ch) != 0 || store.snapCalls.Load() != 0 {
		t.Fatal("stream bypassed shared limit")
	}
	s.releaseWork()
	s.stepStreamCursor(ch, &cur)
	if len(ch) != 1 || cur.needsResync || cur.epoch == "" {
		t.Fatal("stream did not recover")
	}
	msg := <-ch
	if msg.Snapshot == nil || !msg.reserved {
		t.Fatal("missing reserved snapshot")
	}
	s.releaseMessage(msg)
	if len(s.workSlots) != cap(s.workSlots)-1 {
		t.Fatal("reservation leaked")
	}
}

type unhealthyStore struct{ *fakeStore }

func (unhealthyStore) Healthy() bool { return false }

func TestReadinessRequiresCompleteInventory(t *testing.T) {
	base := &fakeStore{snap: sampleSnapshot()}
	for _, s := range []*Server{
		New(base, func() map[string]bool { return map[string]bool{"pods": true, "services": false} }, nil, nil, 0),
		New(unhealthyStore{base}, func() map[string]bool { return map[string]bool{"pods": true} }, nil, nil, 0),
	} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatal("incomplete inventory marked ready")
		}
	}
}

func TestFilterAndOwnerDepthBounds(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/pods?namespace="+strings.Repeat("x", maxFilterBytes+1), nil)
	if _, err := parseFilterParams(r); err == nil {
		t.Fatal("oversized filter accepted")
	}
	byUID := map[string]model.Entity{}
	first := model.Entity{UID: "first", OwnerUID: "0"}
	for i := 0; i < maxOwnerDepth+1; i++ {
		uid := fmt.Sprint(i)
		byUID[uid] = model.Entity{UID: uid, OwnerUID: fmt.Sprint(i + 1)}
	}
	if matchesWorkloadChain(first, fmt.Sprint(maxOwnerDepth+1), byUID) {
		t.Fatal("unbounded owner traversal")
	}
	byUID["0"] = model.Entity{UID: "0", OwnerUID: "0"}
	if matchesWorkloadChain(first, "not-present", byUID) {
		t.Fatal("cycle matched")
	}
}

func TestFailedEnqueueReleasesReservation(t *testing.T) {
	s := New(nil, nil, nil, nil, 0)
	ch := make(chan wsMessage, 1)
	ch <- wsMessage{Type: "blocker"}
	if !s.acquireWork() {
		t.Fatal("reservation rejected")
	}
	if s.enqueue(ch, wsMessage{reserved: true}) || len(s.workSlots) != 0 {
		t.Fatal("failed enqueue leaked reservation")
	}
}

func TestStreamKeepsReplayAndLiveFramesSeparate(t *testing.T) {
	store := &fakeStore{snap: sampleSnapshot()}
	store.snap.Sequence = 1001
	for seq := uint64(1); seq <= 1001; seq++ {
		store.deltas = append(store.deltas, model.Delta{Epoch: store.snap.Epoch, Sequence: seq})
	}
	s := New(store, nil, nil, nil, 0)
	ch := make(chan wsMessage, 1)
	cur := s.initStreamCursor(ch, store.snap.Epoch, 0)
	frame := <-ch
	if frame.Live || len(frame.Deltas) != s.deltaBatch {
		t.Fatal("first replay batch was not marked as replay")
	}
	s.releaseMessage(frame)
	// A live mutation arrives before the final historical record is replayed.
	store.snap.Sequence++
	store.deltas = append(store.deltas, model.Delta{Epoch: store.snap.Epoch, Sequence: store.snap.Sequence})
	for cur.seq < 1001 {
		s.stepStreamCursor(ch, &cur)
		frame := <-ch
		if frame.Live || len(frame.Deltas) == 0 || frame.Deltas[len(frame.Deltas)-1].Sequence > 1001 {
			t.Fatal("a replay frame crossed the frozen boundary")
		}
		s.releaseMessage(frame)
	}
	s.stepStreamCursor(ch, &cur)
	frame = <-ch
	if !frame.Live || len(frame.Deltas) != 1 || frame.Deltas[0].Sequence != 1002 {
		t.Fatal("a post-replay record was not marked as live")
	}
	s.releaseMessage(frame)
}
