package app

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	messageSearchDelay = 200 * time.Millisecond // after the last key
	messageSearchMin   = 2                      // what the server takes, in characters
	messageSearchMax   = 200
	shownMessages      = 10
	snippetLead        = 24 // characters kept before the match, for a row is short
)

// messageSearch is the palette's search in the messages of every server.
type messageSearch struct {
	query   string // what matches are for
	waiting int    // servers yet to answer
	matches []messageMatch
	failed  []*Env
	jump    *messageJump
}

// messageMatch is the best matching message of a thread.
type messageMatch struct {
	env       *Env
	ThreadID  string   `json:"threadId"`
	MessageID string   `json:"messageId"` // "" from an older server
	Source    string   `json:"source"`
	Snippet   string   `json:"snippet"`
	CreatedAt string   `json:"messageCreatedAt"`
	Quality   *float64 `json:"quality"`
}

// messageJump is a match on its way to be shown, once its thread is.
type messageJump struct {
	at      place
	message string
	terms   []string // to find in it, best first
}

func searchWords(query string) string { return strings.Join(strings.Fields(query), " ") }

// watchMessageSearch searches once the user stops typing in the palette.
func (a *App) watchMessageSearch() {
	ui.Watch(a.commands.Query.Get, func(query, _ string) {
		query = searchWords(query)
		start := func() {
			a.post(func() {
				if searchWords(a.commands.Query.Peek()) == query {
					a.searchMessages(query)
				}
			})
		}
		if query == "" {
			start()
			return
		}
		a.opts.after(messageSearchDelay, start)
	})
}

func (a *App) searchMessages(query string) {
	s := &a.messages
	if s.query == query {
		return
	}
	*s = messageSearch{query: query, jump: s.jump}
	if utf8.RuneCountInString(query) < messageSearchMin {
		return
	}
	sent := query
	if r := []rune(sent); len(r) > messageSearchMax {
		sent = strings.TrimSpace(string(r[:messageSearchMax]))
	}
	for _, e := range a.envs {
		e.lock()
		ready := e.conn.Kind == session.Ready
		e.unlock()
		if !ready {
			continue
		}
		s.waiting++
		later(a, func(ctx context.Context) ([]messageMatch, error) {
			raw, err := e.backend.Call(ctx, "orchestration.searchThreads", map[string]any{"query": sent, "limit": 50})
			if err != nil {
				return nil, err
			}
			var out struct{ Matches []messageMatch }
			err = json.Unmarshal(raw, &out)
			return out.Matches, err
		}, func(found []messageMatch, err error) {
			if s.query != query {
				return
			}
			s.waiting--
			if err != nil {
				s.failed = append(s.failed, e)
				return
			}
			for _, m := range found {
				m.env = e
				s.matches = append(s.matches, m)
			}
			slices.SortStableFunc(s.matches, func(x, y messageMatch) int {
				return cmp.Or(cmp.Compare(y.quality(), x.quality()), strings.Compare(y.CreatedAt, x.CreatedAt))
			})
		})
	}
}

func (m messageMatch) quality() float64 {
	if m.Quality == nil {
		return 1
	}
	return *m.Quality
}

// paletteMessages lists the threads found by their messages, except those the
// palette finds by name anyway. Called with every env locked.
func (a *App) paletteMessages() []paletteEntry {
	s := &a.messages
	if s.query == "" {
		return nil
	}
	// The palette filters rows by what is typed. The space has these match
	// without counting as a keyword that starts with it, above any title.
	keywords := " " + s.query
	var out []paletteEntry
	for _, m := range s.matches {
		if len(out) == shownMessages {
			break
		}
		th, ok := m.env.summary(m.ThreadID)
		if !ok || !inPalette(th) {
			continue
		}
		here := itemID("thread", m.env.ID(), th.ID) == a.selected
		if !here && namesThread(m.env, th, s.query) {
			continue
		}
		m.Snippet = state.StripReviewLinks(m.Snippet)
		terms := findTerms(m.Snippet, s.query)
		detail := aroundTerm(m.Snippet, terms[0])
		if m.Source == "user" {
			detail = "You: " + detail
		}
		snippet := detail
		if len(a.envs) > 1 {
			detail = m.env.Label() + " · " + detail
		}
		var meta []string
		for _, p := range m.env.shell.Projects {
			if p.ID == th.ProjectID && p.Title != "" {
				meta = append(meta, p.Title)
				break
			}
		}
		if th.UpdatedAt != "" {
			if age := relTime(th.UpdatedAt); age != "" {
				meta = append(meta, age)
			}
		}
		right := strings.Join(meta, ", ")
		if len(a.envs) > 1 {
			if right == "" {
				right = m.env.Label()
			} else {
				right = m.env.Label() + " · " + right
			}
		}
		out = append(out, paletteEntry{
			Item: command.Item{
				ID: itemID("message", m.env.ID(), th.ID), Title: threadTitle(th), Detail: detail, Keywords: keywords,
			},
			icon:    iconMessage,
			snippet: snippet,
			right:   right,
			isMsg:   true,
			run:     func() { a.openMessage(m, terms) },
		})
	}
	if s.waiting > 0 {
		out = append(out, paletteEntry{
			Item: command.Item{ID: "messages-waiting", Title: "Searching messages…", Keywords: keywords, Disabled: true},
			icon: iconSearch,
			run:  func() {},
		})
	}
	for _, e := range s.failed {
		out = append(out, paletteEntry{
			Item: command.Item{
				ID: "messages-failed|" + e.ID(), Title: "Could not search messages on " + e.Label(), Keywords: keywords, Disabled: true,
			},
			icon: iconCircleAlert,
			run:  func() {},
		})
	}
	return out
}

// namesThread reports whether every word of query is in what names th.
func namesThread(e *Env, th state.ThreadSummary, query string) bool {
	name := threadTitle(th)
	for _, p := range e.shell.Projects {
		if p.ID == th.ProjectID {
			name += "\n" + p.Title
		}
	}
	if th.Branch != nil {
		name += "\n" + *th.Branch
	}
	name = strings.ToLower(name)
	return !slices.ContainsFunc(strings.Fields(strings.ToLower(query)), func(w string) bool { return !strings.Contains(name, w) })
}

// findTerms is what to find in a matched message: the query as typed if the
// snippet has it, then its longest word, as the most telling.
func findTerms(snippet, query string) []string {
	longest := ""
	for w := range strings.FieldsSeq(query) {
		if utf8.RuneCountInString(w) > utf8.RuneCountInString(longest) {
			longest = w
		}
	}
	if longest == query || !strings.Contains(strings.ToLower(snippet), strings.ToLower(query)) {
		return []string{longest}
	}
	return []string{query, longest}
}

// aroundTerm cuts the start of a snippet that would leave term out of sight.
func aroundTerm(snippet, term string) string {
	before, _, ok := strings.Cut(strings.ToLower(snippet), strings.ToLower(term))
	at := utf8.RuneCountInString(before)
	r := []rune(snippet)
	if !ok || at <= 2*snippetLead || at > len(r) {
		return snippet
	}
	start := at - snippetLead
	for i := start; i < at; i++ { // from a whole word
		if r[i] == ' ' {
			start = i + 1
			break
		}
	}
	return "…" + string(r[start:])
}

// openMessage opens a match's thread, at the message.
func (a *App) openMessage(m messageMatch, terms []string) {
	id := itemID("thread", m.env.ID(), m.ThreadID)
	stay := a.page == pageThread && a.selected == id
	if !stay {
		a.choose(id)
	}
	a.messages.jump = &messageJump{at: a.place(), message: m.MessageID, terms: terms}
	if stay {
		a.jumpToMessage()
	}
}

// jumpToMessage finishes openMessage. The timeline calls it as it is made.
func (a *App) jumpToMessage() {
	j := a.messages.jump
	if j == nil {
		return
	}
	if j.at != a.place() {
		a.messages.jump = nil
		return
	}
	list := a.refs.timeline
	if list == nil || !list.Valid() {
		return // it is still loading
	}
	row, item := -1, ""
	loaded := live(a, func() bool {
		th := a.loaded(j.at.env)
		if th == nil {
			return false
		}
		row = slices.IndexFunc(th.Visible, func(r state.Row) bool {
			return j.message != "" && r.Item.MessageID == j.message
		})
		if row >= 0 {
			item = th.Visible[row].Item.ID
			row = rowAt(a.timelineRows(th), row)
		}
		return true
	})()
	if !loaded {
		return
	}
	a.messages.jump = nil
	a.openFind()
	for _, term := range j.terms {
		a.find.query.Set(term)
		a.find.from = item
		a.findTerm()
		if a.find.item != "" && (item == "" || a.find.item == item) {
			return
		}
	}
	// The match is in what the message does not show, such as a link's address.
	a.closeFindBar()
	if row >= 0 {
		list.HoldPlace()
		list.ScrollTo(row, 0)
	}
}
