package identity

import (
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestIdentityActiveCapacityFailsClosed(t *testing.T) {
	idx := New(4, time.Minute)
	idx.maxBindings = 2
	now := time.Now()
	pod := func(uid, ip string) model.Entity { return model.Entity{UID: uid, Kind: "Pod", IPs: []string{ip}} }
	idx.Upsert(pod("one", "10.0.0.1"), now)
	idx.Upsert(pod("two", "10.0.0.2"), now)
	if !idx.Healthy() || idx.activeBindings != 2 {
		t.Fatal("exact capacity rejected")
	}
	idx.Delete("two", now.Add(time.Second))
	idx.Upsert(pod("three", "10.0.0.3"), now.Add(time.Second))
	if !idx.Healthy() || idx.activeBindings != 2 {
		t.Fatal("delete failed to reclaim active binding")
	}
	idx.Upsert(pod("four", "10.0.0.4"), now.Add(time.Second))
	if idx.Healthy() || idx.Dropped() != 1 || idx.activeBindings != 0 || len(idx.byUID) != 0 || idx.globalHistory.len != 0 {
		t.Fatal("overflow retained incomplete inventory")
	}
	if got := idx.Resolve(model.Flow{SrcIP: "10.0.0.1"}); len(got) != 0 || idx.DroppedFlows() != 1 {
		t.Fatal("incomplete inventory must not resolve flows")
	}
	idx.Upsert(pod("five", "10.0.0.5"), now)
	if idx.Dropped() != 2 {
		t.Fatal("failed index accepted update")
	}
}

func TestIdentityRecordAndFieldCapacity(t *testing.T) {
	idx := New(4, time.Minute)
	idx.maxEntities = 1
	now := time.Now()
	idx.Upsert(model.Entity{UID: "one", Kind: "Pod"}, now)
	idx.Upsert(model.Entity{UID: "one", Kind: "Pod", IPs: []string{"10.0.0.1"}}, now)
	if !idx.Healthy() || idx.activeBindings != 1 {
		t.Fatal("replacement failed")
	}
	idx.Upsert(model.Entity{UID: "two", Kind: "Pod"}, now)
	if idx.Healthy() {
		t.Fatal("record cap exceeded")
	}
	idx = New(4, time.Minute)
	idx.Upsert(model.Entity{UID: "one", Kind: "Pod", OwnerUID: strings.Repeat("x", maxIdentityFieldBytes+1)}, now)
	if idx.Healthy() {
		t.Fatal("oversized identity accepted")
	}
}

func TestDuplicateEndpointTargetsWithinSliceAreAmbiguous(t *testing.T) {
	idx := New(4, time.Minute)
	now := time.Now()
	idx.Upsert(model.Entity{UID: "slice", Kind: "EndpointSlice", Endpoints: []model.Endpoint{
		{IP: "10.0.0.9", TargetUID: "one"},
		{IP: "10.0.0.9", TargetUID: "two"},
	}}, now)
	a, _ := findLevel(idx.Resolve(model.Flow{SrcIP: "1.1.1.1", DstIP: "10.0.0.9", Observed: now}), "pod")
	if a.To != "ip:10.0.0.9" || !strings.Contains(a.Evidence, "ambiguous_endpoint") {
		t.Fatalf("unexpected resolution: %+v", a)
	}
}
