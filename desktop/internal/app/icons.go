package app

import (
	"embed"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Interface icons are Lucide's (ISC license); the provider glyphs come from
// apps/mobile/src/components/ProviderIcon.tsx, and Grok's from Lobe Icons (MIT).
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
	iconPlay           = mustIcon("play")
	iconQuote          = mustIcon("quote")
	iconInfo           = mustIcon("info")
	iconInbox          = mustIcon("inbox")
	iconSearch         = mustIcon("search")
	iconCheck          = mustIcon("check")
	iconX              = mustIcon("x")
	iconMinus          = mustIcon("minus")
	iconSquare         = mustIcon("square")
	iconLokal          = mustIcon("lokal-mark")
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
	iconFolderGit2     = mustIcon("folder-git-2")
	iconSettings       = mustIcon("settings")
	iconMessage        = mustIcon("message-square")
	iconPanelLeft      = mustIcon("panel-left")
	iconPanelRight     = mustIcon("panel-right")
	iconChevron        = mustIcon("chevron-down")
	iconChevronUp      = mustIcon("chevron-up")
	iconPencil         = mustIcon("pencil")
	iconClaude         = mustIcon("claude")
	iconOpenAI         = mustIcon("openai")
	iconGitBranch      = mustIcon("git-branch")
	iconGitBranchPlus  = mustIcon("git-branch-plus")
	iconGitCommit      = mustIcon("git-commit")
	iconGitPullRequest = mustIcon("git-pull-request")
	iconCircleDot      = mustIcon("circle-dot")
	iconCircle         = mustIcon("circle")
	iconSkip           = mustIcon("skip-forward")
	iconUpload         = mustIcon("upload")
	iconDownload       = mustIcon("download")
	iconCopy           = mustIcon("copy")
	iconFileDiff       = mustIcon("file-diff")
	iconMessageCircle  = mustIcon("message-circle")
	iconRefresh        = mustIcon("refresh-cw")
	iconPin            = mustIcon("pin")
	iconMore           = mustIcon("more-vertical")
	iconArchive        = mustIcon("archive")
	iconGauge          = mustIcon("gauge")
	iconWrench         = mustIcon("wrench")
	iconTicket         = mustIcon("ticket")
	iconUsers          = mustIcon("users")
	iconTrendingUp     = mustIcon("trending-up")
	iconTrendingDown   = mustIcon("trending-down")
	iconLock           = mustIcon("lock")
	iconListTodo       = mustIcon("list-todo")
	iconShield         = mustIcon("shield")
	iconShieldCheck    = mustIcon("shield-check")
	iconShieldOff      = mustIcon("shield-off")
	iconArrowLeft      = mustIcon("arrow-left")
	iconArrowRight     = mustIcon("arrow-right")
	iconPalette        = mustIcon("palette")
	iconKeyboard       = mustIcon("keyboard")
	iconServer         = mustIcon("server")
	iconMonitor        = mustIcon("monitor")
	iconBell           = mustIcon("bell")
	iconCircleAlert    = mustIcon("circle-alert")
	iconCircleCheck    = mustIcon("circle-check")
	iconTriangleAlert  = mustIcon("triangle-alert")
	iconStar           = mustIcon("star")
	iconStarFilled     = mustIcon("star-filled")
	iconClock          = mustIcon("clock")
	iconFilter         = mustIcon("list-filter")
	iconGrip           = mustIcon("grip-vertical")
	iconEllipsis       = mustIcon("ellipsis")
	iconPlus           = mustIcon("plus")
	iconTrash          = mustIcon("trash-2")
	iconArrowDown      = mustIcon("arrow-down")
	iconArrowToTop     = mustIcon("arrow-up-to-line")
	iconZapFilled      = mustIcon("zap-filled")
	iconGrok           = mustIcon("grok")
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

var claudeOrange = s.Hex("#D97757")

// fileIconFor returns the icon for a workspace file by extension, and a
// color for it: "" keeps the label's color. Defined in changespanel.go.
var (
	fileIconGo       = s.Hex("#00ADD8")
	fileIconTS       = s.Hex("#3178C6")
	fileIconJSON     = s.Hex("#E8B33D")
	fileIconToml     = s.Color{}
	fileIconHTML     = s.Hex("#E34F26")
	fileIconCSS      = s.Hex("#663399")
	fileIconImage    = s.Hex("#A371F7")
	fileIconPDF      = s.Hex("#F85149")
	fileIconTerminal = s.Hex("#7EE787")
	fileIconPy       = s.Hex("#FFD43D")
	fileIconRust     = s.Hex("#DEA584")
	fileIconJava     = s.Hex("#ED8B00")
	fileIconC        = s.Hex("#659AD2")
	fileIconRuby     = s.Hex("#CC342D")
	fileIconDocker   = s.Hex("#2496ED")
	fileIconDatabase = s.Hex("#79C0FF")
	fileIconMuted    = s.Color{}
)

// providerIcon draws a provider's glyph, or its initials where there is none.
func providerIcon(driver, name string, size float32) ui.Element {
	switch driver {
	case "claudeAgent":
		return ui.Icon(iconClaude).Style(iconSize(size), s.TextColor(claudeOrange))
	case "codex":
		return ui.Icon(iconOpenAI).Style(iconSize(size))
	case "grok":
		return ui.Icon(iconGrok).Style(iconSize(size))
	case "antigravity":
		return ui.Image(antigravityLogo).Style(s.Width(scaled(size)), s.Height(scaled(size)))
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
	return ui.Text(initials).Style(s.FontSize(scaled(size*0.6)), semibold, s.TextColor(s.Palette.TextMuted))
}
