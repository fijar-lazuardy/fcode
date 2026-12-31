// Package auth pairs the desktop client with a Lokal server and keeps its credentials.
package auth

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	ErrHostMissing  = errors.New("enter a server address")
	ErrLinkInvalid  = errors.New("pairing link is invalid")
	ErrHostInvalid  = errors.New("server address is invalid")
	ErrTokenMissing = errors.New("pairing link is missing its token")
	ErrCodeMissing  = errors.New("enter a pairing code")
)

// Target is where to pair and with which one-time credential.
type Target struct {
	Credential string
	HTTPBase   string // e.g. http://100.64.0.1:3773/
	WSBase     string // e.g. ws://100.64.0.1:3773/
}

var schemePrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z\d+-]*://`)

func supportedScheme(s string) bool {
	switch s {
	case "http", "https", "ws", "wss":
		return true
	}
	return false
}

// appLinkScheme matches Lokal, legacy fcode, and t3code link schemes
// (including channel suffixes like -dev or -preview).
var appLinkScheme = regexp.MustCompile(`^(lokal|fcode|t3code)(-[a-z]+)?$`)

// IsAppLinkScheme reports whether scheme is a Lokal, legacy fcode, or t3code
// custom URL scheme.
func IsAppLinkScheme(scheme string) bool {
	return appLinkScheme.MatchString(strings.ToLower(scheme))
}

// ParseLink reads a link `lokal pair` prints: the pairing URL (token in the
// hash, or in the query on older servers), or an app link wrapping it as
// `lokal://pair?pairingUrl=…`. A hosted link names the server in `host`.
// Ported from packages/shared/src/remote.ts resolveRemotePairingTarget.
func ParseLink(link string) (Target, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return Target{}, ErrHostMissing
	}
	if u, err := url.Parse(link); err == nil && IsAppLinkScheme(u.Scheme) {
		inner := strings.TrimSpace(u.Query().Get("pairingUrl"))
		if strings.ToLower(u.Host) != "pair" || (u.Path != "" && u.Path != "/") || inner == "" {
			return Target{}, ErrLinkInvalid
		}
		link = inner
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" || !supportedScheme(strings.ToLower(u.Scheme)) {
		return Target{}, ErrLinkInvalid
	}
	token := linkToken(u)
	if host := strings.TrimSpace(u.Query().Get("host")); host != "" && token != "" {
		base, err := normalizeHost(host)
		if err != nil {
			return Target{}, err
		}
		return target(token, base), nil
	}
	if token == "" {
		return Target{}, ErrTokenMissing
	}
	return target(token, origin(u)), nil
}

// ParseHostCode pairs from a typed server address and pairing code.
func ParseHostCode(host, code string) (Target, error) {
	base, err := normalizeHost(host)
	if err != nil {
		return Target{}, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return Target{}, ErrCodeMissing
	}
	return target(code, base), nil
}

func linkToken(u *url.URL) string {
	if hash, err := url.ParseQuery(u.EscapedFragment()); err == nil {
		if t := strings.TrimSpace(hash.Get("token")); t != "" {
			return t
		}
	}
	return strings.TrimSpace(u.Query().Get("token"))
}

// normalizeHost defaults a bare address to http, unlike remote.ts (https):
// Lokal servers bind a Tailscale IP without TLS.
func normalizeHost(raw string) (*url.URL, error) {
	raw = strings.TrimLeft(strings.TrimSpace(raw), "/")
	if raw == "" {
		return nil, ErrHostMissing
	}
	if !schemePrefix.MatchString(raw) {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || !supportedScheme(strings.ToLower(u.Scheme)) {
		return nil, ErrHostInvalid
	}
	return origin(u), nil
}

func origin(u *url.URL) *url.URL {
	return &url.URL{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Host), Path: "/"}
}

func target(credential string, base *url.URL) Target {
	httpBase, wsBase := *base, *base
	switch base.Scheme {
	case "ws":
		httpBase.Scheme = "http"
	case "wss":
		httpBase.Scheme = "https"
	case "http":
		wsBase.Scheme = "ws"
	case "https":
		wsBase.Scheme = "wss"
	}
	return Target{Credential: credential, HTTPBase: httpBase.String(), WSBase: wsBase.String()}
}
