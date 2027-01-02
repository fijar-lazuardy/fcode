package app

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// triggerKind is what the word at the caret starts the composer's menu with.
type triggerKind int

const (
	trigNone  triggerKind = iota
	trigPath              // @ — files, and models matching the query
	trigSlash             // / — provider slash commands
	trigSkill             // $ — provider skills
)

// mentionEntry is one file the server offered for an @-mention.
type mentionEntry struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// menuItem is one row the composer menu offers, across every trigger.
type menuItem struct {
	icon     *ui.SVG
	driver   string // a provider icon is drawn for a model row instead of icon
	provider string
	label    string
	sub      string
	insert   string // text put in place of the trigger word
	picker   bool   // the /model built-in: open the model picker instead
}

// mentionState drives the composer's trigger menus (@ files/models, / commands,
// $ skills). It belongs to one draft key at a time.
type mentionState struct {
	key   string // draft key the menu belongs to
	kind  triggerKind
	query string
	start int // rune offset of the trigger in the draft
	end   int // rune offset of the caret
	index int

	// Only the path trigger searches the server for files.
	loading  bool
	err      string
	files    []mentionEntry
	searched string
	queried  bool
	reqSeq   int

	dismissed    bool
	dismissedFor string
	open         *ui.Signal[bool] // whether it shows, see reconcileComposer
}

// mentionVisible reports whether the menu shows. Called with e.mu held.
func (a *App) mentionVisible(e *Env) bool {
	m := &a.mention
	return m.kind != trigNone && m.key == a.draftKey(e) && !m.dismissed && (m.loading || m.err != "" || len(a.menuItems(e)) > 0)
}

func isTriggerSpace(r rune) bool {
	return r == ' ' || r == '\n' || r == '\t' || r == '\r'
}

// isPathWord reports a /word that is a path (it holds another separator), so /
// does not open the command menu over it.
func isPathWord(runes []rune, wordStart, caret int) bool {
	end := caret
	for end < len(runes) && !isTriggerSpace(runes[end]) {
		end++
	}
	for i := wordStart + 1; i < end; i++ {
		if runes[i] == '/' || runes[i] == '\\' {
			return true
		}
	}
	return false
}

var currencyAmount = regexp.MustCompile(`^\.?[0-9][0-9,._]*(?:[kKmMbBtT]|[eE][0-9]+)?[.,;:!?)]*$`)

// detectTrigger finds the menu word ending at the caret, mirroring
// detectComposerTrigger in packages/shared/src/composerTrigger.ts.
func detectTrigger(runes []rune, caret int) (kind triggerKind, query string, start int) {
	if caret < 0 {
		caret = 0
	}
	if caret > len(runes) {
		caret = len(runes)
	}
	i := caret - 1
	for i >= 0 && !isTriggerSpace(runes[i]) {
		i--
	}
	start = i + 1
	if start >= caret {
		return trigNone, "", 0
	}
	token := runes[start:caret]
	switch token[0] {
	case '/':
		if isPathWord(runes, start, caret) {
			return trigNone, "", 0
		}
		return trigSlash, string(token[1:]), start
	case '$':
		q := string(token[1:])
		if currencyAmount.MatchString(q) {
			return trigNone, "", 0
		}
		return trigSkill, q, start
	case '@':
		return trigPath, string(token[1:]), start
	}
	return trigNone, "", 0
}

// detectPathTrigger keeps the @-only shape some callers and tests use.
func detectPathTrigger(runes []rune, caret int) (query string, start int, ok bool) {
	kind, q, s := detectTrigger(runes, caret)
	if kind != trigPath {
		return "", 0, false
	}
	return q, s, true
}

// mentionMenu shows the composer's trigger menus above its text area.
func (a *App) mentionMenu(e *Env, key string, area *ui.TextAreaElement) {
	// The text area tells no one that its caret moved.
	ui.AfterFrame(func() { a.trackMention(e, key, area) })
	ui.Watch(a.mention.open.Get, func(open, _ bool) {
		if open {
			return
		}
		e.lock()
		pressedOutside := a.mentionVisible(e)
		e.unlock()
		if pressedOutside {
			a.dismissMention()
		}
	})
	a.mentionPopover(e, area)
}

// trackMention brings the menu to the word at the caret.
func (a *App) trackMention(e *Env, key string, area *ui.TextAreaElement) {
	m := &a.mention
	from, caret := area.TextSelection()
	kind, query, start := trigNone, "", 0
	if from == caret { // a caret, not a selection
		text := a.draft(key).Peek()
		kind, query, start = detectTrigger([]rune(text), caret)
		if kind != trigNone && inCode(text, caret) {
			kind = trigNone // $PATH and @decorators are code
		}
	}
	cwd := ""
	if kind != trigNone {
		e.lock()
		cwd = a.composerCwd(e, a.loaded(e))
		if kind == trigPath && cwd == "" || kind == trigSkill && !a.hasInvocableSkills(e, a.composerInstance(e)) {
			kind = trigNone
		}
		e.unlock()
	}
	switch {
	case kind == trigNone:
		if m.kind != trigNone || m.key != key {
			a.resetMention(key)
			a.changed()
		}
		return
	case m.key != key:
		a.resetMention(key)
	case m.kind == kind && m.query == query && m.start == start && m.end == caret:
		return
	}
	if m.dismissed && query != m.dismissedFor {
		m.dismissed = false
	}
	m.kind, m.query, m.start, m.end = kind, query, start, caret
	if kind == trigPath && !m.dismissed && (!m.queried || query != m.searched) {
		a.mentionSearch(e, key, cwd, query)
	}
	a.changed()
}

// resetMention leaves no menu; a search on its way still counts as an old one.
func (a *App) resetMention(key string) {
	a.mention = mentionState{key: key, open: a.mention.open, reqSeq: a.mention.reqSeq}
}

func (a *App) dismissMention() {
	a.mention.dismissed, a.mention.dismissedFor = true, a.mention.query
}

// composerInstance is the provider instance the composer runs on. Called with
// e.mu held.
func (a *App) composerInstance(e *Env) string {
	sel, _ := a.currentModel(e, a.loaded(e))
	return sel.InstanceID
}

// menuItems lists the rows for the active trigger. Called with e.mu held.
func (a *App) menuItems(e *Env) []menuItem {
	m := &a.mention
	switch m.kind {
	case trigPath:
		items := a.modelItems(e, m.query)
		for _, f := range m.files {
			items = append(items, menuItem{icon: iconFile, label: pathBase(f.Path), sub: pathDir(f.Path), insert: serializeFileLink(f.Path)})
		}
		return items
	case trigSlash:
		return a.slashItems(e, a.composerInstance(e), m.query)
	case trigSkill:
		return a.skillItems(e, a.composerInstance(e), m.query)
	}
	return nil
}

// acceptMention puts item in place of the trigger word.
func (a *App) acceptMention(e *Env, area *ui.TextAreaElement, item menuItem) {
	m := &a.mention
	if item.picker {
		area.ReplaceText(m.start, m.end, "")
		a.openPicker(e)
	} else {
		area.ReplaceText(m.start, m.end, item.insert+" ")
	}
	a.resetMention(m.key)
}

const menuItemLimit = 10

// modelItems lists models whose names match the @-query, as composerModelMentions
// does: a bare @, or a query under two letters, matches none.
func (a *App) modelItems(e *Env, query string) []menuItem {
	words := mentionWords(query)
	if len(words) == 0 {
		return nil
	}
	var out []menuItem
	for _, p := range usableProviders(&e.config, a.pageProjectKey(e)) {
		for _, mdl := range p.Models {
			hay := strings.ToLower(strings.Join([]string{mdl.Name, mdl.ShortName, p.Name(), p.Driver}, " "))
			if !matchesWords(hay, words) {
				continue
			}
			out = append(out, menuItem{
				driver: p.Driver, provider: p.Name(), label: mdl.DisplayName(), sub: p.Name(),
				insert: "model:" + p.InstanceID + "/" + mdl.Slug,
			})
			if len(out) >= menuItemLimit {
				return out
			}
		}
	}
	return out
}

// slashItems lists the provider's slash commands matching the query, plus the
// built-in /model that opens the model picker.
func (a *App) slashItems(e *Env, inst, query string) []menuItem {
	var out []menuItem
	if containsFold("model", query) {
		out = append(out, menuItem{icon: iconZap, label: "/model", sub: "Switch the model", picker: true})
	}
	if p := providerByID(e, inst); p != nil {
		for _, sc := range p.SlashCommands {
			if !containsFold(sc.Name, query) {
				continue
			}
			out = append(out, menuItem{icon: iconCode, label: "/" + sc.Name, sub: sc.Description, insert: "/" + sc.Name})
			if len(out) >= menuItemLimit {
				break
			}
		}
	}
	return out
}

func (a *App) skillItems(e *Env, inst, query string) []menuItem {
	p := providerByID(e, inst)
	if p == nil {
		return nil
	}
	var out []menuItem
	for _, sk := range p.Skills {
		if !sk.Invocable() || !containsFold(sk.Name, query) || a.skillHidden(e, p, sk.Name) {
			continue
		}
		label := sk.DisplayName
		if label == "" {
			label = sk.Name
		}
		out = append(out, menuItem{icon: iconSparkles, label: "$" + sk.Name, sub: firstNonEmpty(label, sk.ShortDescription), insert: "$" + sk.Name})
		if len(out) >= menuItemLimit {
			break
		}
	}
	return out
}

func (a *App) hasInvocableSkills(e *Env, inst string) bool {
	p := providerByID(e, inst)
	if p == nil {
		return false
	}
	for _, sk := range p.Skills {
		if sk.Invocable() && !a.skillHidden(e, p, sk.Name) {
			return true
		}
	}
	return false
}

// skillHidden reports a skill switched off that the provider keeps from its
// agent, so it is not offered either.
func (a *App) skillHidden(e *Env, p *state.Provider, name string) bool {
	return state.HidesSkills(p.Driver) && e.config.SkillHidden(a.composerProject(e, a.loaded(e)), name)
}

func providerByID(e *Env, inst string) *state.Provider {
	for i := range e.config.Providers {
		if e.config.Providers[i].InstanceID == inst {
			return &e.config.Providers[i]
		}
	}
	return nil
}

// mentionSearch asks the server for files matching the query. An empty query
// returns the recently used files, as the web file picker does.
func (a *App) mentionSearch(e *Env, key, cwd, query string) {
	m := &a.mention
	m.reqSeq++
	m.loading, m.searched, m.queried, m.err = true, query, true, ""
	seq := m.reqSeq
	later(a, func(ctx context.Context) ([]mentionEntry, error) {
		raw, err := e.backend.Call(ctx, "projects.searchEntries", map[string]any{
			"cwd": cwd, "query": query, "limit": 10, "kind": "file",
		})
		if err != nil {
			return nil, err
		}
		var res struct {
			Entries []mentionEntry `json:"entries"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		return res.Entries, nil
	}, func(entries []mentionEntry, err error) {
		if m.reqSeq != seq || m.key != key {
			return // a newer query, or a different composer, won
		}
		m.loading = false
		if err != nil {
			m.err, m.files = friendly(err), nil
			return
		}
		m.err, m.files, m.index = "", entries, 0
	})
}

// insertMention focuses the message box, inserts @ (with a preceding space if
// needed), and opens the file mention list.
func (a *App) insertMention(e *Env, key string, area *ui.TextAreaElement) {
	if area == nil {
		return
	}
	draft := a.draft(key)
	text := draft.Peek()
	runes := []rune(text)
	_, caret := area.TextSelection()
	if caret < 0 || caret > len(runes) {
		caret = len(runes)
	}
	insert := "@"
	if caret > 0 && !isTriggerSpace(runes[caret-1]) {
		insert = " @"
	}
	area.ReplaceText(caret, caret, insert)
	end := caret + len([]rune(insert))
	area.SetTextSelection(end, end)
	a.refs.composer.Focus()
	a.mention.dismissed = false
	a.trackMention(e, key, area)
}

func (a *App) mentionPopover(e *Env, area *ui.TextAreaElement) {
	width := fitWindow(560)
	framedPopover(area.Element, a.mention.open, 560, style.Of(style.MinWidth(340), style.Padding(4)), ui.Placement{Side: ui.SideTop, Offset: 6}, func() {
		items := ui.NewMemoFunc(live(a, func() []menuItem { return a.menuItems(e) }), slices.Equal)
		picked := func() menuItem {
			if list := items.Get(); a.mention.index < len(list) {
				return list[a.mention.index]
			}
			return menuItem{}
		}
		lead := live(a, func() string { return a.mention.lead(len(items.Get())) })
		ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
			ui.Column().Style(style.Gap(listGap)).Children(func() {
				ui.DynamicOn(live(a, func() bool { return a.mention.err != "" }), func(failed bool) {
					if failed {
						ui.Text(lead).Style(style.TextColor(style.Palette.Danger), style.Padding(8))
						return
					}
					ui.Show(func() bool { return lead() != "" }, func() {
						ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(8)).Children(func() {
							ui.Show(live(a, func() bool { return a.mention.loading }), func() { ui.Spinner() })
							ui.Text(lead).Style(style.TextColor(style.Palette.TextMuted))
						})
					})
					ui.For(items, func(it menuItem) menuItem { return it }, func(it menuItem) {
						a.mentionRow(it, width, live(a, func() bool { return picked() == it })).
							OnClick(a.do(func() { a.acceptMention(e, area, it) }))
					})
				})
			})
		})
	})
}

// lead is what the menu says in place of its n rows: that it failed, or why
// there are none.
func (m *mentionState) lead(n int) string {
	switch {
	case m.err != "":
		return m.err
	case n > 0:
		return ""
	case m.loading:
		return "Searching files…"
	}
	return m.emptyLabel()
}

func (m *mentionState) emptyLabel() string {
	switch m.kind {
	case trigSlash:
		return "No commands match."
	case trigSkill:
		return "No skills match."
	default:
		return "No files match."
	}
}

func (a *App) mentionRow(item menuItem, width func() style.Length, picked func() bool) ui.Element {
	return listRow(item.label, picked).
		Children(func() {
			if item.icon != nil {
				ui.Icon(item.icon).Style(iconSize(16), style.TextColor(style.Palette.TextMuted))
			} else {
				providerIcon(item.driver, item.provider, 16)
			}
			// Files often differ only in their ending or their nearest folder, so
			// both are cut in the middle, and the name leaves the folder some room.
			ui.Text(item.label).Style(style.SingleLine(true), style.MaxWidth(func() style.Length { return width() - 200 })).TruncateMiddle()
			if item.sub != "" {
				sub := ui.Text(item.sub).Style(style.TextColor(style.Palette.TextMuted), textSmall, style.SingleLine(true), style.Shrink(1))
				if item.icon == iconFile {
					sub.TruncateMiddle()
				}
			}
			ui.Spacer()
		})
}

// mentionKey lets the text area's OnTextKey drive the menu while it is open.
func (a *App) mentionKey(e *Env, key string, area *ui.TextAreaElement, k ui.TextKey) bool {
	a.trackMention(e, key, area)
	m := &a.mention
	e.lock()
	visible, items := a.mentionVisible(e), a.menuItems(e)
	e.unlock()
	if !visible || k.Mods != 0 && k.Key != ui.KeyEscape {
		return false
	}
	if k.Key == ui.KeyEscape {
		a.dismissMention()
		return true
	}
	if len(items) == 0 {
		return false
	}
	switch k.Key {
	case ui.KeyDown:
		m.index = min(m.index+1, len(items)-1)
	case ui.KeyUp:
		m.index = max(m.index-1, 0)
	case ui.KeyEnter, ui.KeyTab:
		a.acceptMention(e, area, items[min(m.index, len(items)-1)])
	default:
		return false
	}
	return true
}

// composerCwd is the folder @-mentions search. Called with e.mu held.
func (a *App) composerCwd(e *Env, th *state.Thread) string {
	if a.page == pageThread {
		if cwd, _ := e.workFolder(a.threadID); cwd != "" {
			return cwd
		}
	}
	pid := a.composerProject(e, th)
	for _, p := range e.shell.Projects {
		if p.ID == pid {
			return p.WorkspaceRoot
		}
	}
	return ""
}

// composerProject is the project of what is being written. Called with e.mu
// held.
func (a *App) composerProject(e *Env, th *state.Thread) string {
	pid := a.projectID
	if th != nil && th.Info.ProjectID != "" {
		pid = th.Info.ProjectID
	}
	if pid == "" && a.threadID != "" {
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				pid = s.ProjectID
				break
			}
		}
	}
	return pid
}

// mentionWords splits an @-query into the words a model name must each begin
// with, mirroring mentionSearchQueries. Under two letters it matches no model.
func mentionWords(query string) []string {
	spaced := strings.FieldsFunc(query, func(r rune) bool { return r == ':' || r == '/' || r == '-' })
	joined := 0
	for _, w := range spaced {
		joined += len(w)
	}
	if joined < 2 {
		return nil
	}
	return spaced
}

// matchesWords reports every word starts a word in the lowercased haystack.
func matchesWords(haystack string, words []string) bool {
	for _, w := range words {
		w = strings.ToLower(w)
		if !wordStarts(haystack, w) {
			return false
		}
	}
	return true
}

func wordStarts(haystack, word string) bool {
	from := 0
	for {
		i := strings.Index(haystack[from:], word)
		if i < 0 {
			return false
		}
		at := from + i
		if at == 0 || !isWordChar(haystack[at-1]) {
			return true
		}
		from = at + 1
	}
}

func isWordChar(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func containsFold(s, query string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(query))
}

func pathBase(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func pathDir(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i > 0 {
		return p[:i]
	}
	return ""
}

// serializeFileLink turns a path into the markdown link the composer inserts,
// mirroring serializeComposerFileLink in packages/shared/src/composerTrigger.ts.
func serializeFileLink(path string) string {
	label := escapeLinkLabel(pathBase(path))
	dest := encodeLinkDest(path)
	if needsDotSlash(path) {
		dest = "./" + dest
	}
	return "[" + label + "](" + dest + ")"
}

func escapeLinkLabel(label string) string {
	var b strings.Builder
	for _, r := range label {
		if strings.ContainsRune(`\[]*_&`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// encodeLinkDest percent-encodes a path for a markdown link destination, leaving
// the characters encodeURI keeps minus ( ) & # ? that the web build re-encodes.
func encodeLinkDest(path string) string {
	const safe = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*';/:@=+$,"
	var b strings.Builder
	for _, c := range []byte(path) {
		if strings.IndexByte(safe, c) >= 0 {
			b.WriteByte(c)
		} else {
			const hex = "0123456789ABCDEF"
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xf])
		}
	}
	return b.String()
}

// needsDotSlash marks a relative path that a markdown parser would misread (a
// scheme, a rooted path), so it gets a ./ prefix.
func needsDotSlash(path string) bool {
	if path == "" || path[0] == '/' || path[0] == '\\' {
		return false
	}
	if i := strings.IndexByte(path, ':'); i > 0 {
		scheme := true
		for j := 0; j < i; j++ {
			c := path[j]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '.' || c == '-') {
				scheme = false
				break
			}
		}
		if scheme && (path[0] >= 'a' && path[0] <= 'z' || path[0] >= 'A' && path[0] <= 'Z') {
			return false
		}
	}
	return true
}
