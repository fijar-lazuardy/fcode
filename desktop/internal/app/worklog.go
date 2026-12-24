package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	// What one block of an open row lays out at most; the middle of longer
	// text is left out, since errors tend to sit at the end.
	maxShownBytes = 24_000
	maxShownLines = 300
	// transportCut is TRUNCATION_MARKER in apps/server/src/orchestration-v2/WireProjection.ts.
	transportCut = "\n… output truncated for transport"
)

// workRow is what a work item's row shows, worked out anew when the item changes.
type workRow struct {
	workHead
	exitCode   *int
	needsFetch bool // the stream withheld part of the item
	revision   string
	sections   []workSection
}

// workHead is the row's own line. A change of it makes the line anew.
type workHead struct {
	label           string
	status          string // "" once completed
	failed, running bool
}

// openWork is a row the user opened. It lives outside the row, so that
// scrolling and streamed updates keep it open with what it shows.
type openWork struct {
	reveals int // moves to scroll the row into view: it opened, or its details arrived

	// The complete item.
	fetched    []workSection
	fetchedRev string // the revision asked for last
	loading    bool
	err        string
}

// workSection is one titled block of an open row.
type workSection struct {
	title      string
	text       string // all of it, for copying
	head, tail string // what is laid out; tail is "" unless the middle is left out
	hidden     string // what was left out between them
	prose      bool   // Markdown rather than monospace
	cut        bool   // the server shortened it
}

func newSection(title, text string, prose bool) workSection {
	text, cut := strings.ReplaceAll(text, transportCut, ""), strings.Contains(text, transportCut)
	s := workSection{title: title, text: text, prose: prose, cut: cut}
	s.head, s.tail, s.hidden = elide(text)
	return s
}

// elide keeps the start and the end of a text too long to lay out.
func elide(s string) (head, tail, hidden string) {
	if len(s) <= maxShownBytes && strings.Count(s, "\n") < maxShownLines {
		return s, "", ""
	}
	head, tail = s, s
	if len(s) > maxShownBytes {
		i, j := maxShownBytes/2, len(s)-maxShownBytes/2
		for !utf8.RuneStart(s[i]) {
			i--
		}
		for !utf8.RuneStart(s[j]) {
			j++
		}
		head, tail = s[:i], s[j:]
	}
	if lines := strings.SplitN(head, "\n", maxShownLines/2+1); len(lines) > maxShownLines/2 {
		head = strings.Join(lines[:maxShownLines/2], "\n")
	}
	end := len(tail)
	for range maxShownLines / 2 {
		if end = strings.LastIndexByte(tail[:end], '\n'); end < 0 {
			break
		}
	}
	tail = tail[end+1:]
	middle := s[len(head) : len(s)-len(tail)]
	if n := strings.Count(middle, "\n") - 1; n > 0 {
		return head, tail, fmt.Sprintf("%d line%s not shown", n, plural(n))
	}
	return head, tail, fmt.Sprintf("%d characters not shown", utf8.RuneCountInString(middle))
}

// workFields are the item fields a row reads, from OrchestrationV2TurnItem in
// packages/contracts/src/orchestrationV2.ts.
type workFields struct {
	UpdatedAt string `json:"updatedAt"`

	Input                   json.RawMessage `json:"input"`
	Output                  json.RawMessage `json:"output"`
	OutputOmitted           bool            `json:"outputOmitted"`
	OutputIndicatesFailure  bool            `json:"outputIndicatesFailure"`
	ExitCode                *int            `json:"exitCode"`
	ToolName                string          `json:"toolName"`
	Prompt, Result          json.RawMessage // subagent; decoded with text
	PromptOmitted           bool            `json:"promptOmitted"`
	ResultOmitted           bool            `json:"resultOmitted"`
	Progress                string          `json:"progress"`
	Pattern                 string          `json:"pattern"`
	Patterns                []string        `json:"patterns"`
	Results                 []searchResult  `json:"results"`
	Explanation             string          `json:"explanation"`
	Message, Reason, Detail string
	Summary, Label, Outcome string
	BeforeTokenCount        *int `json:"beforeTokenCount"`
	AfterTokenCount         *int `json:"afterTokenCount"`
	Steps                   []struct{ Text, Status string }
	Questions               []struct{ ID, Question string }
	QuestionAnswer          struct {
		Answers map[string]json.RawMessage `json:"answers"`
	} `json:"questionAnswer"`
}

type searchResult struct {
	FileName            string `json:"fileName"`
	Line, Column        int
	Preview             string
	Title, URL, Snippet string
}

func newWorkRow(it state.TurnItem) workRow {
	var f workFields
	_ = json.Unmarshal(it.Raw, &f) // a field of an unexpected type is only left empty
	r := workRow{workHead: workHead{status: it.Status, failed: it.Status == "failed" || f.Outcome == "failed"}}
	switch it.Status {
	case "completed":
		r.status = ""
	case "idle", "pending", "running", "waiting":
		r.running = true
	}
	if it.Type == "command_execution" {
		r.exitCode = f.ExitCode
		if f.ExitCode != nil {
			if *f.ExitCode != 0 {
				r.failed, r.status = true, fmt.Sprintf("exit code %d", *f.ExitCode)
			}
		} else if f.OutputIndicatesFailure {
			r.failed = true
		}
	}
	if r.failed && r.status == "" {
		r.status = "failed"
	}
	r.revision = f.UpdatedAt
	if r.running {
		r.revision = "live"
	}
	firstPattern := ""
	if len(f.Patterns) > 0 {
		firstPattern = f.Patterns[0]
	}
	r.label = workLabel(it.Type, it.Title, jsonString(f.Input), jsonString(f.Prompt), it.Text,
		f.ToolName, f.Pattern, firstPattern, f.Message, f.Summary, f.Label)
	if it.Type == secretRequest || it.Type == linkRequest {
		r.label = agentRequestLabel(it)
	}
	r.sections = workSections(it, f)
	r.needsFetch = f.OutputOmitted || f.PromptOmitted || f.ResultOmitted ||
		(it.Type == "dynamic_tool" && isSummarized(f.Input)) ||
		(it.Type == "subagent" && slices.ContainsFunc(r.sections, func(s workSection) bool { return s.cut }))
	return r
}

// expandable reports whether opening the row shows more than the row does.
func (r *workRow) expandable() bool {
	return r.needsFetch || slices.ContainsFunc(r.sections, func(s workSection) bool {
		return s.cut || !strings.HasSuffix(r.label, ": "+strings.TrimSpace(s.text))
	})
}

func workSections(it state.TurnItem, f workFields) []workSection {
	var out []workSection
	add := func(title, text string, prose bool) {
		if strings.TrimSpace(text) != "" {
			out = append(out, newSection(title, text, prose))
		}
	}
	switch it.Type {
	case "reasoning":
		add("Thinking", it.Text, true)
	case "command_execution":
		add("Command", jsonString(f.Input), false)
		add("Output", plainOutput(jsonString(f.Output)), false)
	case "dynamic_tool":
		add("Input", toolInputText(f.Input), false)
		// The stream's stand-in for a withheld output is not the output.
		if !f.OutputOmitted {
			add("Result", plainOutput(toolText(f.Output)), false)
		}
	case "file_search":
		add("Pattern", f.Pattern, false)
		add("Results", fileResultsText(f.Results), false)
	case "web_search":
		add("Query", strings.Join(f.Patterns, "\n"), false)
		add("Results", webResultsText(f.Results), false)
	case "todo_list":
		add("Plan", f.Explanation, true)
		var b strings.Builder
		for _, s := range f.Steps {
			mark := map[string]string{"completed": "[x]", "running": "[~]"}[s.Status]
			if mark == "" {
				mark = "[ ]"
			}
			fmt.Fprintf(&b, "%s %s\n", mark, s.Text)
		}
		add("Steps", strings.TrimSpace(b.String()), false)
	case "user_input_request":
		for _, q := range f.Questions {
			add("Question", q.Question, true)
			add("Answer", answerText(f.QuestionAnswer.Answers[q.ID]), true)
		}
	default:
		add("Prompt", jsonString(f.Prompt), true)
		add("Progress", f.Progress, true)
		add("Result", jsonString(f.Result), true)
		add("Reason", f.Reason, true)
		add("Message", f.Message, true)
		add("Summary", f.Summary, true)
		add("Details", f.Detail, true)
		if f.BeforeTokenCount != nil && f.AfterTokenCount != nil {
			add("Tokens", fmt.Sprintf("%d before, %d after", *f.BeforeTokenCount, *f.AfterTokenCount), true)
		}
	}
	return out
}

func jsonString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

var ansiCodes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)

func plainOutput(s string) string {
	if strings.ContainsRune(s, 0x1b) {
		s = ansiCodes.ReplaceAllString(s, "")
	}
	return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

// isSummarized reports the server's stand-in for a value too large to stream.
func isSummarized(raw json.RawMessage) bool {
	var v struct {
		Truncated bool    `json:"truncated"`
		Summary   *string `json:"summary"`
	}
	return json.Unmarshal(raw, &v) == nil && v.Truncated && v.Summary != nil
}

// toolInputText lists a tool's arguments one per line, in the order sent.
func toolInputText(raw json.RawMessage) string {
	if isSummarized(raw) {
		var v struct{ Summary string }
		_ = json.Unmarshal(raw, &v)
		return v.Summary + transportCut
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return toolText(raw)
	}
	var lines []string
	for dec.More() {
		key, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return toolText(raw)
		}
		text := jsonString(value)
		if text == "" {
			text = string(value)
		}
		lines = append(lines, fmt.Sprintf("%v: %s", key, text))
	}
	return strings.Join(lines, "\n")
}

// toolText is a tool result as text: what its text blocks say, or its JSON.
func toolText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	switch string(raw) {
	case "", "null", "{}", "[]":
		return ""
	}
	if text, ok := blockText(raw); ok && strings.TrimSpace(text) != "" {
		if t := strings.TrimSpace(text); t[0] != '{' && t[0] != '[' {
			return text
		}
		return indentJSON([]byte(text))
	}
	return indentJSON(raw)
}

func indentJSON(raw []byte) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// blockText joins MCP content blocks. ok is false for any other value.
func blockText(raw json.RawMessage) (text string, ok bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", false
	}
	switch raw[0] {
	case '"':
		return jsonString(raw), true
	case '[':
		var blocks []json.RawMessage
		if json.Unmarshal(raw, &blocks) != nil {
			return "", false
		}
		var parts []string
		for _, block := range blocks {
			part, ok := blockText(block)
			if !ok {
				return "", false
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, "\n"), true
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil {
			return "", false
		}
		switch jsonString(fields["type"]) {
		case "text":
			return jsonString(fields["text"]), true
		case "image":
			return "[image]", true
		case "resource_link":
			return jsonString(fields["uri"]), true
		}
		if _, app := fields["t3McpApp"]; app { // the result sits beside the app's reference
			return blockText(fields["result"])
		}
		for key := range fields {
			if !slices.Contains([]string{"content", "isError", "is_error", "structuredContent"}, key) {
				return "", false
			}
		}
		return blockText(fields["content"])
	}
	return "", false
}

// fileResultsText groups matches under their file, as rg --heading does.
func fileResultsText(results []searchResult) string {
	var files []string
	matches := map[string][]string{}
	for _, r := range results {
		if _, seen := matches[r.FileName]; !seen {
			files = append(files, r.FileName)
			matches[r.FileName] = nil
		}
		line := strings.TrimRight(r.Preview, " \r\n\t")
		if r.Line > 0 {
			at := fmt.Sprint(r.Line)
			if r.Column > 0 {
				at += fmt.Sprintf(":%d", r.Column)
			}
			line = strings.TrimSpace(at + ": " + line)
		}
		if line != "" {
			matches[r.FileName] = append(matches[r.FileName], line)
		}
	}
	var b strings.Builder
	for i, file := range files {
		if i > 0 && len(matches[files[i-1]])+len(matches[file]) > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(file + "\n")
		for _, line := range matches[file] {
			b.WriteString(line + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func webResultsText(results []searchResult) string {
	var parts []string
	for _, r := range results {
		var lines []string
		for _, s := range []string{r.Title, r.URL, r.Snippet} {
			if s = strings.TrimSpace(s); s != "" {
				lines = append(lines, s)
			}
		}
		if len(lines) > 0 {
			parts = append(parts, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

// answerText reads an answer: a string, a list, or {answers: …} around either.
func answerText(raw json.RawMessage) string {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		var parts []string
		for _, v := range list {
			if s := answerText(v); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	var nested struct {
		Answers json.RawMessage `json:"answers"`
	}
	if json.Unmarshal(raw, &nested) == nil && nested.Answers != nil {
		return answerText(nested.Answers)
	}
	return jsonString(raw)
}

// workWanted is the revision of an open row's item to ask the server for: once
// while the item runs, and again when it ends. "" is none. o is nil for a closed row.
func workWanted(r *workRow, o *openWork) string {
	if o == nil || !r.needsFetch || o.loading || o.fetchedRev == r.revision {
		return ""
	}
	return r.revision
}

// fetchWork asks for what the stream withheld of an open row.
func (a *App) fetchWork(e *Env, it state.TurnItem, o *openWork, revision string) {
	o.loading, o.fetchedRev, o.err = true, revision, ""
	threadID := it.ThreadID
	if threadID == "" {
		threadID = a.threadID
	}
	later(a, func(ctx context.Context) ([]workSection, error) {
		raw, err := e.backend.Call(ctx, "orchestration.getTurnItem", map[string]any{"threadId": threadID, "itemId": it.ID})
		if err != nil {
			return nil, err
		}
		var res struct {
			Item *state.TurnItem `json:"item"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		if res.Item == nil {
			return nil, errors.New("the server no longer has it")
		}
		return newWorkRow(*res.Item).sections, nil
	}, func(sections []workSection, err error) {
		o.loading = false
		if err != nil {
			o.err = "Could not load the details: " + friendly(err)
			return
		}
		if o.fetched == nil {
			o.reveals++
		}
		o.fetched = sections
	})
}

// workItem shows a command, tool call, search, thought or other work item:
// one line that opens to its details when it has any.
func (a *App) workItem(e *Env, typ string, item *ui.Memo[state.TurnItem]) {
	key := e.ID() + "/" + a.threadID + "/" + item.Peek().ID
	row := ui.NewMemo(func() *workRow { r := newWorkRow(item.Get()); return &r })
	head := func() workHead { return row.Get().workHead }
	ui.Show(func() bool { return row.Get().expandable() }, func() {
		opened := live(a, func() bool { return a.openWork[key] != nil })
		el := ui.Column().Style(style.Gap(6)).Children(func() {
			ui.ButtonBase().Label(func() string { return head().label }).Expanded(opened).
				Style(style.Padding(2, 4), style.Radius(4), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Hover(style.Background(style.Palette.SurfaceHover))).
				Children(func() {
					ui.DynamicOn(head, func(h workHead) { workLine(typ, h, style.MaxLines(1)) })
					ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted),
						style.Rotate(func() float32 { return chevronRotation(!opened()) }))
				}).
				OnClick(a.do(func() {
					if a.openWork[key] != nil {
						delete(a.openWork, key) // opening again asks afresh
					} else {
						a.openWork[key] = &openWork{reveals: 1}
					}
					a.refs.timeline.HoldPlace()
				}))
			ui.Show(opened, func() { a.workDetails(key, row) })
		})
		ui.Watch(live(a, func() string { return workWanted(row.Get(), a.openWork[key]) }), func(revision, _ string) {
			if revision != "" {
				a.do(func() { a.fetchWork(e, item.Peek(), a.openWork[key], revision) })()
			}
		})
		made := false // a row made again by scrolling stays where it is
		ui.Watch(live(a, func() int {
			if o := a.openWork[key]; o != nil {
				return o.reveals
			}
			return 0
		}), func(n, _ int) {
			if made && n > 0 {
				a.refs.timeline.HoldPlace() // or a list at its end glides as the details arrive
				// Once the details are laid out: until then it would go by the old height.
				shown := false
				ui.AfterFrame(func() {
					if !shown {
						shown = true
						el.ScrollIntoView(ui.ScrollIntoViewOptions{})
					}
				})
			}
			made = true
		})
	}, func() {
		ui.Row().Style(style.Padding(2, 4), style.Gap(6)).Children(func() {
			ui.DynamicOn(head, func(h workHead) { workLine(typ, h) })
		})
	})
}

func workLine(typ string, h workHead, label ...style.Attr) {
	icon, fg := iconCircleDot, style.Palette.TextMuted
	switch typ {
	case "command_execution":
		icon = iconCode
	case "file_search", "web_search":
		icon = iconSearch
	case "reasoning":
		icon = iconSparkles
	case "dynamic_tool":
		icon = iconZap
	}
	switch {
	case h.failed:
		icon, fg = iconX, style.Palette.Danger
	case h.running:
		fg = style.Palette.Accent
	}
	ui.Icon(icon).Style(style.FontSize(12), style.TextColor(fg))
	ui.Text(h.label).Style(style.Shrink(1), style.MinWidth(0), style.TextColor(style.Palette.TextMuted), style.FontSize(12), style.Of(label...))
	if h.status != "" {
		ui.Text(h.status).Style(style.NoWrap(true), style.FontSize(11), style.TextColor(fg))
	}
}

// workNote is what an open row says below its sections.
type workNote struct {
	loading, waiting bool
	err              string
}

func (a *App) workDetails(key string, row *ui.Memo[*workRow]) {
	open := live(a, func() openWork {
		if o := a.openWork[key]; o != nil {
			return *o
		}
		return openWork{}
	})
	sections := ui.NewMemoFunc(func() []workSection {
		if o := open(); o.fetched != nil {
			return o.fetched
		}
		return row.Get().sections
	}, slices.Equal)
	// Blocks go by their place, so one whose text grows keeps its scroll offset.
	places := func() []int {
		out := make([]int, len(sections.Get()))
		for i := range out {
			out[i] = i
		}
		return out
	}
	ui.Column().Style(style.Margin(0, 0, 0, 22), style.Padding(8, 10), style.Gap(8), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.For(places, func(i int) int { return i }, func(i int) {
			var last workSection // shown until a block that lost its section goes
			ui.Column().Style(style.Gap(2)).Children(func() {
				a.workBlock(func() workSection {
					if all := sections.Get(); i < len(all) {
						last = all[i]
					}
					return last
				})
			})
		})
		ui.DynamicOn(func() workNote {
			r, o := row.Get(), open()
			return workNote{loading: o.loading && o.fetched == nil, waiting: r.running && r.needsFetch, err: o.err}
		}, func(n workNote) {
			switch {
			case n.loading:
				ui.Text("Loading details…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			case n.err != "":
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(n.err).Style(style.Shrink(1), style.MinWidth(0), style.FontSize(12), style.TextColor(style.Palette.Danger))
					ui.Button("Retry").OnClick(a.do(func() {
						if o := a.openWork[key]; o != nil {
							o.fetchedRev = ""
						}
					}))
				})
			case n.waiting:
				ui.Text("Still running. The rest shows when it finishes.").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			}
		})
		ui.Show(func() bool { return row.Get().exitCode != nil }, func() {
			ui.DynamicOn(func() int {
				if code := row.Get().exitCode; code != nil {
					return *code
				}
				return 0
			}, func(code int) {
				fg := style.Palette.TextMuted
				if code != 0 {
					fg = style.Palette.Danger
				}
				ui.Textf("Exit code %d", code).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(fg))
			})
		})
	})
}

func (a *App) workBlock(s func() workSection) {
	ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		ui.Text(func() string { return s().title }).Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
		ui.Spacer()
		ui.ButtonBase().Label(func() string { return "Copy " + strings.ToLower(s().title) }).
			Style(style.Padding(1, 6), style.Radius(4), style.Hover(style.Background(style.Palette.SurfacePressed))).
			Children(func() { ui.Text("Copy").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) }).
			OnClick(func() { copyText(s().text) })
	})
	part := func(text func() string) {
		ui.Show(func() bool { return s().prose }, func() { markdown.View(text, &a.md).Style(breakLong(text)) }, func() {
			ui.Text(text).Style(breakLong(text), style.Font("monospace"), style.FontSize(11))
		})
	}
	ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
		ui.Column().Style(style.Gap(6)).Selectable().Children(func() {
			part(func() string { return s().head })
			ui.Show(func() bool { return s().hidden != "" }, func() {
				ui.Text(func() string { return "… " + s().hidden + ". Copy has all of it. …" }).Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
				part(func() string { return s().tail })
			})
		})
	})
	ui.Show(func() bool { return s().cut }, func() {
		ui.Text("The server cut this short; the rest is not available here.").Style(style.FontSize(11), style.TextColor(style.Palette.Warning))
	})
}

// copyText puts text on the clipboard and says so. For handlers.
func copyText(text string) {
	c := ui.Current()
	c.WriteClipboard(text)
	c.Toast("Copied")
}
