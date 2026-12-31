package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The benchmarks use sizes past a heavy user's: 3 servers with 100 projects and
// 2,000 threads between them, and a thread of 5,000 items (some 20 MB on the
// wire). Compare a change with the commit before it:
//
//	go test ./internal/app -run '^$' -bench . -benchmem -count 5
const (
	benchServers  = 3
	benchProjects = 100
	benchThreads  = 2000
	benchItems    = 5000
)

type bench struct {
	tb   testing.TB
	a    *App
	w    *fakeWin
	tt   *ui.Tester
	envs []*fakeBackend
	seq  int
}

func newBench(tb testing.TB) *bench {
	store := auth.NewStore(filepath.Join(tb.TempDir(), "credentials.json"))
	for i := range benchServers {
		if err := store.Put(auth.Credential{EnvironmentID: fmt.Sprint("env-", i), Label: fmt.Sprint("box ", i), HTTPBase: "http://box:3773"}); err != nil {
			tb.Fatal(err)
		}
	}
	b := &bench{tb: tb, w: &fakeWin{}, seq: 1}
	b.a = New(Options{
		Store: store,
		// Folder without drafts: what it costs to look for changes counts too.
		DraftsDir: tb.TempDir(),
		makeBackend: func(_ auth.Credential, opts session.Options) backend {
			f := &fakeBackend{opts: opts, reply: map[string]func(map[string]any) (any, error){}}
			b.envs = append(b.envs, f)
			return f
		},
		spawn: func(fn func()) { fn() },
		after: func(time.Duration, func()) {},
	})
	if err := b.a.Start(b.w); err != nil {
		tb.Fatal(err)
	}
	for i, f := range b.envs {
		f.opts.OnState(session.State{Kind: session.Ready})
		b.send(f, state.SubscribeShellRPC, benchShell(i))
	}
	b.tt = ui.NewTester(b.a.View, 1400, 900)
	b.settle()
	tb.Cleanup(func() { b.tt.Close(); b.a.Stop() })
	return b
}

func (b *bench) send(f *fakeBackend, tag string, raw json.RawMessage) {
	b.tb.Helper()
	for i := len(f.subs) - 1; i >= 0; i-- {
		if s := f.subs[i]; s.tag == tag && !s.closed {
			if err := s.onValue(raw); err != nil {
				b.tb.Fatal(err)
			}
			return
		}
	}
	b.tb.Fatalf("no open %s subscription", tag)
}

// settle runs what was posted, as the main thread does before a frame, and
// draws one.
func (b *bench) settle() {
	for len(b.w.pending) > 0 {
		fns := b.w.pending
		b.w.pending = nil
		for _, fn := range fns {
			fn()
		}
	}
	b.tt.Frame()
}

func (b *bench) open(thread string) {
	b.a.do(func() { b.a.choose(itemID("thread", "env-0", thread)) })()
	b.settle()
}

func (b *bench) event(typ string, payload any) json.RawMessage {
	b.seq++
	return mustJSON(map[string]any{"kind": "event", "sequence": b.seq,
		"event": map[string]any{"type": typ, "threadId": "t0-0", "payload": payload}})
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func benchTime(minutesAgo int) string {
	return time.Now().Add(-time.Duration(minutesAgo) * time.Minute).UTC().Format(time.RFC3339)
}

func benchThread(env, i int) map[string]any {
	th := map[string]any{
		"id": fmt.Sprintf("t%d-%d", env, i), "projectId": fmt.Sprint("p", env, "-", i%(benchProjects/benchServers)),
		"title": fmt.Sprintf("Fix the flaky upload in module %d", i), "status": "idle", "createdAt": benchTime(i*60 + 60), "updatedAt": benchTime(i * 60),
		"modelSelection": map[string]any{"instanceId": "claude", "model": "opus"}, "providerInstanceId": "claude",
		"branch": fmt.Sprint("fix/upload-", i), "worktreePath": fmt.Sprint("/home/u/work/upload-", i),
		"latestRunCompletedAt": benchTime(i * 60), "lastVisitedAt": benchTime(i*60 + i%5 - 2), "latestRunId": fmt.Sprint("r", i),
	}
	switch {
	case i%200 == 0:
		th["pinnedAt"] = benchTime(i)
	case i%5 == 1: // a subagent of the thread before it
		th["lineage"] = map[string]any{"parentThreadId": fmt.Sprintf("t%d-%d", env, i-1), "relationshipToParent": "subagent"}
	case i%5 == 2:
		th["archivedAt"] = benchTime(i)
	case i%2 == 0:
		th["settledAt"] = benchTime(i)
	case i%50 == 3:
		th["activeRunId"], th["status"] = "r", "running"
	}
	return th
}

func benchShell(env int) json.RawMessage {
	var projects, threads []any
	for i := range benchProjects / benchServers {
		projects = append(projects, map[string]any{"id": fmt.Sprint("p", env, "-", i), "title": fmt.Sprint("Project ", i), "workspaceRoot": fmt.Sprint("/home/u/work/p", i)})
	}
	for i := range benchThreads / benchServers {
		threads = append(threads, benchThread(env, i))
	}
	return mustJSON(map[string]any{"kind": "snapshot", "snapshot": map[string]any{"snapshotSequence": 1, "projects": projects, "threads": threads}})
}

const benchReplyPart = `## Why the upload fails

The client retries **before** the server closed the first request, so both write to ` + "`uploads/tmp`" + `. That shows as:

| Step | Client | Server |
| --- | --- | --- |
| 1 | sends the file | writes a part |
| 2 | times out | still writes |

` + "```go\nfunc (s *Server) upload(w http.ResponseWriter, r *http.Request) error {\n\tf, err := os.CreateTemp(s.dir, \"upload-*\")\n\tif err != nil {\n\t\treturn fmt.Errorf(\"make a file: %w\", err)\n\t}\n\tdefer f.Close()\n\t_, err = io.Copy(f, r.Body)\n\treturn err\n}\n```" + `

- The [first request](https://example.com/one) keeps its file open.
- The second one truncates it, *without* an error.

`

func benchReply(size int) string {
	return strings.Repeat(benchReplyPart, size/len(benchReplyPart)+1)[:size]
}

// benchItem has the mix and the sizes of a real thread: mostly commands and
// thoughts, tool results up to the 16 KB the server streams.
func benchItem(i int) map[string]any {
	it := map[string]any{"id": fmt.Sprint("i", i), "threadId": "t0-0", "runId": fmt.Sprint("r", i/100), "nodeId": fmt.Sprint("n", i),
		"providerThreadId": "pt1", "providerTurnId": "pu1", "ordinal": i, "status": "completed", "title": nil,
		"startedAt": benchTime(benchItems - i), "completedAt": benchTime(benchItems - i), "updatedAt": benchTime(benchItems - i)}
	switch i % 10 {
	case 0:
		it["type"], it["text"], it["messageId"] = "assistant_message", benchReply(1500+i%7*3000), fmt.Sprint("m", i)
	case 1, 2, 3, 4:
		it["type"], it["input"] = "command_execution", fmt.Sprintf("go test ./internal/module%d/... -run Upload", i)
		it["output"], it["exitCode"] = strings.Repeat("--- FAIL: TestUpload (0.01s)\n    upload_test.go:42: got 3, want 4\n", 1+i%4*20), i%3/2
	case 5, 6:
		it["type"], it["text"] = "reasoning", "The upload is retried before the first one ends. "+strings.Repeat("Look at the client next. ", i%30)
	case 7:
		it["type"], it["toolName"], it["input"] = "dynamic_tool", "mcp__files__read", map[string]any{"path": fmt.Sprint("internal/module", i, ".go")}
		it["output"] = []any{map[string]any{"type": "text", "text": strings.Repeat("\tif err != nil {\n\t\treturn err\n\t}\n", i%5*90)}}
	case 8:
		it["type"], it["fileName"] = "file_change", fmt.Sprintf("internal/module%d.go", i)
		it["diffStr"] = "@@ -1,4 +1,40 @@\n" + strings.Repeat("-old line of code\n+new line of code\n", 40)
	case 9:
		it["type"], it["text"], it["messageId"], it["createdBy"] = "user_message", fmt.Sprintf("Look at module %d too, please.", i), fmt.Sprint("m", i), "user"
		if i%100 != 99 {
			it["type"], it["pattern"] = "file_search", "upload"
		}
	}
	return it
}

func benchSnapshot(n int, id string) json.RawMessage {
	var items, rows, runs, messages []any
	for i := range n {
		it := benchItem(i)
		items = append(items, it)
		rows = append(rows, map[string]any{"position": i, "visibility": "local", "sourceThreadId": id, "sourceItemId": it["id"], "item": it})
		if it["messageId"] != nil {
			messages = append(messages, map[string]any{"id": it["messageId"], "role": strings.TrimSuffix(it["type"].(string), "_message"), "text": it["text"], "attachments": []any{}})
		}
		if i%100 == 0 {
			runs = append(runs, map[string]any{"id": fmt.Sprint("r", i/100), "ordinal": i/100 + 1, "status": "completed", "startedAt": benchTime(1)})
		}
	}
	if n > 0 {
		runs[len(runs)-1].(map[string]any)["status"] = "running"
	}
	return mustJSON(map[string]any{"kind": "snapshot", "snapshotSequence": 1, "projection": map[string]any{
		"thread": map[string]any{"id": id, "title": "Long thread"}, "runs": runs, "attempts": []any{}, "runtimeRequests": []any{},
		"turnItems": items, "visibleTurnItems": rows, "messages": messages, "plans": []any{},
	}})
}

func (b *bench) openLong() {
	b.open("t0-0")
	b.send(b.envs[0], state.SubscribeThreadRPC, benchSnapshot(benchItems, "t0-0"))
	b.settle()
}

func BenchmarkStart(b *testing.B) {
	for b.Loop() {
		newBench(b)
	}
}

// BenchmarkChanged is any change of the state that alters nothing on screen.
func BenchmarkChanged(b *testing.B) {
	n := newBench(b)
	n.openLong()
	b.ResetTimer()
	for b.Loop() {
		n.a.changed()
		n.tt.Frame()
	}
}

// BenchmarkStreamToken is an update of a 20 KB reply being written.
func BenchmarkStreamToken(b *testing.B) {
	n := newBench(b)
	n.openLong()
	full := benchReply(20_000)
	at := 0
	for b.Loop() {
		b.StopTimer()
		at = (at + 12) % 2000
		it := benchItem(10)
		it["id"], it["ordinal"], it["streaming"], it["status"], it["text"] = "live", benchItems, true, "running", full[:18_000+at]
		raw := n.event("turn-item.updated", it)
		b.StartTimer()
		n.send(n.envs[0], state.SubscribeThreadRPC, raw)
		n.settle()
	}
}

func BenchmarkShellUpdate(b *testing.B) {
	n := newBench(b)
	n.openLong()
	for b.Loop() {
		b.StopTimer()
		n.seq++
		th := benchThread(1, 3)
		th["updatedAt"] = benchTime(0)
		raw := mustJSON(map[string]any{"kind": "thread.updated", "location": "active", "sequence": n.seq, "thread": th})
		b.StartTimer()
		n.send(n.envs[1], state.SubscribeShellRPC, raw)
		n.settle()
	}
}

func BenchmarkOpenLongThread(b *testing.B) {
	n := newBench(b)
	raw := benchSnapshot(benchItems, "t0-0")
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		b.StopTimer()
		n.open("t0-1")
		delete(n.a.envs[0].threads, "t0-0")
		b.StartTimer()
		n.open("t0-0")
		n.send(n.envs[0], state.SubscribeThreadRPC, raw)
		n.settle()
	}
}

func BenchmarkSwitchThread(b *testing.B) {
	n := newBench(b)
	n.openLong()
	n.open("t0-3")
	n.send(n.envs[0], state.SubscribeThreadRPC, benchSnapshot(200, "t0-3"))
	n.settle()
	for b.Loop() {
		n.open("t0-0")
		n.open("t0-3")
	}
}

func BenchmarkType(b *testing.B) {
	n := newBench(b)
	n.openLong()
	n.a.refs.composer.Focus()
	i := 0
	for b.Loop() {
		if i++; i%80 == 0 {
			b.StopTimer()
			n.a.draft("env-0/t0-0").Set("")
			b.StartTimer()
		}
		n.tt.Type("a")
	}
}

func BenchmarkPaletteType(b *testing.B) {
	n := newBench(b)
	n.openLong()
	n.a.do(func() { n.a.run(CmdPalette) })()
	n.settle()
	i := 0
	for b.Loop() {
		if i++; i%2 == 0 {
			n.tt.Key(0, ui.KeyBackspace)
		} else {
			n.tt.Type("u")
		}
	}
}

// TestMemoryReport prints what is held; run it with LOKAL_MEMORY=1.
func TestMemoryReport(t *testing.T) {
	if os.Getenv("LOKAL_MEMORY") == "" {
		t.Skip()
	}
	var b *bench
	held := func(what string) {
		if b != nil { // the fake's closed streams would keep their threads
			b.envs[0].subs = slices.DeleteFunc(b.envs[0].subs, func(s *fakeSub) bool { return s.closed })
		}
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%-40s %6.1f MB", what, float64(m.HeapAlloc)/(1<<20))
	}
	held("empty process")
	b = newBench(t)
	held("sidebar")
	raw := benchSnapshot(benchItems, "t0-0")
	t.Logf("snapshot on the wire %.1f MB", float64(len(raw))/(1<<20))
	b.open("t0-0")
	b.send(b.envs[0], state.SubscribeThreadRPC, raw)
	raw = nil
	b.settle()
	held("long thread open")
	b.open("t0-3")
	b.send(b.envs[0], state.SubscribeThreadRPC, benchSnapshot(0, "t0-3"))
	b.settle()
	held("long thread left, cached")
	for i := range 10 {
		b.open(fmt.Sprint("t0-", 10+i))
	}
	held("10 more threads later")

	photo := benchPhoto(t)
	held("12 MP photo, its file")
	at := makeImageAttachment("photo.jpg", "image/jpeg", photo)
	if at.thumb == nil {
		t.Fatal("no thumbnail")
	}
	held("its composer thumbnail")
	runtime.KeepAlive(at)
	runtime.KeepAlive(photo)
	at, photo = attachment{}, nil

	server := newPictureServer(t, shownPixels)
	server.serve(b.a, b.envs[0])
	held("before timeline images")
	var shown []*cachedImage
	for i := range 40 {
		shown = append(shown, b.a.holdImage(b.a.envs[0], imageRef{env: "env-0", id: fmt.Sprint("att-", i)}))
		b.settle()
	}
	held("40 timeline images shown")
	for _, st := range shown {
		b.a.letImageGo(st)
	}
	shown = nil
	held("40 timeline images let go")
}

// benchPhoto is a JPEG of 12 megapixels, as a phone takes.
func benchPhoto(tb testing.TB) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4000, 3000))
	for i := range img.Pix {
		img.Pix[i] = byte(i / 16000)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}
