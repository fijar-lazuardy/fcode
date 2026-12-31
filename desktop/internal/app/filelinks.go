package app

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Agents and the composer link to files of the server's machine. What counts as
// one follows packages/shared/src/markdownLinks.ts.

// fileLink is a file a link names, and the line in it, 0 for none.
type fileLink struct {
	path string
	line int
}

var (
	linkScheme   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:(.*)$`)
	drivePath    = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	linePosition = regexp.MustCompile(`:(\d+)(?::\d+|-\d+)?$`)
	onlyPosition = regexp.MustCompile(`^\d+(?::\d+|-\d+)?$`)
	lineFragment = regexp.MustCompile(`(?i)^L(\d+)(?:C\d+|-L?\d+)?$`)
	homeFolder   = regexp.MustCompile(`^/(?:home|Users)/[^/]+`)
	relativeFile = regexp.MustCompile(`^(?:[\p{L}\p{M}\p{N}._$+@()\[\]-]+/)*[\p{L}\p{M}\p{N}._$+@()\[\]-]+$`)
	extension    = regexp.MustCompile(`\.[A-Za-z0-9_-]+$`)
	versionName  = regexp.MustCompile(`\d\.\d[^.]*$`)
	elidedFolder = regexp.MustCompile(`(?:^|/)(?:\.{3,}|…)(?:/|$)`)
	hostName     = regexp.MustCompile(`(?i)^(?:localhost|\d+(?:\.\d+)+|[^.].*\.(?:com|net|org|io|dev|app|ai|co|edu|gov|info|xyz|me|sh))$`)
)

var plainFileNames = []string{
	"Makefile", "Dockerfile", "Justfile", "justfile", "Rakefile", "Gemfile", "Procfile", "Caddyfile", "Vagrantfile",
	"Jenkinsfile", "Podfile", "BUILD", "WORKSPACE", "LICENSE", "NOTICE", "CHANGELOG", "README", "CODEOWNERS",
}

// splitLine takes the position off a path such as a.go:12, a.go:12:3 or a.go:12-20.
func splitLine(p string) fileLink {
	m := linePosition.FindStringSubmatch(p)
	if m == nil {
		return fileLink{path: p}
	}
	line, _ := strconv.Atoi(m[1])
	return fileLink{strings.TrimSuffix(p, m[0]), line}
}

// parseFileLink reads a link's destination as a file, but for web and other addresses.
func parseFileLink(dest string) (fileLink, bool) {
	dest = strings.TrimSpace(dest)
	isURL := len(dest) >= 5 && strings.EqualFold(dest[:5], "file:")
	if isURL {
		u, err := url.Parse(dest)
		if err != nil || u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return fileLink{}, false
		}
		dest = u.EscapedPath()
		if u.Fragment != "" {
			dest += "#" + u.Fragment
		}
	}
	dest, fragment, _ := strings.Cut(dest, "#")
	dest, _, _ = strings.Cut(dest, "?")
	if p, err := url.PathUnescape(dest); err == nil {
		dest = p
	}
	if len(dest) > 1 && drivePath.MatchString(dest[1:]) { // file:///C:/a.go
		dest = strings.TrimPrefix(dest, "/")
	}
	if dest == "" || strings.HasPrefix(dest, "//") || strings.ContainsRune(dest, 0) {
		return fileLink{}, false
	}
	if m := linkScheme.FindStringSubmatch(dest); m != nil && !isURL && !drivePath.MatchString(dest) && !onlyPosition.MatchString(m[1]) {
		return fileLink{}, false
	}
	l := splitLine(dest)
	if m := lineFragment.FindStringSubmatch(fragment); m != nil && l.line == 0 {
		l.line, _ = strconv.Atoi(m[1])
	}
	return l, l.path != ""
}

// fileCode makes `src/app.go:12` a link. Code is rarely one, so it has to look
// like a file: a bare name needs a line, and a path an extension.
func fileCode(code string) (string, bool) {
	l := splitLine(code)
	p := l.path
	if p == "" || strings.ContainsAny(code, " \t\n`") || elidedFolder.MatchString(p) || strings.HasSuffix(p, "/") {
		return "", false
	}
	name := path.Base(p)
	named := extension.MatchString(name) || slices.Contains(plainFileNames, name)
	if !named && l.line == 0 { // most likely a folder or a command
		return "", false
	}
	if !path.IsAbs(p) && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, "./") && !strings.HasPrefix(p, "../") {
		first, _, nested := strings.Cut(p, "/")
		if !nested && l.line == 0 || !named || !relativeFile.MatchString(p) || versionName.MatchString(name) || hostName.MatchString(first) {
			return "", false
		}
	}
	return encodeLinkDest(code), true
}

// inFolder is the path of a link written in folder dir, relative to cwd if the
// file is below it.
func (l fileLink) inFolder(cwd, dir string) string {
	p := l.path
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home := homeFolder.FindString(cwd)
		if home == "" {
			return p // the server knows
		}
		p = path.Join(home, rest)
	}
	if drivePath.MatchString(p) {
		return p
	}
	if !path.IsAbs(p) {
		if !path.IsAbs(dir) {
			dir = path.Join(cwd, dir)
		}
		p = path.Join(dir, p)
	}
	if rest, ok := strings.CutPrefix(p, strings.TrimSuffix(cwd, "/")+"/"); ok && path.Clean(rest) == rest {
		return rest
	}
	return p
}

// codeLink makes code that names a web page or a file of the server a link.
func (a *App) codeLink(code string) (string, bool) {
	if dest, ok := devPageCode(code); ok {
		return dest, true
	}
	if a.page != pageThread { // there is no panel to show a file in
		return "", false
	}
	return fileCode(code)
}

// openLink follows a link of a message. It reports false for one that is
// neither to the server's localhost nor to a file.
func (a *App) openLink(link string) bool {
	return a.openDevLink(link) || a.openContextLink(link) || a.openFileLink(link, "")
}

// contextRecord is a file that a message's text refers to by a t3-context link,
// of ComposerContextRecord in packages/contracts/src/composerContext.ts.
type contextRecord struct {
	ContextID    string `json:"contextId"`
	Kind         string `json:"kind"`
	Path         string `json:"path"` // of a mention
	AttachmentID string `json:"attachmentId"`
	Name         string `json:"name"`
	MimeType     string `json:"mimeType"`
	SizeBytes    int64  `json:"sizeBytes"`
}

// openContextLink opens the file that a message sent by another client links to
// by its record. The link does not say which message; the ids are random.
func (a *App) openContextLink(link string) bool {
	ref, ok := strings.CutPrefix(link, "t3-context://v1/")
	kind, id, _ := strings.Cut(ref, "/")
	e := a.env(a.envID)
	if !ok || id == "" || e == nil {
		return false
	}
	e.lock()
	r, found := contextOf(a.loaded(e), kind, id)
	e.unlock()
	switch {
	case !found:
		return false
	case r.Kind == "mention" && r.Path != "":
		return a.openFileLink(encodeLinkDest(r.Path), "")
	case (r.Kind == "file" || r.Kind == "image") && r.AttachmentID != "":
		a.do(func() {
			a.openSentFile(e, chatAttachment{Type: r.Kind, ID: r.AttachmentID, Name: r.Name, MimeType: r.MimeType, SizeBytes: r.SizeBytes})
		})()
		return true
	}
	return false
}

// contextOf finds a record in a thread's messages, the newest first.
func contextOf(th *state.Thread, kind, id string) (contextRecord, bool) {
	if th == nil {
		return contextRecord{}, false
	}
	for _, row := range slices.Backward(th.Visible) { // also those a fork inherited
		it := row.Item
		if it.Type != "user_message" || !bytes.Contains(it.Raw, []byte(id)) {
			continue
		}
		var fields struct {
			Context struct {
				Records []json.RawMessage `json:"records"`
			} `json:"context"`
		}
		_ = json.Unmarshal(it.Raw, &fields)
		for _, raw := range fields.Context.Records {
			var r contextRecord
			if json.Unmarshal(raw, &r) == nil && r.Kind == kind && r.ContextID == id {
				return r, true
			}
		}
	}
	return contextRecord{}, false
}

// openPreviewLink is openLink for the Markdown file shown in the panel, whose
// links start at its own folder.
func (a *App) openPreviewLink(link string) bool {
	if a.openDevLink(link) {
		return true
	}
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return false
	}
	dir := ""
	if f := &a.getGitPanel(e).fileView; f.attached.ID == "" {
		dir = path.Dir(f.Path)
	}
	return a.openFileLink(link, dir)
}

// openFileLink shows the file a link names in the open thread's panel.
func (a *App) openFileLink(link, dir string) bool {
	l, ok := parseFileLink(link)
	e := a.env(a.envID)
	if !ok || e == nil || a.page != pageThread {
		return false
	}
	cwd := a.threadCwd(e, a.threadID)
	if cwd == "" {
		return false
	}
	a.do(func() {
		gp := a.showFilesPane(e, cwd)
		a.loadFileViewer(e, cwd, l.inFolder(cwd, dir))
		gp.fileSpot = nil
		if l.line > 0 {
			gp.previewIdx.Set(1) // a preview has no lines
			gp.fileSpot = &fileSpot{line: l.line, to: maxLineSelect}
		}
	})()
	return true
}

// maxLineSelect is past the end of any line, to select all of it.
const maxLineSelect = 1 << 20

// openSentFile shows a file of a message in the thread's panel, or downloads it
// where there is none.
func (a *App) openSentFile(e *Env, at chatAttachment) {
	cwd := ""
	if a.page == pageThread && a.envID == e.ID() {
		cwd = a.threadCwd(e, a.threadID)
	}
	if cwd == "" {
		a.download(e, at.resource())
		return
	}
	a.showFilesPane(e, cwd)
	a.loadViewer(e, fileSource{cwd: cwd, Path: at.Name, attached: at})
}

// showFilesPane opens the thread's panel on its Files view.
func (a *App) showFilesPane(e *Env, cwd string) *gitPanel {
	if !a.rightPanelOpen[a.gitPanelKey(e)] {
		a.toggleChangesPanel(e, cwd)
	}
	gp := a.getGitPanel(e)
	if gp.view != filesPane {
		a.showPanelView(e, gp, cwd, filesPane)
		gp.viewIdx.Set(filesPane)
	}
	return gp
}
