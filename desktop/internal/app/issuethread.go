package app

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// draftIssue is what a draft keeps of an issue: enough to name and link it, and
// not its body and comments.
type draftIssue struct {
	ProjectID, Tracker, Host, Scope, Key, DisplayKey, Title, URL string
}

// startIssueThread opens the new-thread page of a project with the issue added
// to its draft, and has the thread that draft starts linked to the issue.
func (a *App) startIssueThread(e *Env, projectID string, issue *issueDetail) {
	a.getIssuePanel(e, projectID).open.Set(false)
	key := e.ID() + "/new/" + projectID
	a.draftIssues[key] = append(a.draftIssues[key], draftIssue{
		ProjectID: issue.ProjectID, Tracker: issue.Tracker, Host: issue.Host, Scope: issue.Scope,
		Key: issue.Key, DisplayKey: issue.DisplayKey, Title: issue.Title, URL: issue.URL,
	})
	if text := a.draftText(key); !namesURL(text, issue.URL) {
		if had := strings.TrimSpace(text); had != "" {
			text = had + "\n\n"
		} else {
			text = ""
		}
		// The blank line keeps what is written next out of the URL.
		a.draft(key).Set(text + issuePrompt(issue) + "\n\n")
	}
	a.choose(itemID("new", e.ID(), projectID))
}

// issuePrompt names an issue to an agent. Its body and comments are left for
// the agent to fetch.
func issuePrompt(issue *issueDetail) string {
	return "Work on issue " + issue.DisplayKey + ": " + plainLine(issue.Title) + "\n" + issue.URL
}

// plainLine is text a stranger wrote, such as a title, for a message to an
// agent: it stays on its line, opens no code, and has no characters the user
// cannot see.
func plainLine(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '`':
			return '\''
		case unicode.IsSpace(r):
			return ' '
		case unicode.In(r, unicode.Cc, unicode.Cf):
			return -1
		}
		return r
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// namesURL reports whether text has url itself, not a longer one it begins,
// as issue 7's begins issue 70's.
func namesURL(text, url string) bool {
	for _, after := range strings.Split(text, url)[1:] {
		if r, _ := utf8.DecodeRuneInString(after); !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// takeDraftIssues hands a draft's issues to the launch of its message.
func (a *App) takeDraftIssues(key string) []draftIssue {
	issues := a.draftIssues[key]
	delete(a.draftIssues, key)
	return issues
}

// linkIssues links a new thread to those of its draft's issues that the
// message still names. The thread stands whether or not a link is made.
func (a *App) linkIssues(e *Env, threadID, text string, issues []draftIssue) {
	linked := map[string]bool{}
	for _, issue := range issues {
		if linked[issue.URL] || !namesURL(text, issue.URL) {
			continue
		}
		linked[issue.URL] = true
		a.threadCommand(e, "thread.issue.link", threadID, map[string]any{
			"tracker": issue.Tracker, "host": issue.Host, "scope": issue.Scope, "key": issue.Key,
			"projectId": issue.ProjectID, "url": issue.URL, "displayKey": issue.DisplayKey, "title": issue.Title,
			"source": "manual",
		}, "", func(err error) {
			if err != nil {
				a.toast = "The thread started, but was not linked to " + issue.DisplayKey + ": " + friendly(err)
			}
		})
	}
}
