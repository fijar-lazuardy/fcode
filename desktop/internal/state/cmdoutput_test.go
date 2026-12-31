package state

import (
	"strings"
	"testing"
)

func TestCommandOutputReplaceAndAppend(t *testing.T) {
	o := NewCommandOutput()
	if !o.Running {
		t.Fatal("expected new CommandOutput to start running")
	}

	o.Apply(CommandOutputFrame{Kind: "replace", Text: "\x1b[32mhello\x1b[0m\n", Running: true})
	if got := o.Text(); got != "hello\n" {
		t.Fatalf("after replace: got %q, want %q", got, "hello\n")
	}
	if !o.Running || o.Truncated {
		t.Fatalf("unexpected flags after replace: running=%v truncated=%v", o.Running, o.Truncated)
	}

	o.Apply(CommandOutputFrame{Kind: "append", Text: "world", Running: true})
	if got := o.Text(); got != "hello\nworld" {
		t.Fatalf("after append: got %q, want %q", got, "hello\nworld")
	}

	o.Apply(CommandOutputFrame{Kind: "append", Text: "", Running: false})
	if o.Running {
		t.Fatal("expected Running=false after final frame")
	}
	if got := o.Text(); got != "hello\nworld" {
		t.Fatalf("after completion frame: got %q, want %q", got, "hello\nworld")
	}

	o.Apply(CommandOutputFrame{Kind: "replace", Text: "reset", Truncated: true, Running: false})
	if got := o.Text(); got != "reset" || !o.Truncated || o.Running {
		t.Fatalf("after second replace: text=%q truncated=%v running=%v", got, o.Truncated, o.Running)
	}
}

func TestCommandOutputCarriageReturnAndEraseLine(t *testing.T) {
	o := NewCommandOutput()
	o.Apply(CommandOutputFrame{Kind: "replace", Text: "downloading 10%", Running: true})
	o.Apply(CommandOutputFrame{Kind: "append", Text: "\rdownloading 50%", Running: true})
	if got := o.Text(); got != "downloading 50%" {
		t.Fatalf("after \\r overwrite: got %q", got)
	}
	o.Apply(CommandOutputFrame{Kind: "append", Text: "\x1b[2K\rdone", Running: true})
	if got := o.Text(); got != "done" {
		t.Fatalf("after CSI 2K + \\r: got %q, want %q", got, "done")
	}
	o.Apply(CommandOutputFrame{Kind: "append", Text: "\bX", Running: true})
	if got := o.Text(); got != "donX" {
		t.Fatalf("after backspace overwrite: got %q, want %q", got, "donX")
	}
}

func TestCommandOutputCursorAndStripSequences(t *testing.T) {
	o := NewCommandOutput()
	o.Apply(CommandOutputFrame{
		Kind:    "replace",
		Text:    "\x1b]0;build\x07line1\nline2\nline3\x1b[1A\x1b[2G\x1b[1;31mOK\x1b[0m\x1b[K",
		Running: true,
	})
	want := "line1\nlOK\nline3"
	if got := o.Text(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCommandOutputSplitEscapeAcrossAppend(t *testing.T) {
	o := NewCommandOutput()
	o.Apply(CommandOutputFrame{Kind: "replace", Text: "ok \x1b[3", Running: true})
	if got := o.Text(); got != "ok " {
		t.Fatalf("partial escape leaked: %q", got)
	}
	o.Apply(CommandOutputFrame{Kind: "append", Text: "1mFAIL\x1b[0m", Running: true})
	if got := o.Text(); got != "ok FAIL" {
		t.Fatalf("split SGR failed: got %q, want %q", got, "ok FAIL")
	}

	o.Apply(CommandOutputFrame{Kind: "append", Text: "\nwait\x1b[2", Running: true})
	o.Apply(CommandOutputFrame{Kind: "append", Text: "K\rreplaced", Running: true})
	if got := o.Text(); got != "ok FAIL\nreplaced" {
		t.Fatalf("split CSI 2K failed: got %q", got)
	}
}

func TestCommandOutputTruncatesTailAt64KiB(t *testing.T) {
	o := NewCommandOutput()
	var b strings.Builder
	for i := range 2000 {
		b.WriteString(strings.Repeat("x", 45))
		b.WriteByte('\n')
		if i == 1999 {
			b.WriteString("THE END")
		}
	}
	o.Apply(CommandOutputFrame{Kind: "replace", Text: b.String(), Running: true})
	got := o.Text()
	if !o.Truncated {
		t.Fatal("expected Truncated=true after exceeding 64 KiB")
	}
	if len(got) > CommandOutputTailBytes {
		t.Fatalf("got %d bytes, want <= %d", len(got), CommandOutputTailBytes)
	}
	if !strings.HasSuffix(got, "THE END") {
		t.Fatalf("tail lost end marker: suffix=%q", got[max(0, len(got)-30):])
	}
	// Earlier truncation must persist on subsequent small appends.
	o.Apply(CommandOutputFrame{Kind: "append", Text: "!", Running: false})
	if !o.Truncated || o.Running {
		t.Fatalf("expected truncated=true running=false, got %v %v", o.Truncated, o.Running)
	}
}
