package auth

import (
	"errors"
	"testing"
)

// Cases ported from packages/shared/src/remote.test.ts.
func TestParseLink(t *testing.T) {
	cases := []struct {
		name, link string
		want       Target
	}{
		{
			"the link lokal pair prints",
			"http://100.64.0.1:3773/pair#token=pairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"token in the hash",
			"https://remote.example.com/pair#token=pairing-token",
			Target{"pairing-token", "https://remote.example.com/", "wss://remote.example.com/"},
		},
		{
			"token in the query from older servers",
			"https://remote.example.com/pair?token=pairing-token",
			Target{"pairing-token", "https://remote.example.com/", "wss://remote.example.com/"},
		},
		{
			"hosted link names the server in host",
			"https://pair.example.com/pair?host=https%3A%2F%2Fdesktop.tailnet.ts.net%3A44342%2F#token=pairing-token",
			Target{"pairing-token", "https://desktop.tailnet.ts.net:44342/", "wss://desktop.tailnet.ts.net:44342/"},
		},
		{
			"lokal desktop app link",
			"lokal://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"lokal dev app link",
			"lokal-dev://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"lokal preview app link",
			"lokal-preview://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"legacy fcode desktop app link",
			"fcode://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"legacy fcode dev app link",
			"fcode-dev://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"legacy fcode preview app link",
			"fcode-preview://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"mobile app link",
			"t3code://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"mobile dev app link",
			"t3code-dev://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
		{
			"mobile preview app link",
			"t3code-preview://pair?pairingUrl=http%3A%2F%2F100.64.0.1%3A3773%2Fpair%23token%3Dpairing-token",
			Target{"pairing-token", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseLink(c.link)
			if err != nil || got != c.want {
				t.Fatalf("ParseLink(%q) = %+v, %v; want %+v", c.link, got, err, c.want)
			}
		})
	}
}

func TestParseHostCode(t *testing.T) {
	cases := []struct {
		name, host string
		want       Target
	}{
		{"scheme given", "https://remote.example.com", Target{"code", "https://remote.example.com/", "wss://remote.example.com/"}},
		{"bare tailscale address defaults to http", "100.64.0.1:3773", Target{"code", "http://100.64.0.1:3773/", "ws://100.64.0.1:3773/"}},
		{"protocol-relative host", "//remote.example.com", Target{"code", "http://remote.example.com/", "ws://remote.example.com/"}},
		{"extra leading slashes collapse", "///example.com", Target{"code", "http://example.com/", "ws://example.com/"}},
		{"no double scheme", "//https://example.com", Target{"code", "https://example.com/", "wss://example.com/"}},
		{"port kept", "myserver.com:3000", Target{"code", "http://myserver.com:3000/", "ws://myserver.com:3000/"}},
		{"path, query, hash and userinfo dropped", "https://user:secret@remote.example.com/path?token=sensitive#fragment", Target{"code", "https://remote.example.com/", "wss://remote.example.com/"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseHostCode(c.host, " code ")
			if err != nil || got != c.want {
				t.Fatalf("ParseHostCode(%q) = %+v, %v; want %+v", c.host, got, err, c.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"unsupported link scheme", second(ParseLink("ftp://remote.example.com/pair#token=pairing-token")), ErrLinkInvalid},
		{"empty link", second(ParseLink("  ")), ErrHostMissing},
		{"app link without a pairing URL", second(ParseLink("lokal://pair")), ErrLinkInvalid},
		{"app link to something else", second(ParseLink("lokal://open?pairingUrl=http%3A%2F%2Fbox%2Fpair%23token%3Dt")), ErrLinkInvalid},
		{"app link with extra path", second(ParseLink("lokal://pair/extra?pairingUrl=http%3A%2F%2Fbox%2Fpair%23token%3Dt")), ErrLinkInvalid},
		{"app link wrapping an app link", second(ParseLink("lokal://pair?pairingUrl=lokal%3A%2F%2Fpair")), ErrLinkInvalid},
		{"legacy app link wrapping a legacy app link", second(ParseLink("fcode://pair?pairingUrl=fcode%3A%2F%2Fpair")), ErrLinkInvalid},
		{"unknown scheme suffix", second(ParseLink("lokal-123://pair?pairingUrl=http%3A%2F%2Fbox%2Fpair%23token%3Dt")), ErrLinkInvalid},
		{"link without token", second(ParseLink("https://remote.example.com/pair")), ErrTokenMissing},
		{"no host", second(ParseHostCode("", "code")), ErrHostMissing},
		{"no code", second(ParseHostCode("https://remote.example.com", "")), ErrCodeMissing},
		{"unsupported host scheme", second(ParseHostCode("ftp://remote.example.com", "code")), ErrHostInvalid},
	}
	for _, c := range cases {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.err, c.want)
		}
	}
}

func second(_ Target, err error) error { return err }
