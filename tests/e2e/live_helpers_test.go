package e2e

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/tnqbao/clusterium/internal/model"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

type scriptedLister struct {
	pages []*unstructured.UnstructuredList
	opts  []metav1.ListOptions
}

func (s *scriptedLister) List(_ context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	s.opts = append(s.opts, opts)
	if len(s.pages) == 0 {
		return nil, errors.New("unexpected page request")
	}
	page := s.pages[0]
	s.pages = s.pages[1:]
	return page, nil
}

func testList(version, next string, ids ...string) *unstructured.UnstructuredList {
	page := &unstructured.UnstructuredList{}
	page.SetResourceVersion(version)
	page.SetContinue(next)
	for _, id := range ids {
		obj := unstructured.Unstructured{}
		obj.SetUID(types.UID(id))
		page.Items = append(page.Items, obj)
	}
	return page
}

func TestLiveListPagination(t *testing.T) {
	client := &scriptedLister{pages: []*unstructured.UnstructuredList{testList("1", "next", "first"), testList("1", "", "second")}}
	var ids []string
	err := visitLiveObjects(t.Context(), client, func(u *unstructured.Unstructured) { ids = append(ids, string(u.GetUID())) })
	if err != nil || strings.Join(ids, ",") != "first,second" {
		t.Fatalf("pagination ids=%v err=%v", ids, err)
	}
	if len(client.opts) != 2 || client.opts[0].Limit != 32 || client.opts[1].Continue != "next" {
		t.Fatalf("unexpected requests: %+v", client.opts)
	}
}

func TestLiveListRejectsInvalidPages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pages []*unstructured.UnstructuredList
		want  string
	}{
		{"changed resource version", []*unstructured.UnstructuredList{testList("1", "next"), testList("2", "")}, "resource version"},
		{"repeated continuation", []*unstructured.UnstructuredList{testList("1", "next"), testList("1", "next")}, "did not advance"},
		{"missing resource version", []*unstructured.UnstructuredList{testList("", "")}, "resource version"},
		{"oversized page", []*unstructured.UnstructuredList{{Items: make([]unstructured.Unstructured, 33)}}, "capacity"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "oversized page" {
				tc.pages[0].SetResourceVersion("1")
			}
			err := visitLiveObjects(t.Context(), &scriptedLister{pages: tc.pages}, func(*unstructured.Unstructured) {})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v, want %q", err, tc.want)
			}
		})
	}
}

func TestLiveReadDeadlineRespectsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if got := liveReadDeadline(ctx, time.Minute); !got.Equal(deadline) {
		t.Fatalf("deadline=%v, want %v", got, deadline)
	}
}

func TestLiveResponseRead(t *testing.T) {
	body, err := readLiveResponse(strings.NewReader("test"))
	if err != nil || string(body) != "test" {
		t.Fatalf("body=%q err=%v", body, err)
	}
	_, err = readLiveResponse(errorReader{})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err=%v", err)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestSnapshotRejectsDuplicateUID(t *testing.T) {
	snap := model.Snapshot{Entities: []model.Entity{{UID: "duplicate"}, {UID: "duplicate"}}}
	if _, err := indexSnapshotEntities(snap, nil); err == nil || !strings.Contains(err.Error(), "duplicate snapshot") {
		t.Fatalf("err=%v", err)
	}
}
