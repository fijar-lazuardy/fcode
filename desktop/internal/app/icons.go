package app

import (
	"embed"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Interface icons are Lucide's (ISC license); the provider glyphs come from
// apps/mobile/src/components/ProviderIcon.tsx.
//
//go:embed icons/*.svg
var iconFiles embed.FS

func mustIcon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	iconPaperclip      = mustIcon("paperclip")
	iconArrowUp        = mustIcon("arrow-up")
	iconStop           = mustIcon("stop")
	iconSearch         = mustIcon("search")
	iconCheck          = mustIcon("check")
	iconX              = mustIcon("x")
	iconZap            = mustIcon("zap")
	iconImage          = mustIcon("image")
	iconEye            = mustIcon("eye")
	iconNewThread      = mustIcon("square-pen")
	iconFile           = mustIcon("file")
	iconCode           = mustIcon("code")
	iconSparkles       = mustIcon("sparkles")
	iconFolder         = mustIcon("folder")
	iconFolderAdd      = mustIcon("folder-plus")
	iconSettings       = mustIcon("settings")
	iconMessage        = mustIcon("message-square")
	iconPanelRight     = mustIcon("panel-right")
	iconChevron        = mustIcon("chevron-down")
	iconClaude         = mustIcon("claude")
	iconOpenAI         = mustIcon("openai")
	iconGitBranch      = mustIcon("git-branch")
	iconGitCommit      = mustIcon("git-commit")
	iconGitPullRequest = mustIcon("git-pull-request")
	iconUpload         = mustIcon("upload")
	iconFileDiff       = mustIcon("file-diff")
	iconMessageCircle  = mustIcon("message-circle")
	iconRefresh        = mustIcon("refresh-cw")
	iconPin            = mustIcon("pin")
	iconMore           = mustIcon("more-vertical")
)

var claudeOrange = ui.Hex("#D97757")

// providerIcon draws a provider's glyph, or its initials where there is none.
func providerIcon(c *ui.Context, driver, name string, size float32) ui.Element {
	switch driver {
	case "claudeAgent":
		return ui.Icon(c, iconClaude).FontSize(size).TextColor(claudeOrange)
	case "codex":
		return ui.Icon(c, iconOpenAI).FontSize(size)
	}
	initials := ""
	for _, w := range strings.Fields(name) {
		if r := []rune(w); len(r) > 0 && unicode.IsLetter(r[0]) {
			initials += string(unicode.ToUpper(r[0]))
		}
		if len(initials) == 2 {
			break
		}
	}
	if initials == "" {
		initials = "?"
	}
	return ui.Text(c, initials).FontSize(size * 0.6).Bold().TextColor(c.Theme().TextMuted)
}
