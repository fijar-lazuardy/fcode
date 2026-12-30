package state

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// The limits of a review-comment record, as packages/contracts has them.
const (
	MaxReviewCommentText = 16_000
	MaxReviewCommentDiff = 32_000
	MaxContextRecords    = 200
	maxContextLabel      = 200
)

const reviewKind = "review-comment"

// ReviewComment is a review-comment context record: a comment on lines of a
// diff, with the piece of diff it was written on.
type ReviewComment struct {
	ContextID     string  `json:"contextId"`
	Label         string  `json:"label"`
	SectionID     string  `json:"sectionId"`
	SectionTitle  string  `json:"sectionTitle"`
	FilePath      string  `json:"filePath"`
	StartIndex    int     `json:"startIndex"`
	EndIndex      int     `json:"endIndex"`
	RangeLabel    string  `json:"rangeLabel"`
	Text          string  `json:"text"`
	Diff          string  `json:"diff"`
	FenceLanguage string  `json:"fenceLanguage,omitempty"`
	PullRequestOf RawJSON `json:"pullRequest,omitempty"`
}

// RawJSON is JSON carried as it is, in a string so that comments compare.
type RawJSON string

func (r RawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }

func (r *RawJSON) UnmarshalJSON(data []byte) error {
	if string(data) != "null" {
		*r = RawJSON(data)
	}
	return nil
}

// PullRequest reports a reference to a pull request or a file of it, as the
// phone attaches them; it has no lines.
func (c ReviewComment) PullRequest() bool { return strings.HasPrefix(c.SectionID, "pull-request:") }

// Record is the comment as the server takes it.
func (c ReviewComment) Record() map[string]any {
	out := map[string]any{
		"version": 1, "kind": reviewKind, "contextId": c.ContextID, "label": ContextLabel(c.Label),
		"sectionId": c.SectionID, "sectionTitle": c.SectionTitle, "filePath": c.FilePath,
		"startIndex": c.StartIndex, "endIndex": c.EndIndex, "rangeLabel": c.RangeLabel,
		"text": c.Text, "diff": c.Diff,
	}
	if c.FenceLanguage != "" {
		out["fenceLanguage"] = c.FenceLanguage
	}
	if c.PullRequestOf != "" {
		out["pullRequest"] = c.PullRequestOf
	}
	return out
}

// Link is what stands for the comment in the text of its message. The agent
// reads only the records its text links to.
func (c ReviewComment) Link() string {
	return "[" + ContextLabel(c.Label) + "](t3-context://v1/" + reviewKind + "/" + c.ContextID + ")"
}

var labelBreakers = regexp.MustCompile(`[\[\]\\\r\n\s]+`)

// ContextLabel is sanitizeComposerContextLabel: what a link's label may hold.
// The server skips a link it cannot read, so it has to be right.
func ContextLabel(label string) string {
	label = strings.TrimSpace(labelBreakers.ReplaceAllString(label, " "))
	units := utf16.Encode([]rune(label))
	if len(units) > maxContextLabel {
		end := maxContextLabel
		if units[end-1] >= 0xd800 && units[end-1] <= 0xdbff {
			end--
		}
		label = string(utf16.Decode(units[:end]))
	}
	if label == "" {
		return reviewKind
	}
	return label
}

// ContextRecords are the raw records of a message's context, so that saving
// a message keeps the kinds this app does not know.
func ContextRecords(context json.RawMessage) []json.RawMessage {
	var c struct {
		Records []json.RawMessage `json:"records"`
	}
	_ = json.Unmarshal(context, &c)
	return c.Records
}

// ReviewCommentOf reads a record that is a review comment.
func ReviewCommentOf(raw json.RawMessage) (ReviewComment, bool) {
	var r struct {
		Kind string `json:"kind"`
		ReviewComment
	}
	if json.Unmarshal(raw, &r) != nil || r.Kind != reviewKind || r.ContextID == "" {
		return ReviewComment{}, false
	}
	return r.ReviewComment, true
}

var (
	reviewLink = regexp.MustCompile(`\[[^\[\]\n]{0,512}\]\(t3-context://v1/review-comment/([A-Za-z0-9_-]{1,128})\)`)
	// The form older phone apps wrote comments in.
	legacyReview = regexp.MustCompile(`(?s)<review_comment\b([^>]*)>(.*?)</review_comment>`)
	legacyAttr   = regexp.MustCompile(`(\w+)="([^"]*)"`)
	legacyFence  = regexp.MustCompile("(?m)^`{3,}[^\n]*$")
)

var contextLink = regexp.MustCompile(`\[([^\[\]\n]{0,512})\]\(t3-context://v1/[a-z0-9-]+/([A-Za-z0-9_-]{1,128})\)`)

// PlainContextLinks is text with its links to records as plain labels, for
// text that goes on without them. A mention reads as the path it is of.
func PlainContextLinks(text string, records []json.RawMessage) string {
	paths := map[string]string{}
	for _, raw := range records {
		var r struct {
			Kind, ContextID, Path string
		}
		if json.Unmarshal(raw, &r) == nil && r.Kind == "mention" && r.Path != "" {
			paths[r.ContextID] = "`" + r.Path + "`"
		}
	}
	return contextLink.ReplaceAllStringFunc(text, func(link string) string {
		m := contextLink.FindStringSubmatch(link)
		if path := paths[m[2]]; path != "" {
			return path
		}
		return m[1]
	})
}

// UnlinkComments is a message's text without the links to these comments,
// and without the lines that leaves blank. Every other link stays.
func UnlinkComments(text string, comments []ReviewComment) string {
	ids := map[string]bool{}
	for _, c := range comments {
		ids[c.ContextID] = true
	}
	mine := func(link string) bool { return ids[reviewLink.FindStringSubmatch(link)[1]] }
	var out []string
	changed := false
	for _, line := range strings.Split(text, "\n") {
		rest := reviewLink.ReplaceAllStringFunc(line, func(link string) string {
			if mine(link) {
				return ""
			}
			return link
		})
		if rest == line {
			out = append(out, line)
			continue
		}
		changed = true
		if strings.TrimSpace(rest) != "" {
			out = append(out, strings.TrimRight(rest, " \t"))
		}
	}
	if !changed {
		return text
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// LinkedComments are the records that are comments and that text links to,
// in the order it names them.
func LinkedComments(text string, records []json.RawMessage) []ReviewComment {
	byID := map[string]ReviewComment{}
	for _, raw := range records {
		if c, ok := ReviewCommentOf(raw); ok {
			byID[c.ContextID] = c
		}
	}
	var out []ReviewComment
	for _, m := range reviewLink.FindAllStringSubmatch(text, -1) {
		if c, ok := byID[m[1]]; ok {
			out = append(out, c)
			delete(byID, m[1])
		}
	}
	return out
}

// SentComments are the comments a sent message shows, in the order its text
// names them, and the text without them.
func SentComments(text string, records []json.RawMessage) ([]ReviewComment, string) {
	var out []ReviewComment
	if strings.Contains(text, "<review_comment") {
		for i, m := range legacyReview.FindAllStringSubmatch(text, -1) {
			out = append(out, legacyComment(i, m[1], m[2]))
		}
		text = strings.TrimSpace(legacyReview.ReplaceAllString(text, ""))
	}
	linked := LinkedComments(text, records)
	return append(out, linked...), UnlinkComments(text, linked)
}

func legacyComment(i int, attrs, body string) ReviewComment {
	values := map[string]string{}
	unescape := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&amp;", "&")
	for _, m := range legacyAttr.FindAllStringSubmatch(attrs, -1) {
		values[m[1]] = unescape.Replace(m[2])
	}
	c := ReviewComment{
		ContextID: "legacy-" + strconv.Itoa(i), SectionID: values["sectionId"], SectionTitle: values["sectionTitle"],
		FilePath: values["filePath"], RangeLabel: values["rangeLabel"], Text: body,
	}
	// The comment, then a fence holding the diff.
	if at := legacyFence.FindAllStringIndex(body, -1); len(at) >= 2 {
		open, end := at[len(at)-2], at[len(at)-1]
		c.Text, c.Diff = body[:open[0]], strings.Trim(body[open[1]:end[0]], "\n")
	}
	c.Text = strings.TrimSpace(c.Text)
	return c
}

// StripReviewLinks is a piece of a message without the links to comments, for
// text whose records are not at hand, as a search result's.
func StripReviewLinks(text string) string { return reviewLink.ReplaceAllString(text, "") }
