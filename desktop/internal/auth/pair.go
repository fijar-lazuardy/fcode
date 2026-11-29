package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

var (
	ErrNotFcodeServer = errors.New("that address is not an fcode server")
	ErrCodeRejected   = errors.New("pairing code is expired or already used")
)

const requestTimeout = 10 * time.Second

// Credential is one paired environment.
type Credential struct {
	EnvironmentID string    `json:"environmentId"`
	Label         string    `json:"label"`
	HTTPBase      string    `json:"httpBase"`
	WSBase        string    `json:"wsBase"`
	AccessToken   string    `json:"accessToken"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// Device describes this client in the server's paired-devices list.
type Device struct {
	Label string // e.g. the hostname
	OS    string // e.g. "Linux", "macOS"
}

type Descriptor struct {
	EnvironmentID                string `json:"environmentId"`
	Label                        string `json:"label"`
	ServerVersion                string `json:"serverVersion"`
	OrchestrationProtocolVersion int    `json:"orchestrationProtocolVersion"`
}

// Pair checks the server, then redeems the one-time credential for a session.
// The check comes first so a wrong or outdated server does not use up the code.
func Pair(ctx context.Context, hc *http.Client, t Target, d Device) (Credential, error) {
	desc, err := FetchDescriptor(ctx, hc, t.HTTPBase)
	if err != nil {
		return Credential{}, err
	}
	form := url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":        {t.Credential},
		"subject_token_type":   {"urn:t3:params:oauth:token-type:environment-bootstrap"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"client_device_type":   {"desktop"},
	}
	if label := strings.TrimSpace(d.Label); label != "" {
		form.Set("client_label", label)
	}
	if os := strings.TrimSpace(d.OS); os != "" {
		form.Set("client_os", os)
	}
	var token struct {
		AccessToken string  `json:"access_token"`
		TokenType   string  `json:"token_type"`
		ExpiresIn   float64 `json:"expires_in"`
	}
	status, err := do(ctx, hc, http.MethodPost, t.HTTPBase+"oauth/token", nil, form, &token)
	switch {
	case status == http.StatusUnauthorized:
		return Credential{}, ErrCodeRejected
	case err != nil:
		return Credential{}, fmt.Errorf("pairing failed: %w", err)
	case token.AccessToken == "" || token.TokenType != "Bearer":
		return Credential{}, fmt.Errorf("pairing failed: server issued a %q token", token.TokenType)
	}
	return Credential{
		EnvironmentID: desc.EnvironmentID,
		Label:         desc.Label,
		HTTPBase:      t.HTTPBase,
		WSBase:        t.WSBase,
		AccessToken:   token.AccessToken,
		ExpiresAt:     time.Now().Add(time.Duration(token.ExpiresIn) * time.Second),
	}, nil
}

func FetchDescriptor(ctx context.Context, hc *http.Client, httpBase string) (Descriptor, error) {
	var desc Descriptor
	_, err := do(ctx, hc, http.MethodGet, httpBase+".well-known/t3/environment", nil, nil, &desc)
	var statusErr *StatusError
	var syntaxErr *json.SyntaxError
	switch {
	case errors.As(err, &statusErr) && statusErr.Code == http.StatusNotFound, errors.As(err, &syntaxErr):
		return Descriptor{}, ErrNotFcodeServer
	case err != nil:
		return Descriptor{}, err
	case desc.EnvironmentID == "":
		return Descriptor{}, ErrNotFcodeServer
	case strconv.Itoa(desc.OrchestrationProtocolVersion) != rpc.ProtocolVersion:
		return Descriptor{}, fmt.Errorf("%w: server %s speaks protocol %d, this app speaks %s",
			rpc.ErrVersionMismatch, desc.ServerVersion, desc.OrchestrationProtocolVersion, rpc.ProtocolVersion)
	}
	return desc, nil
}

// SocketURL mints a fresh single-use websocket ticket; dial the result with rpc.Dial.
// A 401 means the session is gone and the user must pair again.
func SocketURL(ctx context.Context, hc *http.Client, c Credential) (string, error) {
	header := http.Header{"Authorization": {"Bearer " + c.AccessToken}}
	var ticket struct {
		Ticket string `json:"ticket"`
	}
	status, err := do(ctx, hc, http.MethodPost, c.HTTPBase+"api/auth/websocket-ticket/rpc", header, nil, &ticket)
	// Servers that predate ticket audiences have only the bare route.
	if status == http.StatusNotFound {
		status, err = do(ctx, hc, http.MethodPost, c.HTTPBase+"api/auth/websocket-ticket", header, nil, &ticket)
	}
	switch {
	case status == http.StatusUnauthorized:
		return "", rpc.ErrUnauthorized
	case err != nil:
		return "", fmt.Errorf("websocket ticket: %w", err)
	case ticket.Ticket == "":
		return "", errors.New("websocket ticket: server returned none")
	}
	return c.WSBase + "ws?" + url.Values{"wsTicket": {ticket.Ticket}}.Encode(), nil
}

// StatusError is a non-2xx response, carrying the server's error code when it sent one.
type StatusError struct {
	Code   int
	Reason string
}

func (e *StatusError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("server answered %d (%s)", e.Code, e.Reason)
	}
	return fmt.Sprintf("server answered %d", e.Code)
}

// RevokeClient ends another device's session on the server. The server
// refuses to revoke the session making the request.
func RevokeClient(ctx context.Context, hc *http.Client, c Credential, sessionID string) error {
	header := http.Header{"Authorization": {"Bearer " + c.AccessToken}}
	var res struct {
		Revoked bool `json:"revoked"`
	}
	status, err := do(ctx, hc, http.MethodPost, c.HTTPBase+"api/auth/clients/revoke", header,
		map[string]string{"sessionId": sessionID}, &res)
	if status == http.StatusUnauthorized {
		return rpc.ErrUnauthorized
	}
	return err
}

// do sends body as a form when it is url.Values, else as JSON.
func do(ctx context.Context, hc *http.Client, method, endpoint string, header http.Header, body any, out any) (int, error) {
	if hc == nil {
		hc = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var reader io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case url.Values:
		reader, contentType = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return 0, err
		}
		reader, contentType = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var fail struct {
			Reason string `json:"reason"`
		}
		_ = dec.Decode(&fail)
		return resp.StatusCode, &StatusError{Code: resp.StatusCode, Reason: fail.Reason}
	}
	return resp.StatusCode, dec.Decode(out)
}
