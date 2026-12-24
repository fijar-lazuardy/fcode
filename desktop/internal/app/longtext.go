package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
)

// longWord is how long a word may get before its text breaks its lines
// anywhere. MyGo's time to find where a word breaks grows with the square of
// its length: 120,000 characters of base64 take it many seconds.
const longWord = 1000

// hasLongWord reports a word over longWord characters, as in a data URL.
func hasLongWord(text string) bool {
	n := 0
	for _, r := range text {
		// From Thai on, scripts such as Chinese break lines without spaces.
		if n++; unicode.IsSpace(r) || r >= 0x0E00 {
			n = 0
		}
		if n > longWord {
			return true
		}
	}
	return false
}

// breakLong keeps a giant word in text from freezing the app. It goes on
// whatever shows text of any length.
func breakLong(text func() string) style.Attr {
	return style.BreakAll(func() bool { return hasLongWord(text()) })
}

// pasteLongText attaches a pasted text that no message could hold as a file,
// returning whether it took the paste.
func (a *App) pasteLongText(key, text string) bool {
	if tooLong(text) == "" {
		return false
	}
	switch {
	case len(text) > maxFileBytes:
		a.sendErr = "Not pasted: the text is over 50 MB"
		return true
	case len(a.attachments[key]) >= maxAttachments:
		a.sendErr = fmt.Sprintf("Not pasted: a message takes up to %d files", maxAttachments)
		return true
	}
	taken := func(name string) bool {
		return slices.ContainsFunc(a.attachments[key], func(at attachment) bool { return strings.EqualFold(at.name, name) })
	}
	name := "pasted-text.txt"
	for n := 2; taken(name); n++ {
		name = fmt.Sprintf("pasted-text-%d.txt", n)
	}
	a.nextAttachment++
	at := makeFileAttachment(name, "text/plain", "", int64(len(text)))
	at.id, at.data = a.nextAttachment, []byte(text)
	a.attachments[key] = append(a.attachments[key], at)
	a.toast = "Too long for a message, so attached as " + name
	return true
}
