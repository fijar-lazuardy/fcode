package state

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWithoutProseEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "strips top-level text and markdown only",
			in:   `{"id":"1","text":"hello \"world\" \\\\ end","markdown":"# h1","nested":{"text":"keep","markdown":"keep"},"arr":[{"text":"keep"}]}`,
			want: `{"id":"1","nested":{"text":"keep","markdown":"keep"},"arr":[{"text":"keep"}]}`,
		},
		{
			name: "whitespace around colons and commas",
			in:   `{ "id" : "1" , "text" : "drop" , "count" : 42 , "ok" : true }`,
			want: `{"id" : "1","count" : 42,"ok" : true}`,
		},
		{
			name: "empty object",
			in:   `{}`,
			want: `{}`,
		},
		{
			name: "non-object JSON preserved",
			in:   `[1,2,3]`,
			want: `[1,2,3]`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := string(withoutProse([]byte(tc.in)))
			if got != tc.want {
				t.Fatalf("withoutProse(%s) = %s, want %s", tc.in, got, tc.want)
			}
			if !json.Valid([]byte(got)) {
				t.Fatalf("withoutProse produced invalid JSON: %s", got)
			}
		})
	}
}

func TestShareItemsAndApproxBytes(t *testing.T) {
	body := strings.Repeat("a", 4096)
	raw := `{"kind":"snapshot","snapshotSequence":1,"projection":{
		"thread":{"id":"t1","title":"T"},
		"runs":[],"attempts":[],"runtimeRequests":[],
		"turnItems":[
			{"id":"i1","threadId":"t1","ordinal":1,"type":"assistant_message","status":"completed","text":"` + body + `"}
		],
		"visibleTurnItems":[
			{"position":0,"visibility":"local","sourceThreadId":"t1","sourceItemId":"i1",
				"item":{"id":"i1","threadId":"t1","ordinal":1,"type":"assistant_message","status":"completed","text":"` + body + `"}},
			{"position":1,"visibility":"inherited","sourceThreadId":"t0","sourceItemId":"i1",
				"item":{"id":"i1","threadId":"t0","ordinal":1,"type":"assistant_message","status":"completed","text":"inherited"}}
		],
		"plans":[],"messages":[]}}`
	th := NewThread("t1")
	if err := th.Apply(json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	if th.Visible[0].Item.Rev != th.TurnItems[0].Rev {
		t.Fatalf("local visible item was not shared: visible rev %d != turnItem rev %d", th.Visible[0].Item.Rev, th.TurnItems[0].Rev)
	}
	if th.Visible[1].Item.Text != "inherited" || th.Visible[1].Item.ThreadID != "t0" {
		t.Fatalf("inherited row was overwritten: %+v", th.Visible[1].Item)
	}
	// Shared local body must be counted once (not 2x), plus small metadata + inherited text.
	got := th.ApproxBytes()
	if got < int64(len(body)) || got > int64(len(body))+1024 {
		t.Fatalf("ApproxBytes() = %d, want roughly %d (single-counted)", got, len(body))
	}
}
