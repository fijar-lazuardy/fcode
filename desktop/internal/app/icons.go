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
	iconFileCode       = mustIcon("file-code")
	iconFileText       = mustIcon("file-text")
	iconFileCog        = mustIcon("file-cog")
	iconFileImage      = mustIcon("file-image")
	iconFileAudio      = mustIcon("file-audio")
	iconFileVideo      = mustIcon("file-video")
	iconFileArchive    = mustIcon("file-archive")
	iconFileDatabase   = mustIcon("file-database")
	iconCode           = mustIcon("code")
	iconSparkles       = mustIcon("sparkles")
	iconFolder         = mustIcon("folder")
	iconFolderAdd      = mustIcon("folder-plus")
	iconSettings       = mustIcon("settings")
	iconMessage        = mustIcon("message-square")
	iconPanelRight     = mustIcon("panel-right")
	iconChevron        = mustIcon("chevron-down")
	iconChevronUp      = mustIcon("chevron-up")
	iconPencil         = mustIcon("pencil")
	iconClaude         = mustIcon("claude")
	iconOpenAI         = mustIcon("openai")
	iconGitBranch      = mustIcon("git-branch")
	iconGitCommit      = mustIcon("git-commit")
	iconGitPullRequest = mustIcon("git-pull-request")
	iconCircleDot      = mustIcon("circle-dot")
	iconUpload         = mustIcon("upload")
	iconFileDiff       = mustIcon("file-diff")
	iconMessageCircle  = mustIcon("message-circle")
	iconRefresh        = mustIcon("refresh-cw")
	iconPin            = mustIcon("pin")
	iconMore           = mustIcon("more-vertical")
	iconArchive        = mustIcon("archive")
	iconGauge          = mustIcon("gauge")
	iconTicket         = mustIcon("ticket")
	iconTrendingUp     = mustIcon("trending-up")
	iconTrendingDown   = mustIcon("trending-down")
	iconLock           = mustIcon("lock")
	iconListTodo       = mustIcon("list-todo")
	iconShieldCheck    = mustIcon("shield-check")
	iconShieldOff      = mustIcon("shield-off")
	iconArrowLeft      = mustIcon("arrow-left")
	iconPalette        = mustIcon("palette")
	iconKeyboard       = mustIcon("keyboard")
	iconServer         = mustIcon("server")
)

// antigravityLogo is a bitmap: its soft color blend has no SVG.
//
//go:embed icons/antigravity.png
var antigravityPNG []byte

var antigravityLogo = func() *ui.Bitmap {
	b, err := ui.DecodeBitmap(antigravityPNG)
	if err != nil {
		panic(err)
	}
	return b
}()

var claudeOrange = ui.Hex("#D97757")

// fileIconFor returns the icon for a workspace file by extension, and a
// color for it: "" keeps the label's color. Defined in changespanel.go.
var (
	fileIconGo       = ui.Hex("#00ADD8")
	fileIconTS       = ui.Hex("#3178C6")
	fileIconJSON     = ui.Hex("#E8B33D")
	fileIconToml     = ui.Color{}
	fileIconHTML     = ui.Hex("#E34F26")
	fileIconCSS      = ui.Hex("#663399")
	fileIconImage    = ui.Hex("#A371F7")
	fileIconPDF      = ui.Hex("#F85149")
	fileIconTerminal = ui.Hex("#7EE787")
	fileIconPy       = ui.Hex("#FFD43D")
	fileIconRust     = ui.Hex("#DEA584")
	fileIconJava     = ui.Hex("#ED8B00")
	fileIconC        = ui.Hex("#659AD2")
	fileIconRuby     = ui.Hex("#CC342D")
	fileIconDocker   = ui.Hex("#2496ED")
	fileIconDatabase = ui.Hex("#79C0FF")
	fileIconMuted    = ui.Color{}
)

// providerIcon draws a provider's glyph, or its initials where there is none.
func providerIcon(c *ui.Context, driver, name string, size float32) ui.Element {
	switch driver {
	case "claudeAgent":
		return ui.Icon(c, iconClaude).FontSize(size).TextColor(claudeOrange)
	case "codex":
		return ui.Icon(c, iconOpenAI).FontSize(size)
	case "antigravity":
		return ui.Image(c, antigravityLogo).Size(size, size)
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
