//go:build integration

package auth

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
)

// Run against an isolated server (never the live ~/.lokal, ~/.fcode or ~/.t3 state):
//
//	LOKAL_TEST_PAIRING_URL="$(node apps/server/src/bin.ts pair --base-dir <scratch> ...)" \
//	  go test -tags integration ./internal/auth/
func TestPairAndSubscribeAgainstRealServer(t *testing.T) {
	link := os.Getenv("LOKAL_TEST_PAIRING_URL")
	if link == "" {
		t.Skip("LOKAL_TEST_PAIRING_URL is unset; pair with an isolated server to run this")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	target, err := ParseLink(link)
	if err != nil {
		t.Fatal(err)
	}
	cred, err := Pair(ctx, nil, target, Device{Label: "Lokal desktop integration test", OS: "Linux"})
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(t.TempDir() + "/credentials.json")
	if err := store.Put(cred); err != nil {
		t.Fatal(err)
	}

	socket, err := SocketURL(ctx, nil, cred)
	if err != nil {
		t.Fatal(err)
	}
	client, err := rpc.Dial(ctx, socket, rpc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	config, err := client.Stream(ctx, "subscribeServerConfig", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer config.Cancel()
	select {
	case raw, ok := <-config.C:
		if !ok {
			t.Fatalf("config stream ended: %v", config.Err())
		}
		var first struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &first); err != nil || first.Type != "snapshot" {
			t.Fatalf("first config event = %.200s", raw)
		}
	case <-ctx.Done():
		t.Fatal("no server config snapshot")
	}

	// A ticket is single-use per connect; a second mint must also work.
	if _, err := SocketURL(ctx, nil, cred); err != nil {
		t.Fatalf("second ticket: %v", err)
	}
}
