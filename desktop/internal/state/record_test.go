//go:build record

package state

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

// TestRecordTurn sends one message to an existing thread, records the stream
// until the turn settles, and saves it with a fresh snapshot for the golden test.
// Use the free Replay (dev) provider on an isolated server where you can.
//
//	FCODE_TEST_PAIRING_URL=... FCODE_RECORD_THREAD=<thread id> \
//	  go test -tags record -run Record -v ./internal/state/
func TestRecordTurn(t *testing.T) {
	link, threadID := os.Getenv("FCODE_TEST_PAIRING_URL"), os.Getenv("FCODE_RECORD_THREAD")
	if link == "" || threadID == "" {
		t.Skip("set FCODE_TEST_PAIRING_URL and FCODE_RECORD_THREAD to record")
	}
	text := os.Getenv("FCODE_RECORD_MESSAGE")
	if text == "" {
		text = "Reply with exactly five words."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	target, err := auth.ParseLink(link)
	must(t, err)
	cred, err := auth.Pair(ctx, nil, target, auth.Device{Label: "fcode desktop recorder", OS: "Linux"})
	must(t, err)
	socket, err := auth.SocketURL(ctx, nil, cred)
	must(t, err)
	client, err := rpc.Dial(ctx, socket, rpc.Options{})
	must(t, err)
	defer client.Close()

	stream, err := client.Stream(ctx, SubscribeThreadRPC, map[string]any{"threadId": threadID, "requestCompletionMarker": true})
	must(t, err)
	th := NewThread(threadID)
	var frames []json.RawMessage
	take := func(wait time.Duration) bool {
		select {
		case v, ok := <-stream.C:
			if !ok {
				t.Fatalf("thread stream ended: %v", stream.Err())
			}
			frames = append(frames, v)
			must(t, th.Apply(v))
			return true
		case <-time.After(wait):
			return false
		}
	}
	for !th.Synchronized {
		if !take(30 * time.Second) {
			t.Fatal("thread never synchronized")
		}
	}

	id := session.NewID()
	_, err = client.Call(ctx, "orchestration.dispatchCommand", map[string]any{
		"type": "message.dispatch", "commandId": id, "messageId": id, "threadId": threadID,
		"text": text, "attachments": []any{}, "dispatchMode": map[string]any{"type": "start_immediately"},
		"createdBy": "user", "creationSource": "web",
	})
	must(t, err)

	started := false
	for {
		if !take(5 * time.Minute) {
			t.Fatal("turn did not settle in 5 minutes")
		}
		if th.ActiveRun() != nil {
			started = true
		} else if started {
			break
		}
	}
	// Trailing events (titles, settle bookkeeping) arrive just after the run ends.
	for take(3 * time.Second) {
	}
	stream.Cancel()

	fresh, err := client.Stream(ctx, SubscribeThreadRPC, map[string]any{"threadId": threadID})
	must(t, err)
	after := <-fresh.C
	fresh.Cancel()

	out, err := json.MarshalIndent(recording{ThreadID: threadID, Frames: frames, After: after}, "", " ")
	must(t, err)
	must(t, os.MkdirAll("testdata", 0o755))
	path := filepath.Join("testdata", "turn-"+time.Now().UTC().Format("20060102-150405")+".json")
	must(t, os.WriteFile(path, out, 0o644))
	t.Logf("recorded %d frames to %s", len(frames), path)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
