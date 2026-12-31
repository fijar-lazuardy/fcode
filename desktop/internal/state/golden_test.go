package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// recording is one real turn: the stream from subscribe to settle, then a
// fresh snapshot taken afterwards. Write one with record_test.go.
type recording struct {
	ThreadID string            `json:"threadId"`
	Frames   []json.RawMessage `json:"frames"`
	After    json.RawMessage   `json:"after"`
}

// Replaying the recorded stream must produce what the server itself reports
// after the turn. If the server's event semantics drift, this breaks.
func TestReplayedStreamMatchesFreshSnapshot(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.json")
	if len(files) == 0 {
		t.Skip("no recordings in testdata/; record one with `go test -tags record -run Record ./internal/state/`")
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var rec recording
			if err := json.Unmarshal(data, &rec); err != nil {
				t.Fatal(err)
			}
			replayed := NewThread(rec.ThreadID)
			events := 0
			for _, f := range rec.Frames {
				if err := replayed.Apply(f); err != nil {
					t.Fatalf("frame %.120s: %v", f, err)
				}
				events++
			}
			fresh := NewThread(rec.ThreadID)
			if err := fresh.Apply(rec.After); err != nil {
				t.Fatal(err)
			}
			if events < 3 {
				t.Fatalf("recording has %d frames; it does not cover a turn", events)
			}
			compareThreads(t, replayed, fresh)
		})
	}
}

func compareThreads(t *testing.T, got, want *Thread) {
	t.Helper()
	if got.Info.Title != want.Info.Title || !jsonEqual(got.Info.ModelSelection, want.Info.ModelSelection) {
		t.Errorf("thread info = %+v, want %+v", got.Info, want.Info)
	}
	if !reflect.DeepEqual(byID(got.Runs, func(r Run) string { return r.ID }), byID(want.Runs, func(r Run) string { return r.ID })) {
		t.Errorf("runs = %+v\nwant %+v", got.Runs, want.Runs)
	}
	requests := func(rs []RuntimeRequest) map[string]string {
		m := map[string]string{}
		for _, r := range rs {
			m[r.ID] = r.Status
		}
		return m
	}
	if g, w := requests(got.RuntimeRequests), requests(want.RuntimeRequests); !reflect.DeepEqual(g, w) {
		t.Errorf("runtime requests = %v, want %v", g, w)
	}
	if len(got.Visible) != len(want.Visible) {
		t.Errorf("%d visible rows, want %d", len(got.Visible), len(want.Visible))
	}
	for i := range min(len(got.Visible), len(want.Visible)) {
		g, w := got.Visible[i], want.Visible[i]
		if g.Position != w.Position || g.Visibility != w.Visibility || g.SourceItemID != w.SourceItemID {
			t.Errorf("row %d = %d/%s/%s, want %d/%s/%s", i, g.Position, g.Visibility, g.SourceItemID, w.Position, w.Visibility, w.SourceItemID)
			continue
		}
		if g.Item.Text != w.Item.Text || g.Item.Markdown != w.Item.Markdown {
			t.Errorf("row %d prose differs:\n got %q %q\nwant %q %q", i, g.Item.Text, g.Item.Markdown, w.Item.Text, w.Item.Markdown)
		}
		if !jsonEqual(g.Item.Raw, w.Item.Raw) {
			t.Errorf("row %d item differs:\n got %s\nwant %s", i, g.Item.Raw, w.Item.Raw)
		}
	}
}

func byID[T any](items []T, id func(T) string) map[string]T {
	m := make(map[string]T, len(items))
	for _, it := range items {
		m[id(it)] = it
	}
	return m
}

func jsonEqual(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
