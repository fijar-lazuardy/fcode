package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// attachmentsOnly stands for the text of a message of files alone, as
// packages/shared/src/composerContextReferences.ts has it: agents need some text.
const attachmentsOnly = "[User attached one or more files without additional text. Respond using the conversation context and the attached files.]"

// sentText is the text to show of a sent message.
func sentText(sent string) string {
	if sent == attachmentsOnly {
		return ""
	}
	return sent
}

// textToSend is a message as the server takes it.
func textToSend(quotes []quote, comments []state.ReviewComment, text string, atts []attachment) string {
	if text = withComments(comments, withQuotes(quotes, text)); text == "" && len(atts) > 0 {
		return attachmentsOnly
	}
	return text
}

var errUploadStopped = errors.New("the upload was cancelled")

// failedUpload is what to say of a message or answer that was not sent:
// nothing if the user stopped it.
func failedUpload(what string, err error) string {
	if errors.Is(err, errUploadStopped) {
		return ""
	}
	return what + friendly(err)
}

// uploading is how far the files of a message or an answer are.
type uploading struct {
	at, of int
	stop   context.CancelFunc
}

// uploadRow says how far the upload for a draft is, with a way to stop it.
func (a *App) uploadRow(key string) {
	up := live(a, func() uploading { return a.uploads[key] })
	ui.Show(func() bool { return up().of > 0 }, func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				if up().of == 1 {
					return "Uploading 1 file…"
				}
				return fmt.Sprintf("Uploading %d of %d…", up().at, up().of)
			}).Style(fontSize(11), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
			ui.Button("Cancel").Label("Cancel the upload").Style(fontSize(11), style.Padding(3, 8)).
				OnClick(a.do(func() {
					if stop := a.uploads[key].stop; stop != nil {
						stop()
					}
				}))
		})
	})
}
