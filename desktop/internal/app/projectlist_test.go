package app

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func hoursAgo(n int) string {
	return time.Now().Add(-time.Duration(n) * time.Hour).UTC().Format(time.RFC3339)
}

// manyProjects has App with eight open threads and a running one, Beta where
// the user wrote last, and Core without threads.
func manyProjects(h *harness) ([]state.Project, []state.ThreadSummary) {
	run := "r1"
	projects := []state.Project{
		{ID: "p2", Title: "Beta", WorkspaceRoot: "/b", UpdatedAt: hoursAgo(100)},
		project,
		{ID: "p3", Title: "Core", WorkspaceRoot: "/c", UpdatedAt: hoursAgo(99)},
	}
	threads := []state.ThreadSummary{
		{ID: "live", ProjectID: "p1", Title: "Live", ActiveRunID: &run, CreatedAt: hoursAgo(60), UpdatedAt: hoursAgo(0)},
		{ID: "b1", ProjectID: "p2", Title: "In beta", LatestUserAuthoredMessageAt: ptr(hoursAgo(1)), CreatedAt: hoursAgo(70), UpdatedAt: hoursAgo(1)},
	}
	for i := 1; i <= 8; i++ {
		threads = append(threads, state.ThreadSummary{ID: fmt.Sprintf("t%d", i), ProjectID: "p1", Title: fmt.Sprintf("Task %d", i), CreatedAt: hoursAgo(50 + i), UpdatedAt: hoursAgo(i)})
	}
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell(projects, threads, 1)
	return projects, threads
}

// wantProjects checks the project names top to bottom.
func (h *harness) wantProjects(want ...string) {
	h.t.Helper()
	var got []string
	for _, r := range h.a.sidebarRows() {
		if r.kind == projectRow {
			p, _ := r.env.project(r.id)
			got = append(got, p.Title)
		}
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("projects %q, want %q", got, want)
	}
}

func TestCollapsedProjectStaysSoAfterARelaunch(t *testing.T) {
	h := newHarness(t, true, nil)
	projects, threads := manyProjects(h)
	h.click("App")
	if h.tt.HasText("Task 1") || !h.tt.HasText("In beta") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.a.Stop()
	h.b.subs = nil
	h.start(nil)
	h.shell(projects, threads, 1)
	if h.tt.HasText("Task 1") {
		t.Fatal("open again after a relaunch")
	}
	h.click("App")
	if !h.tt.HasText("Task 1") {
		t.Fatal("does not open again")
	}
}

func TestWorkingAndSettledFoldStatePersists(t *testing.T) {
	h := newHarness(t, true, nil)
	run := "r1"
	settled := hoursAgo(3)
	projects := []state.Project{project}
	threads := []state.ThreadSummary{
		{ID: "w1", ProjectID: "p1", Title: "Active task", ActiveRunID: &run, UpdatedAt: hoursAgo(0)},
		{ID: "s1", ProjectID: "p1", Title: "Done task", SettledAt: &settled, UpdatedAt: hoursAgo(2)},
	}
	h.shell(projects, threads, 1)
	// Defaults: Working open, Settled closed.
	if !h.tt.HasText("Active task") || h.tt.HasText("Done task") {
		t.Fatalf("unexpected defaults: %q", h.tt.Texts())
	}
	h.click("Working")
	h.click("Settled")
	if h.tt.HasText("Active task") || !h.tt.HasText("Done task") {
		t.Fatalf("toggle failed: %q", h.tt.Texts())
	}
	h.a.Stop()
	h.b.subs = nil
	h.start(nil)
	h.shell(projects, threads, 1)
	if h.tt.HasText("Active task") || !h.tt.HasText("Done task") {
		t.Fatalf("fold state did not persist: %q", h.tt.Texts())
	}
	// Toggle back to defaults.
	h.click("Working")
	h.click("Settled")
	if !h.tt.HasText("Active task") || h.tt.HasText("Done task") {
		t.Fatalf("restore failed: %q", h.tt.Texts())
	}
	if len(h.a.prefs.Sidebar.Headings) != 0 {
		t.Fatalf("expected defaults to clear overrides, got %v", h.a.prefs.Sidebar.Headings)
	}
}

func TestCollapsedProjectSaysWhatItHides(t *testing.T) {
	h := newHarness(t, true, nil)
	projects, threads := manyProjects(h)
	h.click("App")
	if !h.tt.HasText("Running") {
		t.Fatalf("a hidden run is not told: %q", h.tt.Texts())
	}
	threads[3].PendingRuntimeRequest = &state.PendingRequest{ID: "q", Kind: "user_input"}
	h.shell(projects, threads, 2)
	if !h.tt.HasText("Needs you") || h.tt.HasText("Running") {
		t.Fatalf("a hidden question is not told: %q", h.tt.Texts())
	}
	h.snapshot("projects-collapsed")
	threads[0].ActiveRunID, threads[3].PendingRuntimeRequest = nil, nil
	h.shell(projects, threads, 3)
	if h.tt.HasText("Needs you") || h.tt.HasText("Running") {
		t.Fatalf("the hint stays: %q", h.tt.Texts())
	}
}

// Without its row, the open thread could not be renamed nor stepped from.
func TestOpenThreadShowsInACollapsedProject(t *testing.T) {
	h := newHarness(t, true, nil)
	manyProjects(h)
	h.click("Task 3")
	h.click("App")
	h.wantOrder("thread|env-1|t3", "thread|env-1|b1")
	h.stale = true // the view made for comparison gives the composer the focus, which ends the rename
	h.menu("Task 3", "Rename")
	if h.a.rename.id != "thread|env-1|t3" || !h.tt.Focused("Thread title") {
		t.Fatalf("cannot be renamed: %q, texts %q", h.a.rename.id, h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	h.a.stepThread(1)
	h.settle()
	if h.a.threadID != "b1" {
		t.Fatalf("stepped to %q, which is not the next row", h.a.threadID)
	}
	h.wantOrder("thread|env-1|b1")
}

func TestLongProjectShowsItsNewestThreadsFirst(t *testing.T) {
	h := newHarness(t, true, nil)
	_, threads := manyProjects(h)
	if h.tt.HasText("Task 7") || !h.tt.HasText("Task 6") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.snapshot("projects")
	h.resize(480, 360)
	h.snapshot("projects-narrow")
	h.resize(1100, 760)
	h.click("Show more")
	if !h.tt.HasText("Task 8") {
		t.Fatal("the rest does not show")
	}
	h.click("Task 8")
	h.click("Show less")
	if h.tt.HasText("Task 7") || !h.tt.HasText("Task 8") {
		t.Fatalf("only the open one of the rest should show: %q", h.tt.Texts())
	}
	for i := range threads {
		threads[i].SettledAt, threads[i].ActiveRunID = ptr(hoursAgo(1)), nil
	}
	h.shell([]state.Project{project}, threads, 2)
	h.click("Settled")
	if h.tt.HasText("Task 7") || !h.tt.HasText("Show more") {
		t.Fatalf("all settled threads at once: %q", h.tt.Texts())
	}
}

func TestProjectsSortByNameActivityOrHand(t *testing.T) {
	h := newHarness(t, true, nil)
	projects, threads := manyProjects(h)
	h.wantProjects("App", "Beta", "Core")
	h.menu("App", "Sort projects by", "Latest activity")
	h.wantProjects("Beta", "App", "Core") // an agent at work in App does not count
	h.menu("Core", "Move up")             // goes on from the order shown
	h.wantProjects("Beta", "Core", "App")
	h.menu("Beta", "Move down")
	h.wantProjects("Core", "Beta", "App")
	if !h.menuRefuses("App", "Move down") || !h.menuRefuses("Core", "Move up") {
		t.Error("the ends can move on")
	}
	h.menu("App", "Sort projects by", "Name")
	h.wantProjects("App", "Beta", "Core")
	h.menu("App", "Sort projects by", "Manual order")
	h.wantProjects("Core", "Beta", "App")

	h.a.Stop()
	h.b.subs = nil
	h.start(nil)
	h.shell(append(projects, state.Project{ID: "p4", Title: "Added"}), threads, 1)
	h.wantProjects("Core", "Beta", "App", "Added")
}

// The other server's projects are not known while it is away at the start, and
// moving one of this server's must not forget their places.
func TestMovingAProjectKeepsThePlacesOfAServerThatIsAway(t *testing.T) {
	h, _ := twoServers(t)
	h.a.moveProject("env-2|p1", -1)
	away := h.a.envs[1]
	kept := away.shell.Projects
	away.shell.Projects = nil
	h.settle()
	h.shell([]state.Project{project, {ID: "p2", Title: "Beta"}}, nil, 2)
	h.menu("Beta · box", "Move up")
	away.shell.Projects = kept
	h.settle()
	h.wantProjects("Site", "Beta", "App")
}

func TestUnsavedSidebarChangeIsTold(t *testing.T) {
	h := newHarness(t, true, nil)
	manyProjects(h)
	_ = os.Remove(h.prefs)
	if err := os.MkdirAll(h.prefs+"/x", 0o700); err != nil { // a folder in its place
		t.Fatal(err)
	}
	h.click("App")
	if !h.tt.HasText("was not saved") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// serveIcons answers favicons by project folder; an empty one has none.
func (h *harness) serveIcons(icons map[string][]byte) {
	h.b.reply["assets.createUrl"] = func(p map[string]any) (any, error) {
		res := p["resource"].(map[string]any)
		data, ok := icons[res["cwd"].(string)]
		if res["_tag"] != "project-favicon" || !ok {
			return nil, errors.New("failed to inspect")
		}
		name := "v1-favicon"
		if data == nil {
			name = noFavicon
		}
		return map[string]any{"relativeUrl": "/api/assets" + res["cwd"].(string) + "/" + name}, nil
	}
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cwd := strings.TrimPrefix(r.URL.Path, "/api/assets")
		cwd = cwd[:strings.LastIndex(cwd, "/")]
		if icons[cwd] == nil {
			h.t.Errorf("fetched the missing icon of %s", cwd)
		}
		return &http.Response{StatusCode: 200, Body: bytesBody(icons[cwd])}, nil
	})}
}

func (h *harness) iconOf(cwd string) *projectPicture {
	return h.a.projectIcons[projectPictureKey(h.a.envs[0], state.Project{WorkspaceRoot: cwd})]
}

func TestProjectIcons(t *testing.T) {
	h := newHarness(t, true, nil)
	const logo = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="6" fill="#7c3aed"/><path d="M9 22V10l14 12V10" stroke="#fff" stroke-width="3" fill="none"/></svg>`
	icons := map[string][]byte{"/svg": []byte(logo), "/ico": testICO(32, 0x80), "/none": nil, "/odd": []byte("not a picture")}
	h.serveIcons(icons)
	projects := []state.Project{
		{ID: "a", Title: "Logo", WorkspaceRoot: "/svg"},
		{ID: "b", Title: "Windows icon", WorkspaceRoot: "/ico"},
		{ID: "c", Title: "Without", WorkspaceRoot: "/none"},
		{ID: "d", Title: "Unreadable", WorkspaceRoot: "/odd"},
		{ID: "e", Title: "Emoji", WorkspaceRoot: "/e", Icon: &state.ProjectIcon{Kind: "emoji", Emoji: "🚀"}},
		{ID: "f", Title: "Letters", WorkspaceRoot: "/f", Icon: &state.ProjectIcon{Kind: "monogram", Text: "Fc", Color: "teal"}},
		{ID: "g", Title: "Named icon", WorkspaceRoot: "/g", Icon: &state.ProjectIcon{Kind: "lucide", Color: "orange"}},
	}
	h.shell(projects, nil, 1)
	h.snapshot("project-icons")
	for cwd, want := range map[string]bool{"/svg": true, "/ico": true, "/none": false, "/odd": false} {
		if got := h.iconOf(cwd); got == nil || (got.src != nil) != want {
			t.Errorf("%s: %+v", cwd, got)
		}
	}
	count := func() (n int) {
		for _, s := range h.b.sent {
			if s.tag == "assets.createUrl" {
				n++
			}
		}
		return n
	}
	before := count()
	h.shell(projects, nil, 2)
	if before != 4 || count() != before {
		t.Errorf("asked %d times, then %d", before, count())
	}
}

func TestFaviconThatFailedIsAskedForAgainAfterAReconnect(t *testing.T) {
	h := newHarness(t, true, nil)
	icons := map[string][]byte{}
	h.serveIcons(icons)
	h.shell([]state.Project{project}, nil, 1)
	icons[project.WorkspaceRoot] = pngBytes(t)
	h.settle()
	if h.iconOf(project.WorkspaceRoot).src != nil {
		t.Fatal("asked again at once, which would never end while it fails")
	}
	h.b.opts.OnState(session.State{Kind: session.Offline, RetryAt: time.Now().Add(time.Minute)})
	h.settle()
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	if h.iconOf(project.WorkspaceRoot).src == nil {
		t.Fatal("still without its icon")
	}
}

// testICO is an icon file of one 16 by 16 bitmap, blue, with its left column
// masked out.
func testICO(depth int, alpha byte) []byte {
	le := binary.LittleEndian
	dib := make([]byte, 40)
	le.PutUint32(dib, 40)
	le.PutUint32(dib[4:], 16)
	le.PutUint32(dib[8:], 32)
	le.PutUint16(dib[12:], 1)
	le.PutUint16(dib[14:], uint16(depth))
	row := []byte{}
	switch depth {
	case 32:
		row = bytes.Repeat([]byte{0xff, 0x20, 0x10, alpha}, 16)
	case 24:
		row = bytes.Repeat([]byte{0xff, 0x20, 0x10}, 16)
	case 4:
		dib = append(dib, 0xff, 0x20, 0x10, 0)
		dib = append(dib, make([]byte, 15*4)...)
		row = make([]byte, 8)
	}
	dib = append(dib, bytes.Repeat(row, 16)...)
	dib = append(dib, bytes.Repeat([]byte{0x80, 0, 0, 0}, 16)...)
	out := make([]byte, 22)
	out[2], out[4], out[6], out[7] = 1, 1, 16, 16
	le.PutUint16(out[12:], uint16(depth))
	le.PutUint32(out[14:], uint32(len(dib)))
	le.PutUint32(out[18:], 22)
	return append(out, dib...)
}

func TestIconFilesKeepTheirClearParts(t *testing.T) {
	for _, tc := range []struct {
		depth             int
		alpha, left, rest byte
	}{{32, 0x80, 0x80, 0x80}, {32, 0, 0, 0xff}, {24, 0, 0, 0xff}, {4, 0, 0, 0xff}} {
		img, err := decodeICOBitmap(largestICOEntry(testICO(tc.depth, tc.alpha)))
		if err != nil {
			t.Fatalf("%d bits: %v", tc.depth, err)
		}
		_, _, b, _ := img.At(8, 8).RGBA()
		_, _, _, left := img.At(0, 8).RGBA()
		_, _, _, rest := img.At(8, 8).RGBA()
		if b == 0 || byte(left>>8) != tc.left || byte(rest>>8) != tc.rest {
			t.Errorf("%d bits, alpha %#x: blue %#x, left %#x, rest %#x", tc.depth, tc.alpha, b, left, rest)
		}
	}
	for n := range len(testICO(32, 0)) { // cut short anywhere
		_, _ = decodeFavicon(testICO(32, 0)[:n])
	}
}

// With nothing open, a new thread goes to the project on top.
func TestNewThreadGoesToTheFirstProjectShown(t *testing.T) {
	h := newHarness(t, true, nil)
	manyProjects(h)
	h.a.sortProjects(byActivity)
	h.settle()
	h.wantProjects("Beta", "App", "Core")
	h.key(ui.Cmd, ui.KeyN)
	if h.a.projectID != "p2" {
		t.Fatalf("new thread in %q", h.a.projectID)
	}
}

// The dot of a collapsed project leads on to the group that hides the thread.
func TestCollapsedGroupSaysItHidesNews(t *testing.T) {
	h := newHarness(t, true, nil)
	th := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Finished work", UpdatedAt: hoursAgo(1), SettledAt: ptr(hoursAgo(1)), LatestRunCompletedAt: ptr(hoursAgo(1)), LastVisitedAt: ptr(hoursAgo(2))}
	h.shell([]state.Project{project}, []state.ThreadSummary{th}, 1)
	if !h.tt.HasText("Done") {
		t.Fatalf("no dot while hidden: %q", h.tt.Texts())
	}
	h.click("Settled")
	// The thread shows, and a settled one says no status.
	if !h.tt.HasText("Finished work") || h.tt.HasText("Done") {
		t.Fatalf("shown: %q", h.tt.Texts())
	}
}
