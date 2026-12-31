// Package forward brings web pages of a dev server on an fcode server's
// machine to this computer: a listener on this computer's loopback, whose
// connections the server carries to its own.
package forward

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

var (
	// ErrPortRefused is the server's word that nothing there takes connections
	// on the port, or that the port is its own.
	ErrPortRefused = errors.New("nothing answers on that port of the server")
	// ErrNotOffered is a server that carries no connections for this device.
	ErrNotOffered = errors.New("the server does not let this device open its web pages")

	errUnclear = errors.New("could not tell whether the server runs on this computer; try again")
)

const (
	dialTimeout  = 10 * time.Second
	probeTimeout = 3 * time.Second
)

// Dialer connects to a loopback port of the server's machine.
type Dialer func(ctx context.Context, port int) (net.Conn, error)

// Tunnel dials through apps/server/src/preview/PreviewTunnel.ts, one websocket
// per connection. The connection outlives ctx.
func Tunnel(c auth.Credential) Dialer {
	return func(ctx context.Context, port int) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		address := c.WSBase + "api/preview/tunnel?" + url.Values{"port": {strconv.Itoa(port)}}.Encode()
		ws, resp, err := websocket.Dial(ctx, address, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": {"Bearer " + c.AccessToken}},
		})
		if err != nil {
			return nil, refusal(resp, err)
		}
		return websocket.NetConn(context.Background(), ws, websocket.MessageBinary), nil
	}
}

func refusal(resp *http.Response, err error) error {
	switch {
	case resp == nil || resp.StatusCode == http.StatusSwitchingProtocols:
		return err
	case resp.Header.Get("x-t3-tunnel-port-refused") != "":
		return ErrPortRefused
	case resp.StatusCode == http.StatusUnauthorized:
		return rpc.ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusNotFound:
		return ErrNotOffered
	}
	return fmt.Errorf("the server answered %d", resp.StatusCode)
}

// SameMachine reports whether the server's loopback is this computer's, where a
// forward would only lead to itself. The server's address does not say: an SSH
// tunnel makes a distant one local, and Tailscale names this computer too. So
// it asks the server to connect to a port that only this computer listens on.
func SameMachine(ctx context.Context, dial Dialer) (bool, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return false, err
	}
	defer ln.Close()
	nonce := rand.Text()
	arrived := make(chan struct{}, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(probeTimeout))
				got := make([]byte, len(nonce))
				if _, err := io.ReadFull(c, got); err == nil && string(got) == nonce {
					select {
					case arrived <- struct{}{}:
					default:
					}
				}
			}()
		}
	}()

	c, err := dial(ctx, ln.Addr().(*net.TCPAddr).Port)
	if errors.Is(err, ErrPortRefused) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer closeSoon(c)
	if _, err := io.WriteString(c, nonce); err != nil {
		return false, err
	}
	// Something on the server's machine may have that port too. It answers, or hangs up.
	other := make(chan struct{})
	go func() {
		_, _ = c.Read(make([]byte, 1))
		close(other)
	}()
	select {
	case <-arrived:
		return true, nil
	case <-other:
		select {
		case <-arrived: // the probe hangs up as well
			return true, nil
		default:
			return false, nil
		}
	case <-time.After(probeTimeout):
		return false, errUnclear
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// closeSoon closes a tunnel, which says goodbye first and waits for an answer.
func closeSoon(c net.Conn) { go func() { _ = c.Close() }() }
