package app

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// copyReport puts what a bug report needs on the clipboard.
func (a *App) copyReport(e *Env, u *upkeepPage) {
	u.copying = true
	finish := func() {
		u.copying = false
		if a.refs.window == nil || e.upkeep.page != u {
			return
		}
		a.refs.window.WriteClipboard(a.serverReport(e, u))
		a.toast = "Report copied. Read it through before you share it."
	}
	if u.failuresRead {
		finish()
		return
	}
	a.loadErrors(e, u, finish)
}

// serverReport names programs without their arguments and leaves out folders,
// addresses, account names and the server's own name.
func (a *App) serverReport(e *Env, u *upkeepPage) string {
	e.lock()
	defer e.unlock()
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("fcode report, %s", time.Now().UTC().Format("2006-01-02 15:04 UTC"))
	line("App: %s on %s/%s", buildName(a.opts.Version), runtime.GOOS, runtime.GOARCH)
	line("Server: %s", firstNonEmpty(hostLine(e.config.ServerVersion, u.host), "not known"))
	if u.database != nil {
		line("Database: %s, %s of it empty", byteSize(int64(u.database.DatabaseBytes)), byteSize(int64(u.database.ReclaimableBytes)))
	}
	if u.report != nil {
		line("Cleanup: %s", cleanupResult(u.report))
	}
	line("\nProvider CLIs:")
	for _, p := range e.config.Providers {
		if !p.Installed {
			continue
		}
		latest := ""
		if newer := p.Newer(); newer != "" {
			latest = ", " + newer + " available"
		}
		line("- %s %s%s, %s", p.Driver, firstNonEmpty(p.CLIVersion(), "version not known"), latest, p.Status)
	}
	line("\nRunning:")
	for _, p := range u.processes.Processes {
		line("- %s: %.0f%% CPU, %s, for %s", scrub(p.Name()), p.CPUPercent, byteSize(p.Memory), p.Elapsed)
	}
	if u.processes.Problem != "" {
		line("- %s", scrub(u.processes.Problem))
	}
	line("\nErrors:")
	for _, f := range u.failures {
		line("- %s: %s", failureTimes(f), cut(scrub(f.Text), 300))
	}
	switch {
	case u.errorsProblem != "":
		line("- not read: %s", scrub(u.errorsProblem))
	case len(u.failures) == 0:
		line("- none")
	}
	return b.String()
}

// scrubbed is what an error's text may hold that is nobody's business: a
// shorter take on apps/server/src/feedback/scrubFeedback.ts. Broader ones go
// first, so that no part of a match is left standing.
var scrubbed = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>]+`),
	regexp.MustCompile("(?:\"|'|`)(?:/|~/|[A-Za-z]:[\\\\/]|\\\\\\\\)[^\"'`\\n]*(?:\"|'|`)"),
	regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+\S+`),
	regexp.MustCompile(`(?i)[\w-]*(?:token|secret|password|passwd|passphrase|api[_-]?key|authorization|cookie|credential)[\w-]*["']?\s*[:=]\s*(?:"[^"]*"|'[^']*'|\S+)`),
	regexp.MustCompile(`(?i)\s--?[\w-]*(?:token|secret|password|key)[\w-]*\s+\S+`),
	regexp.MustCompile("[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]+@[A-Za-z0-9.-]+"),
	regexp.MustCompile(`(?:~|\b[A-Za-z]:)?[\\/][^\s"'<>(){},;:|]+[\\/][^\s"'<>(){},;:|]*`),
	regexp.MustCompile(`\b(?:sk-|[sprk]k_live_|gh[pousr]_|github_pat_|glpat-|xox[abprs]-|xapp-|npm_|hf_|AIza|AKIA|ASIA|eyJ)[A-Za-z0-9_.-]{8,}`),
	regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`),
}

var longRun = regexp.MustCompile(`[A-Za-z0-9_+=-]{20,}`)

func scrub(text string) string {
	const hidden = "[hidden]"
	for _, re := range scrubbed {
		text = re.ReplaceAllString(text, hidden)
	}
	// Long names have few digits; keys, hashes and ids have many.
	return longRun.ReplaceAllStringFunc(text, func(run string) string {
		digits := 0
		for _, r := range run {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 2 || len(run) >= 40 {
			return hidden
		}
		return run
	})
}
