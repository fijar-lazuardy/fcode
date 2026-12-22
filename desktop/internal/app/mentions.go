package app

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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
	insert   string                // text put in place of the trigger word
	picker   *state.ModelSelection // set for the /model built-in: open the picker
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
	items []menuItem // rebuilt each frame for the active trigger

	// Only the path trigger searches the server for files.
	loading  bool
	err      string
	files    []mentionEntry
	searched string
	queried  bool
	reqSeq   int

	dismissed    bool
	dismissedFor string
	accept       bool
	popOpen      bool
}

func (a *App) mentionOpen() bool {
	m := &a.mention
	return m.kind != trigNone && !m.dismissed && len(m.items) > 0
}

func (a *App) mentionVisible() bool {
	m := &a.mention
	return m.kind != trigNone && !m.dismissed && (m.loading || len(m.items) > 0 || m.err != "")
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

// mentionMenu runs the composer's trigger menus below (above) the message box.
// cwd is where @-files are searched; inst is the current provider instance.
func (a *App) mentionMenu(c *ui.Context, e *Env, ta ui.Element, key, cwd, inst string, draft *string) {
	m := &a.mention
	if m.key != key {
		*m = mentionState{key: key}
	}

	start, end := ta.TextSelection()
	kind, query, tokenStart := trigNone, "", 0
	if start == end { // a caret, not a selection
		kind, query, tokenStart = detectTrigger([]rune(*draft), start)
	}
	if kind == trigPath && cwd == "" {
		kind = trigNone // nothing to search without a project root
	}
	if kind == trigSkill && !a.hasInvocableSkills(e, inst) {
		kind = trigNone
	}

	if kind != trigNone {
		if m.dismissed && query != m.dismissedFor {
			m.dismissed = false
		}
		m.kind, m.query, m.start, m.end = kind, query, tokenStart, end
	} else {
		m.kind, m.query, m.dismissed, m.items = trigNone, "", false, nil
		m.files, m.searched, m.queried, m.err, m.index, m.loading = nil, "", false, "", 0, false
	}

	if m.kind == trigPath && !m.dismissed && (!m.queried || m.query != m.searched) {
		a.mentionSearch(e, key, cwd, m.query)
	}
	m.items = a.buildMenuItems(e, inst)
	if m.index >= len(m.items) {
		m.index = 0
	}

	m.popOpen = a.mentionVisible()
	wasVisible := m.popOpen
	a.mentionPopover(c, ta)
	if wasVisible && !m.popOpen { // a press outside closed it
		m.dismissed, m.dismissedFor = true, m.query
	}

	if m.accept {
		m.accept = false
		if a.mentionOpen() {
			item := m.items[min(m.index, len(m.items)-1)]
			if item.picker != nil {
				ta.ReplaceText(m.start, m.end, "")
				a.picker.open, a.picker.provider, a.picker.query = true, item.picker.InstanceID, ""
			} else {
				ta.ReplaceText(m.start, m.end, item.insert+" ")
			}
			m.kind, m.items, m.files, m.searched, m.queried, m.err, m.index = trigNone, nil, nil, "", false, "", 0
		}
	}
}

// buildMenuItems lists the rows for the active trigger. Only the path trigger's
// file rows arrive asynchronously; the rest come from the config.
func (a *App) buildMenuItems(e *Env, inst string) []menuItem {
	m := &a.mention
	switch m.kind {
	case trigPath:
		items := a.modelItems(e, m.query)
		for _, f := range m.files {
			items = append(items, menuItem{icon: iconFile, label: pathBase(f.Path), sub: pathDir(f.Path), insert: serializeFileLink(f.Path)})
		}
		return items
	case trigSlash:
		return a.slashItems(e, inst, m.query)
	case trigSkill:
		return a.skillItems(e, inst, m.query)
	}
	return nil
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
	for _, p := range e.config.Providers {
		if !p.Usable() {
			continue
		}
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
		sel := state.ModelSelection{InstanceID: inst}
		out = append(out, menuItem{icon: iconZap, label: "/model", sub: "Switch the model", picker: &sel})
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
		if !sk.Invocable() || !containsFold(sk.Name, query) {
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
		if sk.Invocable() {
			return true
		}
	}
	return false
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

func (a *App) mentionPopover(c *ui.Context, ta ui.Element) {
	t := c.Theme()
	m := &a.mention
	ui.PopoverBase(c, ta, &m.popOpen, func(panel ui.Element) {
		panel.AttachTo(ta, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 6, 0).
			MinWidth(340).MaxWidth(fitWindow(c, 560)).Radius(12).Background(t.Background).Border(1, t.Border).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.3)).Clip()
		ui.Scroll(c).MaxHeight(260).Children(func() {
			ui.Column(c).Gap(2).Padding(6).Children(func() {
				switch {
				case m.err != "":
					ui.Text(c, m.err).Wrap().TextColor(t.Danger).Padding(8)
				case len(m.items) == 0 && m.loading:
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8).Children(func() {
						ui.Spinner(c)
						ui.Text(c, "Searching files…").TextColor(t.TextMuted)
					})
				case len(m.items) == 0:
					ui.Text(c, m.emptyLabel()).TextColor(t.TextMuted).Padding(8)
				default:
					for i, item := range m.items {
						if a.mentionRow(c, i, item).Clicked() {
							m.index, m.accept = i, true
						}
					}
				}
			})
		})
	})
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

func (a *App) mentionRow(c *ui.Context, i int, item menuItem) ui.Element {
	t := c.Theme()
	m := &a.mention
	r := ui.ButtonBase(c.Key("menu-"+item.label+"|"+item.insert)).Label(item.label).Padding(6, 8).Radius(8).Gap(8).AlignItems(ui.Center)
	if i == m.index || r.Hovered() {
		r.Background(t.SurfaceHover)
	}
	r.Children(func() {
		if item.icon != nil {
			ui.Icon(c, item.icon).FontSize(14).TextColor(t.TextMuted)
		} else {
			providerIcon(c, item.driver, item.provider, 14)
		}
		// Files often differ only in their ending or their nearest folder, so
		// both are cut in the middle, and the name leaves the folder some room.
		ui.Text(c, item.label).SingleLine().TruncateMiddle().MaxWidth(fitWindow(c, 560) - 200)
		if item.sub != "" {
			sub := ui.Text(c, item.sub).TextColor(t.TextMuted).FontSize(12).SingleLine().Shrink(1)
			if item.icon == iconFile {
				sub.TruncateMiddle()
			}
		}
		ui.Spacer(c)
	})
	return r
}

// mentionKey lets the text area's OnTextKey drive the menu while it is open.
func (a *App) mentionKey(k ui.TextKey) bool {
	m := &a.mention
	if a.mentionOpen() {
		switch k.Key {
		case ui.KeyDown:
			if k.Mods == 0 {
				m.index = min(m.index+1, len(m.items)-1)
				return true
			}
		case ui.KeyUp:
			if k.Mods == 0 {
				m.index = max(m.index-1, 0)
				return true
			}
		case ui.KeyEnter, ui.KeyTab:
			if k.Mods == 0 {
				m.accept = true
				return true
			}
		case ui.KeyEscape:
			m.dismissed, m.dismissedFor = true, m.query
			return true
		}
	} else if a.mentionVisible() && k.Key == ui.KeyEscape {
		m.dismissed, m.dismissedFor = true, m.query
		return true
	}
	return false
}

// composerCwd is the folder @-mentions search. Called with e.mu held.
func (a *App) composerCwd(e *Env, th *state.Thread) string {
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
	for _, p := range e.shell.Projects {
		if p.ID == pid {
			return p.WorkspaceRoot
		}
	}
	return ""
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
