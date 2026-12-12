package app

import (
	"strings"
	"testing"
)

// parseUnifiedDiff must give the review comment exact file:line references:
// the new number for an added line, the old one for a deleted one.
func TestParseUnifiedDiff(t *testing.T) {
	const diff = `diff --git a/old.txt b/new.txt
similarity index 80%
rename from old.txt
rename to new.txt
index 1234567..89abcde 100644
--- a/old.txt
+++ b/new.txt
@@ -1,3 +1,4 @@
 context line
-removed line
+added line one
+added line two
+another added line
@@ -10,2 +11,2 @@
 keep
-old tail
`
	files := parseUnifiedDiff(diff)
	if len(files) != 1 {
		t.Fatalf("got %d files", len(files))
	}
	f := files[0]
	if f.OldPath != "old.txt" || f.NewPath != "new.txt" || f.Change != "rename" {
		t.Fatalf("rename lost: %+v", f)
	}
	if f.Path() != "new.txt" {
		t.Fatalf("path %q", f.Path())
	}
	want := []diffLine{
		{Text: " context line", Old: 1, New: 1, Kind: ' '},
		{Text: "-removed line", Old: 2, Kind: '-'},
		{Text: "+added line one", New: 2, Kind: '+'},
		{Text: "+added line two", New: 3, Kind: '+'},
		{Text: "+another added line", New: 4, Kind: '+'},
		{Text: " keep", Old: 10, New: 11, Kind: ' '},
		{Text: "-old tail", Old: 11, Kind: '-'},
	}
	if len(f.Lines) != len(want) {
		t.Fatalf("got %d lines: %+v", len(f.Lines), f.Lines)
	}
	for i, w := range want {
		if f.Lines[i] != w {
			t.Errorf("line %d: got %+v want %+v", i, f.Lines[i], w)
		}
	}
}

func TestParseUnifiedDiffNewDeletedAndNoNewline(t *testing.T) {
	const diff = `diff --git a/new.txt b/new.txt
new file mode 100644
index 0000000..1234567
--- /dev/null
+++ b/new.txt
@@ -0,0 +1,2 @@
+first
+second
\ No newline at end of file
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
index 1234567..0000000
--- a/gone.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-still here
-gone too
`
	files := parseUnifiedDiff(diff)
	if len(files) != 2 {
		t.Fatalf("got %d files: %+v", len(files), files)
	}
	if files[0].Change != "new" || files[0].Path() != "new.txt" {
		t.Errorf("new file: %+v", files[0])
	}
	if len(files[0].Lines) != 3 || files[0].Lines[2].Kind != 'b' || files[0].Lines[2].Text != `\ No newline at end of file` {
		t.Errorf("no-newline marker lost: %+v", files[0].Lines)
	}
	if files[1].Change != "deleted" || files[1].Path() != "gone.txt" {
		t.Errorf("deleted file: %+v", files[1])
	}
	if len(files[1].Lines) != 2 || files[1].Lines[1].Old != 2 {
		t.Errorf("deletion lines: %+v", files[1].Lines)
	}
}

func TestParseUnifiedDiffBinarySkipped(t *testing.T) {
	const diff = `diff --git a/logo.png b/logo.png
index 1234567..89abcde 100644
Binary files a/logo.png and b/logo.png differ
`
	files := parseUnifiedDiff(diff)
	if len(files) != 1 || files[0].Path() != "logo.png" || len(files[0].Lines) != 0 {
		t.Fatalf("binary: %+v", files)
	}
}

// Folding guards against hiding a change: a run of more than 6 unchanged
// lines becomes one bar, and a 3-line run never does. The 8-line run keeps
// 3 lines of context on each side around the hole.
func TestFoldContext(t *testing.T) {
	long := append([]diffLine{{Text: " a", Kind: '-'}}, repeat(diffLine{Text: " ctx", Kind: ' '}, 8)...)
	long = append(long, diffLine{Text: " b", Kind: '+'})
	f := &parsedFileDiff{Lines: long}
	foldContext(f)
	if len(f.Bars) != 1 || f.Bars[0].Count != 2 {
		t.Fatalf("8-line run: bars %+v", f.Bars)
	}
	folded := 0
	for _, l := range f.Lines {
		if l.Folded {
			folded++
		}
	}
	if folded != 2 {
		t.Fatalf("folded %d lines, want 2", folded)
	}

	short := append([]diffLine{{Text: " a", Kind: '-'}}, repeat(diffLine{Text: " ctx", Kind: ' '}, 3)...)
	short = append(short, diffLine{Text: " b", Kind: '+'})
	f2 := &parsedFileDiff{Lines: short}
	foldContext(f2)
	if len(f2.Bars) != 0 {
		t.Fatalf("3-line run folded: %+v", f2.Bars)
	}
}

func repeat(l diffLine, n int) []diffLine {
	out := make([]diffLine, n)
	for i := range out {
		out[i] = l
	}
	return out
}

// The file tree lists folders first, then files, each group by name.
func TestSortTreeFoldersFirst(t *testing.T) {
	entries := []fileEntry{
		{Path: "README.md", Kind: "file"},
		{Path: "src", Kind: "directory"},
		{Path: "main.go", Kind: "file"},
		{Path: "api", Kind: "directory"},
		{Path: "node_modules", Kind: "directory", Ignored: true},
	}
	sortTree(entries)
	want := []string{"api", "node_modules", "src", "README.md", "main.go"}
	var got []string
	for _, e := range entries {
		got = append(got, e.Path)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v want %v", got, want)
	}
}