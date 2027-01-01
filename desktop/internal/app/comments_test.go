package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const commentedDiff = "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n" +
	"@@ -1,4 +1,5 @@\n package main\n \n-var a = 1\n+var a = 2\n+var b = 3\n func f() {}\n" +
	"@@ -20,3 +21,3 @@ func g() {\n x := 1\n-return x\n+return x + 1\n }\n" +
	"diff --git a/util.go b/util.go\n--- a/util.go\n+++ b/util.go\n@@ -7,3 +7,2 @@\n keep\n-gone\n tail\n"

func diffReply(diff string) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		return map[string]any{"sources": []any{map[string]any{"kind": "working-tree", "diff": diff}}}, nil
	}
}

// openDiff shows a file of the working tree's diff in the changes panel.
func (h *harness) openDiff(file string) *editor.DiffState {
	h.t.Helper()
	h.stale = true // the viewer places what is under a line a frame later
	gp := h.a.getGitPanel(h.a.envs[0])
	if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.envs[0])] {
		h.click("Show changes panel")
	}
	gp.selectedFile = file
	h.settle()
	return gp.diffViewer
}

// commentLines comments on viewer lines of a side and types the text.
func (h *harness) commentLines(st *editor.DiffState, side editor.DiffSide, start, end int, text string) {
	h.t.Helper()
	st.OnGutterButton(editor.DiffLineRange{Side: side, Start: start, End: end})
	h.settle()
	h.tt.Frame()
	if !h.tt.Focused("Comment on " + commentPlace(h.a.comments[h.a.composerKey()][len(h.a.comments[h.a.composerKey()])-1].ReviewComment)) {
		h.t.Fatalf("the comment box does not have the focus: %q", h.tt.Texts())
	}
	h.tt.Type(text)
	h.settle()
	h.key(0, ui.KeyEnter)
}

func commentThread(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.b.reply["review.getDiffPreview"] = diffReply(commentedDiff)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	return h
}

func TestPatchIndexNumbersLinesAsThePhoneDoes(t *testing.T) {
	files := parseUnifiedDiff(commentedDiff)
	patches, err := editor.ParsePatch(files[0].RawDiff())
	if err != nil {
		t.Fatal(err)
	}
	x := indexPatch(patches[0])
	// Counted over both hunks, headers left out.
	for _, c := range []struct {
		start, end     int
		label, excerpt string
	}{
		{3, 4, "+3 to +4", "@@ -0,0 +3,2 @@\n+var a = 2\n+var b = 3"},
		{2, 2, "-3", "@@ -3,1 +0,0 @@\n-var a = 1"},
		{2, 5, "3 to 5", "@@ -3,2 +3,3 @@\n-var a = 1\n+var a = 2\n+var b = 3\n func f() {}"},
		{7, 8, "21 to 22", // a removed line and an added one, in the second hunk
			"@@ -21,1 +22,1 @@\n-return x\n+return x + 1"},
		{4, 6, "4 to 21", // over the gap between the hunks
			"@@ -4,1 +4,2 @@\n+var b = 3\n func f() {}\n@@ -20,1 +21,1 @@\n x := 1"},
	} {
		if got := x.excerpt(c.start, c.end); got != c.excerpt {
			t.Errorf("excerpt %d-%d = %q, want %q", c.start, c.end, got, c.excerpt)
		}
		if got := x.rangeLabel(c.start, c.end); got != c.label {
			t.Errorf("label %d-%d = %q, want %q", c.start, c.end, got, c.label)
		}
	}
	for side, lines := range map[editor.DiffSide][]int{editor.DiffOld: x.old, editor.DiffNew: x.new} {
		for at, i := range lines {
			s, got, ok := x.place(i)
			if !ok || (x.lines[i].new == 0) != (s == editor.DiffOld) || side == s && got != at {
				t.Errorf("place(%d) = %v %d %v", i, s, got, ok)
			}
		}
	}
	got := x.shownRanges(2, 5)
	want := []editor.DiffLineRange{{Side: editor.DiffOld, Start: 2, End: 2}, {Side: editor.DiffNew, Start: 2, End: 4}}
	if !slices.Equal(got, want) {
		t.Errorf("ranges %v", got)
	}
}

func TestCommentsOnTwoFilesGoInOneMessage(t *testing.T) {
	h := commentThread(t)
	st := h.openDiff("src/main.go")
	h.commentLines(st, editor.DiffNew, 2, 3, "Name these.")
	st = h.openDiff("util.go")
	h.commentLines(st, editor.DiffOld, 1, 1, "Why is this gone?")
	h.shows("src/main.go · +3 to +4", "util.go · -8")
	h.snapshot("comments-draft")
	ids := commentIDs(written(h.a.comments[draftKeyT1]))
	if len(ids) != 2 {
		t.Fatalf("comments %+v", h.a.comments)
	}

	h.click("Message")
	h.tt.Type("Please fix.")
	h.key(0, ui.KeyEnter)
	sent := h.b.lastOfType("message.dispatch")
	wantText := "Please fix.\n\n[main.go +3 to +4](t3-context://v1/review-comment/" + ids[0] + ")\n" +
		"[util.go -8](t3-context://v1/review-comment/" + ids[1] + ")"
	if sent["text"] != wantText {
		t.Fatalf("text %q, want %q", sent["text"], wantText)
	}
	record := func(id, label, file string, start, end int, rangeLabel, text, diff string) any {
		return map[string]any{
			"version": float64(1), "kind": "review-comment", "contextId": id, "label": label,
			"sectionId": "git:working-tree", "sectionTitle": "Working tree", "filePath": file,
			"startIndex": float64(start), "endIndex": float64(end), "rangeLabel": rangeLabel,
			"text": text, "diff": diff, "fenceLanguage": "diff",
		}
	}
	want := map[string]any{"version": float64(1), "records": []any{
		record(ids[0], "main.go +3 to +4", "src/main.go", 3, 4, "+3 to +4", "Name these.", "@@ -0,0 +3,2 @@\n+var a = 2\n+var b = 3"),
		record(ids[1], "util.go -8", "util.go", 1, 1, "-8", "Why is this gone?", "@@ -8,1 +0,0 @@\n-gone"),
	}}
	if got := asJSON(t, sent["context"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("context %v\nwant %v", got, want)
	}
	if len(h.a.comments) != 0 || h.tt.HasText("Name these.") {
		t.Fatalf("comments stayed: %+v", h.a.comments)
	}
}

func asJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestACommentAloneSurvivesAFailedSendAndARestart(t *testing.T) {
	h := draftHarness(t)
	h.b.reply["review.getDiffPreview"] = diffReply(commentedDiff)
	st := h.openDiff("util.go")
	h.commentLines(st, editor.DiffNew, 0, 0, "Keep this.")
	id := h.a.comments[draftKeyT1][0].ContextID

	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, errors.New("offline") }
	h.click("Send")
	h.shows("Not sent: offline")
	sent := h.b.lastOfType("message.dispatch")
	if sent["text"] != "[util.go 7](t3-context://v1/review-comment/"+id+")" || sent["context"] == nil {
		t.Fatalf("sent %v", sent)
	}
	h.relaunch()
	got := written(h.a.comments[draftKeyT1])
	if len(got) != 1 || got[0].Text != "Keep this." || got[0].ContextID != id || got[0].Diff != "@@ -7,1 +7,1 @@\n keep" {
		t.Fatalf("restored %+v", got)
	}
	h.shows("util.go · 7")

	// A comment written while the message is on its way stays after it.
	delete(h.b.reply, "dispatch")
	h.click("Send")
	if len(h.a.comments) != 0 {
		t.Fatalf("comments stayed: %+v", h.a.comments)
	}
}

func TestStashAndUnstashKeepComments(t *testing.T) {
	h := commentThread(t)
	st := h.openDiff("util.go")
	h.commentLines(st, editor.DiffNew, 0, 0, "Later.")
	h.a.stashHere()
	h.settle()
	stashed := h.a.stashed()
	if len(stashed) != 1 || len(h.a.comments[draftKeyT1]) != 0 || len(h.a.comments[stashed[0]]) != 1 {
		t.Fatalf("stashed %v %+v", stashed, h.a.comments)
	}
	if title, _ := h.a.stashSummary(stashed[0]); title != "1 comment" {
		t.Fatalf("summary %q", title)
	}
	h.a.unstash(stashed[0])
	h.settle()
	if len(h.a.comments[draftKeyT1]) != 1 {
		t.Fatalf("unstashed %+v", h.a.comments)
	}
}

func TestANewThreadStartsWithItsComments(t *testing.T) {
	h := commentThread(t)
	h.a.newThreadHere()
	h.settle()
	key := h.a.composerKey()
	h.a.comments[key] = []diffComment{newDiffComment(state.ReviewComment{
		ContextID: "c1", Label: "a.go 1", SectionID: "git:working-tree", SectionTitle: "Working tree",
		FilePath: "a.go", RangeLabel: "1", Text: "Look here.", Diff: "@@ -1,1 +1,1 @@\n x", FenceLanguage: "diff",
	})}
	h.settle()
	h.click("Send")
	launch := h.b.last("orchestration.launchThread")
	message := launch["initialMessage"].(map[string]any)
	if message["text"] != "[a.go 1](t3-context://v1/review-comment/c1)" || message["context"] == nil {
		t.Fatalf("launch %v", message)
	}
	if launch["title"] != "Look here." {
		t.Fatalf("title %v", launch["title"])
	}
}

// phoneMessage is a queued message as the phone writes one: a mention, a file,
// an image and two comments, one of them linked in the middle of a line.
var phoneRecords = []any{
	map[string]any{"version": 1, "kind": "mention", "contextId": "m1", "label": "main.go", "path": "src/main.go"},
	map[string]any{"version": 1, "kind": "file", "contextId": "f1", "label": "notes.txt", "attachmentId": "a1", "name": "notes.txt", "mimeType": "text/plain", "sizeBytes": 3},
	map[string]any{"version": 1, "kind": "from-the-future", "contextId": "z1", "label": "z", "payload": map[string]any{"deep": []any{1, 2}}},
	map[string]any{"version": 1, "kind": "review-comment", "contextId": "c1", "label": "main.go +3", "sectionId": "git:working-tree", "sectionTitle": "Working tree", "filePath": "src/main.go", "startIndex": 3, "endIndex": 3, "rangeLabel": "+3", "text": "Rename a.", "diff": "@@ -0,0 +3,1 @@\n+var a = 2"},
	map[string]any{"version": 1, "kind": "review-comment", "contextId": "c2", "label": "util.go -8", "sectionId": "git:working-tree", "sectionTitle": "Working tree", "filePath": "util.go", "startIndex": 1, "endIndex": 1, "rangeLabel": "-8", "text": "Keep it.", "diff": "@@ -8,1 +0,0 @@\n-gone"},
}

const phoneText = "Look at [main.go](t3-context://v1/mention/m1) and [notes](t3-context://v1/file/f1) [z](t3-context://v1/from-the-future/z1)\n\nAlso [main.go +3](t3-context://v1/review-comment/c1) here.\n\n[util.go -8](t3-context://v1/review-comment/c2)"

const plainPhoneText = "Look at [main.go](t3-context://v1/mention/m1) and [notes](t3-context://v1/file/f1) [z](t3-context://v1/from-the-future/z1)\n\nAlso  here."

func queueThread(t *testing.T) *harness {
	h := commentThread(t)
	h.thread("t1", threadSnap{
		runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}, {ID: "r2", Ordinal: 2, Status: "queued", UserMessageID: "m2"}},
		extra: map[string]any{"messages": []any{map[string]any{
			"id": "m2", "role": "user", "text": phoneText, "attachments": []any{},
			"context": map[string]any{"version": 1, "records": phoneRecords},
		}}},
	})
	return h
}

func TestEditingAQueuedMessageKeepsWhatIsNotAComment(t *testing.T) {
	h := queueThread(t)
	h.shows("Look at [main.go](t3-context://v1/mention/m1) and [notes](t3-context://v1/file/f1) [z](t3-context://v1/from-the-future/z1)")
	h.click("Edit message 1")
	edit := h.a.queueEdits[draftKeyT1]
	if edit.text.Peek() != plainPhoneText {
		t.Fatalf("shown %q", edit.text.Peek())
	}
	h.shows("src/main.go · +3", "util.go · -8", "Rename a.")
	h.snapshot("comments-queue-edit")
	h.click("Save") // unchanged: nothing to send
	if h.b.lastOfType("queued-run.edit") != nil {
		t.Fatal("an unchanged edit was sent")
	}

	h.click("Edit message 1")
	h.a.queueEdits[draftKeyT1].text.Set(plainPhoneText + " Now.")
	h.click("Save")
	sent := h.b.lastOfType("queued-run.edit")
	want := plainPhoneText + " Now.\n\n[main.go +3](t3-context://v1/review-comment/c1)\n[util.go -8](t3-context://v1/review-comment/c2)"
	if sent["text"] != want {
		t.Fatalf("text %q, want %q", sent["text"], want)
	}
	if _, has := sent["context"]; has {
		t.Fatalf("context sent though no comment was removed: %v", sent["context"])
	}

	// Removing a comment takes its record and link away, and only them.
	h.click("Edit message 1")
	h.click("Remove the comment on src/main.go · +3")
	h.click("Save")
	sent = h.b.lastOfType("queued-run.edit")
	if want := plainPhoneText + "\n\n[util.go -8](t3-context://v1/review-comment/c2)"; sent["text"] != want {
		t.Fatalf("text %q, want %q", sent["text"], want)
	}
	wantContext := map[string]any{"version": 1, "records": []any{phoneRecords[0], phoneRecords[1], phoneRecords[2], phoneRecords[4]}}
	if got := asJSON(t, sent["context"]); !reflect.DeepEqual(got, asJSON(t, wantContext)) {
		t.Fatalf("context %v", got)
	}

	// Removing the last one sends an empty list, which replaces the old.
	h.click("Edit message 1")
	h.click("Remove the comment on src/main.go · +3")
	h.click("Remove the comment on util.go · -8")
	h.click("Save")
	sent = h.b.lastOfType("queued-run.edit")
	records := asJSON(t, sent["context"]).(map[string]any)["records"].([]any)
	if len(records) != 3 || sent["text"] != plainPhoneText {
		t.Fatalf("sent %v", sent)
	}
}

func TestACommentOnlyMessageLosingItsLastCommentSendsAnEmptyList(t *testing.T) {
	h := commentThread(t)
	h.thread("t1", threadSnap{
		runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}, {ID: "r2", Ordinal: 2, Status: "queued", UserMessageID: "m2"}},
		extra: map[string]any{"messages": []any{map[string]any{
			"id": "m2", "role": "user", "text": "Hi\n\n[main.go +3](t3-context://v1/review-comment/c1)",
			"context": map[string]any{"version": 1, "records": []any{phoneRecords[3]}},
		}}},
	})
	h.click("Edit message 1")
	h.click("Remove the comment on src/main.go · +3")
	h.click("Save")
	sent := h.b.lastOfType("queued-run.edit")
	raw, _ := json.Marshal(sent["context"])
	if sent["text"] != "Hi" || string(raw) != `{"records":[],"version":1}` {
		t.Fatalf("sent %q %s", sent["text"], raw)
	}
}

func TestAnEditRescuedFromTheQueueKeepsItsComments(t *testing.T) {
	h := queueThread(t)
	h.click("Edit message 1")
	h.a.queueEdits[draftKeyT1].text.Set("Rewritten.")
	h.thread("t1", threadSnap{runs: running})
	if h.draftText(draftKeyT1) != "Rewritten." {
		t.Fatalf("draft %q", h.draftText(draftKeyT1))
	}
	got := written(h.a.comments[draftKeyT1])
	if len(got) != 2 || got[0].ContextID != "c1" || got[1].ContextID != "c2" {
		t.Fatalf("comments %+v", got)
	}
}

// The records its links are to stay with the message, which left.
func TestARescuedEditHasNoDeadLinks(t *testing.T) {
	h := queueThread(t)
	h.click("Edit message 1")
	h.a.queueEdits[draftKeyT1].text.Set(plainPhoneText + " Now.")
	h.thread("t1", threadSnap{runs: running})
	if got, want := h.draftText(draftKeyT1), "Look at `src/main.go` and notes z\n\nAlso  here. Now."; got != want {
		t.Fatalf("draft %q, want %q", got, want)
	}
}

func (h *harness) draftText(key string) string { return h.a.draftText(key) }

func TestASentMessageShowsItsCommentsAlsoThoseFromThePhone(t *testing.T) {
	legacy := "<review_comment sectionId=\"s\" sectionTitle=\"Turn 1\" filePath=\"old.ts\" startIndex=\"0\" endIndex=\"0\" rangeLabel=\"+1\">\nThe old way.\n```diff\n@@ -0,0 +1,1 @@\n+x\n```\n</review_comment>"
	pr := map[string]any{"version": 1, "kind": "review-comment", "contextId": "p1", "label": "#4", "sectionId": "pull-request:4", "sectionTitle": "PR #4",
		"filePath": "PR #4", "startIndex": 0, "endIndex": 0, "rangeLabel": "Fix the parser", "text": "The pull request is #4.", "diff": ""}
	records := append(slices.Clone(phoneRecords), pr)
	text := phoneText + "\n\n[#4](t3-context://v1/review-comment/p1)\n\n" + legacy
	h := openThread(t, threadSnap{items: []any{map[string]any{"id": "u1", "type": "user_message", "messageId": "m1", "text": text,
		"status": "completed", "context": map[string]any{"version": 1, "records": records}}}})
	h.shows("src/main.go · +3", "Rename a.", "util.go · -8", "Keep it.", "Fix the parser · PR #4", "old.ts · +1", "The old way.")
	h.hides("review-comment", "review_comment", "The pull request is #4.")
	h.snapshot("comments-sent")

	h.a.openFind()
	h.settle()
	h.tt.Type("review-comment")
	h.settle()
	if len(h.a.foundRows()) != 0 {
		t.Fatal("find saw the links")
	}
}

func TestACommentSaysWhenItsLinesChanged(t *testing.T) {
	h := commentThread(t)
	st := h.openDiff("src/main.go")
	h.commentLines(st, editor.DiffNew, 2, 2, "Why two?")
	if len(st.Annotations) != 1 {
		t.Fatalf("annotations %+v", st.Annotations)
	}
	h.hides("diff changed since")

	// The agent rewrites the line while the panel reloads.
	gp := h.a.getGitPanel(h.a.envs[0])
	h.b.reply["review.getDiffPreview"] = diffReply(strings.Replace(commentedDiff, "var a = 2", "var a = 4", 1))
	gp.diffLoading = true
	gp.diffText = ""
	h.settle()
	h.hides("diff changed since")
	gp.diffLoading = false
	h.a.loadDiffPreview(h.a.envs[0], "/repo")
	h.settle()
	h.shows("diff changed since")
	if st = gp.diffViewer; len(st.Annotations) != 0 {
		t.Fatalf("a stale comment is drawn on other lines: %+v", st.Annotations)
	}
	h.snapshot("comments-stale")
	h.click("Send")
	record := asJSON(t, h.b.lastOfType("message.dispatch")["context"]).(map[string]any)["records"].([]any)[0].(map[string]any)
	if record["diff"] != "@@ -0,0 +3,1 @@\n+var a = 2" {
		t.Fatalf("a stale comment keeps the diff it was written on, not %q", record["diff"])
	}
}

func TestCommentLimits(t *testing.T) {
	h := commentThread(t)
	h.b.reply["review.getDiffPreview"] = diffReply("diff --git a/big b/big\n--- a/big\n+++ b/big\n@@ -0,0 +1,1 @@\n+" + strings.Repeat("x", 33_000) + "\n")
	st := h.openDiff("big")
	st.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew})
	h.settle()
	if len(h.a.comments) != 0 {
		t.Fatalf("comment on too long a selection: %+v", h.a.comments)
	}

	key := h.a.composerKey()
	h.a.comments[key] = []diffComment{newDiffComment(state.ReviewComment{ContextID: "c1", FilePath: "a.go", RangeLabel: "1", Text: strings.Repeat("y", 16_001)})}
	h.settle()
	h.shows("The comment on a.go is over 16,000 characters. Shorten it to send it.")
	n := len(h.b.sent)
	_ = h.tt.Click("Send")
	h.settle()
	if len(h.b.sent) != n {
		t.Fatal("sent a comment over the limit")
	}

	var many []diffComment
	for i := range state.MaxContextRecords + 1 {
		many = append(many, newDiffComment(state.ReviewComment{ContextID: fmt.Sprint("c", i), Text: "z"}))
	}
	if got := overCommentLimit(many); got == "" {
		t.Fatal("201 comments allowed")
	}
}

func TestAnEmptyCommentIsNotKept(t *testing.T) {
	h := commentThread(t)
	st := h.openDiff("util.go")
	st.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew})
	h.settle()
	h.tt.Frame()
	h.shows("Goes with your next message")
	h.snapshot("comments-box")
	h.key(0, ui.KeyEscape)
	if len(h.a.comments) != 0 {
		t.Fatalf("empty comment kept: %+v", h.a.comments)
	}
}

func TestContextLabelIsWhatTheServerReads(t *testing.T) {
	if got := state.ContextLabel("a[1]\\b\n  c.go"); got != "a 1 b c.go" {
		t.Errorf("label %q", got)
	}
	long := strings.Repeat("a", 199) + "😀x"
	if got := state.ContextLabel(long); got != strings.Repeat("a", 199) {
		t.Errorf("a split surrogate pair: %q", got)
	}
}

// The numbers of lines are dragged over with the pointer, in the window.
func TestDraggingOverLineNumbersCommentsOnThem(t *testing.T) {
	h := commentThread(t)
	st := h.openDiff("src/main.go")
	h.tt.Frame()
	header, ok := h.tt.Find("Back to files")
	if !ok {
		t.Fatalf("no diff: %q", h.tt.Texts())
	}
	// The viewer is below its header; its first line is found by its offset.
	number := func(line int) ui.Point {
		for y := header.Y + 40; y < header.Y+600; y++ { // below the header, which goes back
			p := ui.Point{X: header.X + 24, Y: y}
			h.tt.ClickAt(p)
			h.tt.Advance(100 * time.Millisecond) // the release is waited for
			h.settle()
			if c := h.a.comments[draftKeyT1]; len(c) == 1 {
				start := c[0].StartIndex
				h.a.commentBox = ""
				h.a.comments[draftKeyT1] = nil
				st.SetSelectedLines(editor.DiffLineRange{}, false)
				h.settle()
				if start == line {
					return ui.Point{X: p.X, Y: y + 4}
				}
			}
		}
		t.Fatalf("no line number for %d", line)
		return ui.Point{}
	}
	from, to := number(3), number(4)
	h.tt.Drag(from, to)
	h.tt.Advance(100 * time.Millisecond)
	h.settle()
	h.tt.Frame()
	c := h.a.comments[draftKeyT1]
	if len(c) != 1 || c[0].StartIndex != 3 || c[0].EndIndex != 4 || c[0].RangeLabel != "+3 to +4" {
		t.Fatalf("comments %+v", c)
	}
}

// Typing in a comment's chip is enough to send it.
func TestTypingAChipsCommentEnablesSend(t *testing.T) {
	h := commentThread(t)
	h.a.comments[draftKeyT1] = []diffComment{newDiffComment(state.ReviewComment{ContextID: "c1", FilePath: "a.go", RangeLabel: "1", Label: "a.go 1", Diff: "x"})}
	h.settle()
	h.click("Comment on a.go · 1")
	h.tt.Type("Now.")
	h.tt.Frame()
	h.click("Send")
	if h.b.lastOfType("message.dispatch") == nil {
		t.Fatal("not sent")
	}
}

// A comment nobody wrote does not stay in the draft when its box goes away.
func TestAnEmptyCommentGoesWithItsBox(t *testing.T) {
	for name, leave := range map[string]func(h *harness){
		"back to the files": func(h *harness) { h.click("Back to files") },
		"another source": func(h *harness) {
			h.a.do(func() { h.a.chooseSource(h.a.envs[0], h.a.getGitPanel(h.a.envs[0]), "/home/u/app", 1) })()
		},
		"the panel closed": func(h *harness) { h.a.toggleChangesPanelShortcut() },
		"another page":     func(h *harness) { h.a.openSettings() },
	} {
		t.Run(name, func(t *testing.T) {
			h := commentThread(t)
			st := h.openDiff("util.go")
			st.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew})
			h.settle()
			if len(h.a.comments[draftKeyT1]) != 1 {
				t.Fatal("no comment to leave")
			}
			leave(h)
			h.settle()
			if len(h.a.comments) != 0 || h.a.commentBox != "" {
				t.Fatalf("kept: %+v", h.a.comments)
			}
		})
	}
}
