package forward

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	maxConns = 64
	maxHead  = 64 << 10 // a request's headers; cookies of every localhost page add up
	tlsHello = 0x16     // the first byte of a TLS connection
	portPick = 20       // free ports tried until both addresses have it
)

// Forward serves a port of the server's machine on this computer until closed.
type Forward struct {
	Port  int // on the server's machine
	Local int // on this computer

	dial      Dialer
	listeners []net.Listener
	ctx       context.Context
	cancel    context.CancelFunc
	slots     chan struct{}
}

// Start listens on this computer's loopback, on the same port when it is free.
func Start(dial Dialer, port int) (*Forward, error) {
	listeners, err := listen(port)
	if err != nil {
		return nil, err
	}
	f := &Forward{
		Port: port, Local: listeners[0].Addr().(*net.TCPAddr).Port,
		dial: dial, listeners: listeners, slots: make(chan struct{}, maxConns),
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	for _, ln := range listeners {
		go f.accept(ln)
	}
	return f, nil
}

// Close stops listening and ends the connections under way.
func (f *Forward) Close() {
	f.cancel()
	for _, ln := range f.listeners {
		_ = ln.Close()
	}
}

// listen takes a port on both addresses "localhost" stands for. Browsers try ::1
// first, so with only 127.0.0.1 taken, another program or user of this computer
// could answer in the page's place.
func listen(port int) ([]net.Listener, error) {
	six := false
	if ln, err := net.Listen("tcp6", "[::1]:0"); err == nil {
		six = true
		_ = ln.Close()
	}
	var err error
	for try := range portPick {
		if try > 0 {
			port = 0
		}
		var four net.Listener
		if four, err = net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err != nil {
			continue
		}
		if !six {
			return []net.Listener{four}, nil
		}
		var other net.Listener
		if other, err = net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(four.Addr().(*net.TCPAddr).Port))); err == nil {
			return []net.Listener{four, other}, nil
		}
		_ = four.Close()
	}
	return nil, err
}

func (f *Forward) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(100 * time.Millisecond) // out of file handles, most likely
			continue
		}
		select {
		case f.slots <- struct{}{}:
			go func() {
				defer func() { <-f.slots }()
				f.serve(c)
			}()
		default:
			_ = c.Close()
		}
	}
}

func (f *Forward) serve(c net.Conn) {
	defer c.Close()
	defer context.AfterFunc(f.ctx, func() { _ = c.Close() })()
	// The port is open to every user of this computer, and has no password.
	if !ownConnection(c) {
		return
	}
	r := bufio.NewReaderSize(c, maxHead)
	secure, ok := pageRequest(r)
	if !ok {
		if !secure {
			refuse(c, http.StatusForbidden, "This address only opens web pages at localhost.")
		}
		return
	}
	up, err := f.dial(f.ctx, f.Port)
	if err != nil {
		if !secure { // the browser would not read this as part of a secure page
			refuse(c, http.StatusBadGateway, fmt.Sprintf("fcode could not open port %d: %v.", f.Port, err))
		}
		return
	}
	defer closeSoon(up)
	defer context.AfterFunc(f.ctx, func() { closeSoon(up) })()
	go func() {
		_, _ = io.Copy(up, r)
		closeSoon(up)
	}()
	_, _ = io.Copy(c, up)
}

// pageRequest reads ahead to the first request and takes it if it asks for a
// page at this computer. A site can point its own name at 127.0.0.1 (DNS
// rebinding) to have a browser hand it what is there; the name it asks for gives
// that away. Over TLS it cannot, as the certificate would not fit the name.
func pageRequest(r *bufio.Reader) (secure, ok bool) {
	first, err := r.Peek(1)
	if err != nil {
		return true, false // gone, or a spare connection the browser did not use
	}
	if first[0] == tlsHello {
		return true, true
	}
	for {
		seen, _ := r.Peek(r.Buffered())
		if i := bytes.Index(seen, []byte("\r\n\r\n")); i >= 0 {
			req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(seen[:i+4])))
			return false, err == nil && isLoopbackName(hostname(req.Host))
		}
		if _, err := r.Peek(len(seen) + 1); err != nil {
			return false, false
		}
	}
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

// isLoopbackName reports a host that browsers take for this computer.
func isLoopbackName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

func refuse(w io.Writer, status int, why string) {
	resp := http.Response{
		StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Close: true, ContentLength: int64(len(why)),
		Header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}, "Cache-Control": {"no-store"}},
		Body:   io.NopCloser(strings.NewReader(why)),
	}
	_ = resp.Write(w)
}
