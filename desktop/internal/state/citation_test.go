package state

import (
	"strings"
	"testing"
)

func TestCitationSurvivesTheMessage(t *testing.T) {
	c := Citation{EnvironmentID: "env-1", ThreadID: "thread:a.b", MessageID: "msg/(1)", Text: "Use `clamp` (not min)\n& “max” + 日本 😀", Comment: "Why?  50% [sure]"}
	c.Around("before it,\n  the   quick brown fox jumps over ", " and then after")
	if c.Prefix != "e quick brown fox jumps over "[len("e quick brown fox jumps over ")-29:] && len(c.Prefix) > citationContext {
		t.Fatalf("prefix %q", c.Prefix)
	}
	link := c.Link()
	if strings.ContainsAny(link[len("[Assistant quote]("):len(link)-1], " \n)") {
		t.Fatalf("the link breaks in Markdown: %s", link)
	}
	got, rest := Citations(link + "\n\n" + link + "\n\nPlease explain.")
	if len(got) != 2 || got[0] != c || rest != "Please explain." {
		t.Fatalf("got %+v and %q", got, rest)
	}
}

func TestCitationWithinTheText(t *testing.T) {
	c := Citation{EnvironmentID: "e", ThreadID: "t", MessageID: "m", Text: "x"}
	if got, rest := Citations("See " + c.Link() + " again"); len(got) != 1 || rest != "See [quote 1] again" {
		t.Fatalf("got %+v and %q", got, rest)
	}
	for _, text := range []string{"plain", "[Assistant quote](t3-citation://v1/a/b?text=x)", "[Assistant quote](t3-citation://v1/a/b/c?start=1)"} {
		if got, rest := Citations(text); got != nil || rest != text {
			t.Fatalf("%q: got %+v and %q", text, got, rest)
		}
	}
}

func TestCitationLimits(t *testing.T) {
	c := Citation{Text: strings.Repeat("😀", MaxCitation/2)}
	if !c.Fits() {
		t.Fatal("the longest quote does not fit")
	}
	c.Text += "x"
	if c.Fits() || (Citation{Text: " \n"}).Fits() {
		t.Fatal("a quote the server refuses fits")
	}
}

// The length has to be the server's, or a message it refuses is sent, or one it
// takes is not. The numbers are from expandAssistantCitationsForProvider.
func TestMessageLengthIsTheServers(t *testing.T) {
	c := Citation{EnvironmentID: "env-1", ThreadID: "t1", MessageID: "m1", Text: "a <b> & \"c\"\n日本 😀", Prefix: "pre"}
	noted := c
	noted.Comment = "Why?"
	for message, want := range map[string]int{
		"plain 😀":                8,
		c.Link() + "\n\nExplain": 547,
		c.Link() + "\n\n" + c.Link() + "\n\n" + noted.Link(): 1013,
		"[Assistant quote](t3-citation://v1/a/b?text=x)":     46,
	} {
		if got := MessageLength(message); got != want {
			t.Errorf("%.60q: %d, want %d", message, got, want)
		}
	}
}
