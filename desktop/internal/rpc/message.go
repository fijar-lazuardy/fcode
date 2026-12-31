package rpc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

var (
	ErrVersionMismatch = errors.New("rpc: server speaks a different orchestration protocol")
	ErrUnauthorized    = errors.New("rpc: server rejected the websocket ticket")
	ErrPingTimeout     = errors.New("rpc: no frames from the server for 15s")
	ErrClosed          = errors.New("rpc: connection closed")
	ErrInterrupted     = errors.New("rpc: request interrupted by the server")
)

// FailError is a typed failure returned by the server handler (Effect `Fail`).
type FailError struct {
	Tag     string
	Message string
	Raw     json.RawMessage
}

func (e *FailError) Error() string {
	if e.Message == "" {
		return "rpc: " + e.Tag
	}
	return fmt.Sprintf("rpc: %s: %s", e.Tag, e.Message)
}

// DefectError is an unexpected server failure (Effect `Die` or `Defect`).
type DefectError struct{ Raw json.RawMessage }

func (e *DefectError) Error() string { return "rpc: server defect: " + string(e.Raw) }

type requestMsg struct {
	Tag     string      `json:"_tag"`
	ID      uint64      `json:"id"`
	RPC     string      `json:"tag"`
	Payload any         `json:"payload"`
	Headers [][2]string `json:"headers"`
}

// controlMsg is Ack, Interrupt or Ping.
type controlMsg struct {
	Tag       string  `json:"_tag"`
	RequestID *uint64 `json:"requestId,omitempty"`
}

type inbound struct {
	Tag       string            `json:"_tag"`
	RequestID json.RawMessage   `json:"requestId"`
	Values    []json.RawMessage `json:"values"`
	Exit      exitEncoded       `json:"exit"`
	Defect    json.RawMessage   `json:"defect"`
	Error     json.RawMessage   `json:"error"`
}

type exitEncoded struct {
	Tag   string          `json:"_tag"`
	Value json.RawMessage `json:"value"`
	Cause []struct {
		Tag    string          `json:"_tag"`
		Error  json.RawMessage `json:"error"`
		Defect json.RawMessage `json:"defect"`
	} `json:"cause"`
}

// decodeFrame accepts one message or an array of them, as RpcSerialization.json does.
func decodeFrame(data []byte) ([]inbound, error) {
	data = bytes.TrimLeft(data, " \t\r\n")
	if len(data) > 0 && data[0] == '[' {
		var msgs []inbound
		err := json.Unmarshal(data, &msgs)
		return msgs, err
	}
	var msg inbound
	if err := json.Unmarshal(data, &msg); err != nil {
		return nil, err
	}
	return []inbound{msg}, nil
}

// requestKey normalizes a request id, which Effect allows to be a string or a number.
func requestKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(bytes.TrimSpace(raw))
}

func idKey(id uint64) string { return strconv.FormatUint(id, 10) }

func (e exitEncoded) result() (json.RawMessage, error) {
	if e.Tag == "Success" {
		return e.Value, nil
	}
	var die json.RawMessage
	interrupted := false
	for _, c := range e.Cause {
		switch c.Tag {
		case "Fail":
			return nil, failError(c.Error)
		case "Die":
			if die == nil {
				die = c.Defect
			}
		case "Interrupt":
			interrupted = true
		}
	}
	if die != nil {
		return nil, &DefectError{Raw: die}
	}
	if interrupted {
		return nil, ErrInterrupted
	}
	return nil, fmt.Errorf("rpc: unrecognized exit %q", e.Tag)
}

func failError(raw json.RawMessage) *FailError {
	var fields struct {
		Tag     string `json:"_tag"`
		Message string `json:"message"`
		Detail  string `json:"detail"`
	}
	_ = json.Unmarshal(raw, &fields)
	if fields.Tag == "" {
		fields.Tag = "Fail"
	}
	// Errors that compute their message, as Git's, send only its parts.
	if fields.Message == "" {
		fields.Message = fields.Detail
	}
	return &FailError{Tag: fields.Tag, Message: fields.Message, Raw: raw}
}
