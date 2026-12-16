package httpapi

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/tnqbao/clusterium/internal/model"
)

func TestParseListLimit(t *testing.T) {
	for _, tt := range []struct {
		name    string
		query   string
		want    int
		wantErr bool
	}{
		{name: "missing", want: defaultListLimit},
		{name: "blank", query: "?limit=+", want: defaultListLimit},
		{name: "zero", query: "?limit=0", want: defaultListLimit},
		{name: "trimmed", query: "?limit=+7+", want: 7},
		{name: "at cap", query: "?limit=1000", want: maxListLimit},
		{name: "above cap", query: "?limit=5000", want: maxListLimit},
		{name: "negative", query: "?limit=-1", wantErr: true},
		{name: "not an integer", query: "?limit=abc", wantErr: true},
		{name: "overflow", query: "?limit=999999999999999999999999999", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			params, err := parseFilterParams(httptest.NewRequest(http.MethodGet, "/api/v1/pods"+tt.query, nil))
			if (err != nil) != tt.wantErr || (!tt.wantErr && params.limit != tt.want) {
				t.Fatalf("limit = %d, error = %v; want limit %d, want error %v", params.limit, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestPaginateOwnsItemsAndReturnsEmptySlice(t *testing.T) {
	items := []int{1, 2, 3}
	page := paginate(items, 1, 1)
	if !slices.Equal(page.Items, []int{2}) || page.Total != 3 || page.Offset != 1 || page.Limit != 1 {
		t.Fatalf("unexpected page: %+v", page)
	}
	page.Items[0] = 99
	if items[1] != 2 {
		t.Fatal("page aliases the input")
	}

	empty := paginate(items, 4, 1)
	if empty.Items == nil || len(empty.Items) != 0 || empty.Total != 3 || empty.Offset != 4 || empty.Limit != 1 {
		t.Fatalf("unexpected out-of-range page: %+v", empty)
	}
}

func TestFilterFlowsIndexesOnlyNeededEndpoints(t *testing.T) {
	snap := model.Snapshot{
		Entities: []model.Entity{
			{UID: "pod", Namespace: "ns", OwnerUID: "rs"},
			{UID: "rs", OwnerUID: "deploy"},
			{UID: "deploy", Name: "web"},
		},
		Flows: []model.Aggregate{
			{Key: "with-pod", From: "external", To: "pod", Flow: model.Flow{Protocol: "TCP"}},
			{Key: "external-only", From: "external", To: "other", Flow: model.Flow{Protocol: "TCP"}},
		},
	}
	if got := filterFlows(snap, filterParams{typ: "tcp"}); len(got) != 2 {
		t.Fatalf("protocol filter unexpectedly required known endpoints: %+v", got)
	}
	if got := filterFlows(snap, filterParams{namespace: "ns", workload: "web"}); len(got) != 1 || got[0].Key != "with-pod" {
		t.Fatalf("endpoint filter did not follow workload chain: %+v", got)
	}
}
