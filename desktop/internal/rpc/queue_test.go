package rpc

import (
	"encoding/json"
	"testing"
)

func TestStreamQueueKeepsNothingPopped(t *testing.T) {
	s := &Stream{wake: make(chan struct{}, 1)}
	for range 100 {
		s.push(streamItem{values: []json.RawMessage{json.RawMessage(`1`)}})
	}
	backing := s.queue[:cap(s.queue)]
	for i := range 100 {
		item, ok := s.pop()
		if !ok || len(item.values) != 1 {
			t.Fatalf("pop %d = %v, %v", i, item, ok)
		}
		if backing[i].values != nil {
			t.Fatalf("the queue still holds popped item %d", i)
		}
	}
	if s.queue != nil {
		t.Errorf("a drained queue keeps a backing array of %d", cap(s.queue))
	}
	if _, ok := s.pop(); ok {
		t.Error("popped from an empty queue")
	}
}
