package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The rules from DESIGN_RULES.md that the view code can be checked for from
// source. The baseline in testdata/design_baseline.txt is a ratchet: a count
// may not rise, and may not fall without the baseline being updated. Step 10
// deletes the baseline and its code.
type designViolation struct {
	rule, file, fn, detail string
}

type designException struct {
	rule, file, fn, reason string // fn "*" matches any function (including package-level declarations)
}

var designExceptions = []designException{
	// Colours.
	{"colour", "theme.go", "*", "palette values and the four named shadows/scrims"},
	{"colour", "codecolors.go", "*", "syntax colours"},
	{"colour", "icons.go", "*", "brand and file icons, initials"},
	{"colour", "projecticon.go", "*", "user-chosen project colours, initials"},
	{"colour", "pullrequests.go", "parseHexColor", "forge label colours"},
	{"colour", "mermaid.go", "textOn", "ink on coloured diagram nodes"},
	{"colour", "pdfpreview.go", "pdfPageView", "PDF paper"},
	{"colour", "usage.go", "usageColor", "provider colours for chart lines and icons"},
	{"colour", "settings.go", "paletteSwatch", "palette preview swatches"},
	// Miniature previews in Settings.
	{"gap", "settings.go", "paletteSwatch", "palette preview swatch"},
	{"gap", "settings.go", "codeSwatch", "code preview swatch"},
	{"corner", "settings.go", "paletteSwatch", "palette preview swatch"},
	{"corner", "settings.go", "codeSwatch", "code preview swatch"},
	// Where the named sizes are defined.
	{"textsize", "textsize.go", "textAt", "the named text styles"},
	{"textsize", "theme.go", "tooltipLook", "textSmall as values that stay"},
	{"textsize", "textsize.go", "iconSize", "the named icon sizes"},
	{"textsize", "textsize.go", "iconText", "a thread row's icon at the thread size"},
	{"textsize", "textsize.go", "titleText", "a thread row's text at the thread size"},
	{"textsize", "textsize.go", "detailText", "a thread row's text at the thread size"},
	{"textsize", "textsize.go", "", "the named text styles"},
	// Invisible text for a selection across a TeX block.
	{"textsize", "math.go", "mathBlock", "invisible text for copying"},
	// Initials.
	{"textsize", "projecticon.go", "projectIcon", "project initials"},
	{"textsize", "icons.go", "providerIcon", "provider initials"},
	{"weight", "projecticon.go", "projectIcon", "project initials"},
	// Strings the server sends, compared and never shown.
	{"statusword", "agentrequests.go", "agentRequestLabel", "server strings"},
	{"statusword", "app.go", "syncWorkFolder", "diff source id"},
	{"statusword", "branches.go", "switchBranch", "diff source id"},
	{"statusword", "changespanel.go", "changesBody", "diff source id"},
	{"statusword", "changespanel.go", "changesCounts", "diff source id"},
	{"statusword", "changespanel.go", "changesView", "diff source id"},
	{"statusword", "changespanel.go", "cut", "diff source id"},
	{"statusword", "changespanel.go", "", "diff source ids"},
	{"statusword", "childthreads.go", "findAppOwnedSubagent", "server strings"},
	{"statusword", "childthreads.go", "stateOfChild", "server strings"},
	{"statusword", "commandpalette.go", "paletteCommands", "entry id"},
	{"statusword", "comments.go", "jumpToComment", "diff source id"},
	{"statusword", "commit.go", "runGitAction", "diff source id"},
	{"statusword", "diffview.go", "fileChangeTurnItem", "server strings"},
	{"statusword", "gitpanel.go", "getGitPanel", "diff source id"},
	{"statusword", "gitpanel.go", "loadGitStatusInto", "diff source id"},
	{"statusword", "maintenance.go", "cleanupEntry", "server strings"},
	{"statusword", "maintenance.go", "providerVersion", "server strings"},
	{"statusword", "notify.go", "noticeStillRelevant", "server strings"},
	{"statusword", "notify.go", "threadNotice", "server strings"},
	{"statusword", "notify.go", "", "notice kind, never shown"},
	{"statusword", "providersignin.go", "providerSignInView", "server strings"},
	{"statusword", "pullrequests.go", "checkStatusIcon", "server strings"},
	{"statusword", "scheduledtasks.go", "taskRow", "server strings"},
	{"statusword", "scheduledtasks.go", "taskRuns", "server strings"},
	{"statusword", "scripts.go", "running", "server strings"},
	{"statusword", "sidebar.go", "buildSidebar", "heading key"},
	{"statusword", "status.go", "addHidden", "server strings"},
	{"statusword", "status.go", "failedRun", "server strings"},
	{"statusword", "status.go", "isRunning", "server strings"},
	{"statusword", "status.go", "statusOf", "server strings"},
	{"statusword", "teamprogress.go", "", "server step states, the keys of stepLooks"},
	{"statusword", "teamprogress.go", "skipTeamStep", "server strings"},
	{"statusword", "teamprogress.go", "teamStep", "server strings"},
	{"statusword", "threadbanner.go", "failureNotice", "server strings"},
	{"statusword", "threadbanner.go", "failureRow", "server strings"},
	{"statusword", "threadbanner.go", "limitNotice", "server strings"},
	{"statusword", "threadpicks.go", "", "a verb in a sentence, as in \"Not archived\", not a status"},
	{"statusword", "topbar.go", "syncRunEnd", "diff source id"},
	{"statusword", "worklog.go", "newWorkRow", "server strings"},
	{"statusword", "worklog.go", "workRunning", "server strings"},
	{"statusword", "worklog.go", "workSections", "server strings"},
	{"statusword", "worklog.go", "workStatusWord", "server strings"},
	// The shared components.
	{"rawcontrol", "controls.go", "*", "the shared controls"},
	{"rawcontrol", "menus.go", "*", "the shared menus and rows"},
	{"rawcontrol", "composer.go", "composer", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "gitpanel.go", "diffBlock", "a line of a diff rather than a row of a list, rebuilt in step 10"},
	{"rawcontrol", "modes.go", "permissionButton", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "plan.go", "planToggle", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "attachments.go", "sentFile", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "imageviewer.go", "remoteImage", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "news.go", "pill", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "settings.go", "paletteOption", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "scriptform.go", "scriptEditorFor", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "instructionsButton", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "rank", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "fastButton", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "addBackup", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "issues.go", "issueStateControl", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "filesearch.go", "fileSearchField", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "teamprogress.go", "verdictButton", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "surfaces.go", "dialog", "the shared dialog"},
	{"rawcontrol", "surfaces.go", "shortMessages", "the shared short messages"},
	{"rawcontrol", "surfaces.go", "handMessage", "the one place that gives MyGo a short message"},
	{"rawcontrol", "surfaces.go", "closeMessage", "takes back a short message that shows"},
	{"rawcontrol", "surfaces.go", "fillMessages", "takes back the messages there is no room for"},
	{"rawcontrol", "branches.go", "branchPopup", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "basepicker.go", "branchCompareRow", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "imageviewer.go", "imageViewer", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "issues.go", "issueCheckPicker", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "markdownlook.go", "languageButton", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "mentions.go", "mentionPopover", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "modelpicker.go", "modelPopover", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "modes.go", "permissionMenu", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "stash.go", "stashButton", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "teampicker.go", "teamPopover", "the chat and message box, rebuilt in step 7"},
	{"rawcontrol", "prpicker.go", "prPickerHead", "a panel's own control, rebuilt in step 10"},
	{"rawcontrol", "projectoverrides.go", "projectModelButton", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "projectoverrides.go", "projectModeRow", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teampicker.go", "projectTeamRow", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "modelMenu", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "more", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "teammodels.go", "reasoningButton", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "threaddefaults.go", "defaultPermissions", "a page's own control, rebuilt in step 9"},
	{"rawcontrol", "threaddefaults.go", "modelSettingMenu", "a page's own control, rebuilt in step 9"},
	{"gap", "teammodels.go", "rank", "the line and margin that reach across a team row's gap, rebuilt in step 9"},
	{"gap", "teammodels.go", "row", "the line and margin that reach across a team row's gap, rebuilt in step 9"},
	{"gap", "controls.go", "joined", "the joined buttons' padding 2 and gap 2"},
	{"corner", "controls.go", "joined", "the joined buttons' inner corner 6"},
}

func excepted(v designViolation) bool {
	for _, e := range designExceptions {
		if e.rule != v.rule || e.file != v.file {
			continue
		}
		if e.fn == "*" || e.fn == v.fn {
			return true
		}
	}
	return false
}

var hexColour = regexp.MustCompile(`#[0-9a-fA-F]{6}`)

var oldStatusWords = map[string]bool{
	"Waiting for you": true, "Completed": true, "Interrupted": true, "Cancelled": true,
	"needs you": true, "working": true, "to do": true, "done": true, "failed": true,
	"running": true, "stopped": true, "snoozed": true, "archived": true, "idle": true,
	"skipped": true,
}

var rawControlNames = map[string]bool{
	"Button": true, "ButtonBase": true, "PrimaryButton": true,
	"TextInput": true, "TextInputBase": true, "TextAreaBase": true,
	"SearchField": true, "Select": true, "SelectNamed": true, "Segmented": true,
	"Switch": true, "ToggleBase": true, "Toggle": true,
	"ContextMenu": true, "Menu": true, "MenuButton": true, "PopoverMenuButton": true,
	"ContextMenuBase": true, "MenuBase": true, "PopoverMenu": true, "SelectBase": true,
	"DateInput": true, "TimeInput": true,
	"TextArea": true, "NumberInput": true, "SwitchBase": true, "SegmentedBase": true,
	"Dialog": true, "DialogBase": true, "AlertDialog": true, "Popover": true, "PopoverBase": true,
	"ToastViewportBase": true,
	"SelectBaseOpen":    true, "SelectBaseMultiple": true, "DialogFor": true,
	"AddToast": true, "Toast": true, "ToastAction": true, "CloseToast": true,
}

var allowedGaps = map[float64]bool{0: true, 4: true, 8: true, 12: true, 16: true, 24: true, 40: true}
var allowedCorners = map[float64]bool{0: true, 4: true, 8: true, 12: true, 999: true}
var allowedHeights = map[float64]bool{12: true, 16: true, 20: true, 24: true, 28: true, 32: true, 40: true, 48: true}

// designScan knows the package's constants and which of its helpers hand a
// number argument on to a style.
type designScan struct {
	consts  map[string]ast.Expr
	helpers map[string]map[int]string // function -> argument index -> style call
	seen    map[string]bool           // constants being resolved
	// vars are the values given to each local variable, and resolving those
	// being followed.
	vars      map[*ast.Object][]ast.Expr
	resolving map[*ast.Object]bool
}

// The helpers that name a size are checked by name, so they are not followed.
var namedSizeHelpers = map[string]bool{"textAt": true, "iconSize": true, "tall": true, "high": true}

// painterRadius is where each *ui.Painter method takes a corner radius.
var painterRadius = map[string]int{
	"Fill": 2, "Border": 3, "Clip": 1, "Shadow": 1, "InsetShadow": 1, "FocusRing": 1, "StrokeDashed": 2,
	"FillGradient": 2, "FillRadialGradient": 2, "FillConicGradient": 2,
}

func (d *designScan) values(e ast.Expr) []float64 {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.INT || x.Kind == token.FLOAT {
			if v, err := strconv.ParseFloat(x.Value, 64); err == nil {
				return []float64{v}
			}
		}
	case *ast.Ident:
		// A local or a parameter of the same name is not the constant.
		if c, ok := d.consts[x.Name]; ok && !d.seen[x.Name] && (x.Obj == nil || x.Obj.Kind == ast.Con) {
			d.seen[x.Name] = true
			defer delete(d.seen, x.Name)
			return d.values(c)
		}
		if x.Obj != nil && x.Obj.Kind == ast.Var && !d.resolving[x.Obj] {
			d.resolving[x.Obj] = true
			defer delete(d.resolving, x.Obj)
			var out []float64
			for _, e := range d.vars[x.Obj] {
				out = append(out, d.values(e)...)
			}
			return out
		}
	case *ast.FuncLit:
		// What a closure returns, without that of the closures in it.
		var out []float64
		ast.Inspect(x.Body, func(n ast.Node) bool {
			switch r := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.ReturnStmt:
				for _, e := range r.Results {
					out = append(out, d.values(e)...)
				}
			}
			return true
		})
		return out
	case *ast.UnaryExpr:
		if x.Op == token.SUB {
			vals := d.values(x.X)
			for i := range vals {
				vals[i] = -vals[i]
			}
			return vals
		}
	case *ast.BinaryExpr:
		var out []float64
		left, right := d.values(x.X), d.values(x.Y)
		// A number added to or taken from what cannot be followed, such as a
		// field of a struct, is a nudge and has to be a size itself.
		if x.Op == token.ADD || x.Op == token.SUB {
			if len(left) == 0 {
				return right
			}
			if len(right) == 0 {
				return left
			}
		}
		for _, a := range left {
			for _, b := range right {
				switch x.Op {
				case token.ADD:
					out = append(out, a+b)
				case token.SUB:
					out = append(out, a-b)
				case token.MUL:
					out = append(out, a*b)
				case token.QUO:
					if b != 0 {
						out = append(out, a/b)
					}
				}
			}
		}
		return out
	case *ast.ParenExpr:
		return d.values(x.X)
	case *ast.CallExpr:
		// A call of a local closure.
		if id, ok := x.Fun.(*ast.Ident); ok && id.Obj != nil && id.Obj.Kind == ast.Var {
			return d.values(id)
		}
		if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "scaled" || id.Name == "pick" || id.Name == "float32") {
			var out []float64
			for _, a := range x.Args {
				out = append(out, d.values(a)...)
			}
			return out
		}
	}
	return nil
}

// checked reports whether a style call's numbers have a rule, and which.
func checkedStyle(call string) (rule string, ok func(float64) bool) {
	switch {
	case call == "Radius":
		return "corner", func(v float64) bool { return allowedCorners[v] }
	case call == "Height" || call == "MinHeight" || call == "tall" || call == "high":
		return "height", func(v float64) bool { return v < 10 || v > 60 || allowedHeights[v] }
	case call == "FontWeight":
		return "weight", func(v float64) bool { return v == 400 || v == 600 }
	case strings.HasPrefix(call, "Gap") || strings.HasPrefix(call, "Padding") || strings.HasPrefix(call, "Margin"):
		return "gap", func(v float64) bool { return allowedGaps[v] }
	}
	return "", nil
}

// calledName is the name of the function or method a call is to, unless it is
// of another package.
func calledName(call *ast.CallExpr, imports map[string]bool) string {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.SelectorExpr:
		if id, ok := fun.X.(*ast.Ident); ok && id.Obj == nil && imports[id.Name] {
			return ""
		}
		return fun.Sel.Name
	}
	return ""
}

func importNames(f *ast.File) (all map[string]bool, style, ui string) {
	all = map[string]bool{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		local := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			local = imp.Name.Name
		}
		all[local] = true
		switch path {
		case "github.com/egoist/mygo/style":
			style = local
		case "github.com/egoist/mygo/ui":
			ui = local
		}
	}
	return all, style, ui
}

// styleArgs lists the checked style calls a call makes with its arguments: a
// style function, or a helper that hands an argument on to one.
func (d *designScan) styleArgs(call *ast.CallExpr, imports map[string]bool, styleImport string, each func(styleCall string, arg ast.Expr)) {
	name := calledName(call, imports)
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok && styleImport != "" && id.Name == styleImport {
			for _, a := range call.Args {
				each(sel.Sel.Name, a)
			}
			return
		}
	}
	if id, ok := call.Fun.(*ast.Ident); ok && (id.Name == "tall" || id.Name == "high") {
		each(id.Name, call.Args[0])
		return
	}
	for i, styleCall := range d.helpers[name] {
		if i < len(call.Args) {
			each(styleCall, call.Args[i])
		}
	}
}

func newDesignScan(files map[string]*ast.File) *designScan {
	d := &designScan{consts: map[string]ast.Expr{}, helpers: map[string]map[int]string{}, seen: map[string]bool{},
		vars: map[*ast.Object][]ast.Expr{}, resolving: map[*ast.Object]bool{}}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) != len(x.Rhs) {
					return true
				}
				for i, l := range x.Lhs {
					if id, ok := l.(*ast.Ident); ok && id.Obj != nil {
						d.vars[id.Obj] = append(d.vars[id.Obj], x.Rhs[i])
					}
				}
			case *ast.ValueSpec:
				for i, name := range x.Names {
					if i < len(x.Values) && name.Obj != nil {
						d.vars[name.Obj] = append(d.vars[name.Obj], x.Values[i])
					}
				}
			}
			return true
		})
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if i < len(vs.Values) {
						d.consts[name.Name] = vs.Values[i]
					}
				}
			}
		}
	}
	// A helper of a helper takes another round.
	for changed := true; changed; {
		changed = false
		for _, f := range files {
			imports, styleImport, _ := importNames(f)
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil || namedSizeHelpers[fd.Name.Name] {
					continue
				}
				params := map[*ast.Object]int{}
				i := 0
				for _, field := range fd.Type.Params.List {
					for _, n := range field.Names {
						params[n.Obj] = i
						i++
					}
				}
				ast.Inspect(fd.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					d.styleArgs(call, imports, styleImport, func(styleCall string, arg ast.Expr) {
						if rule, _ := checkedStyle(styleCall); rule == "" {
							return
						}
						ast.Inspect(arg, func(n ast.Node) bool {
							id, ok := n.(*ast.Ident)
							if !ok || id.Obj == nil {
								return true
							}
							if at, ok := params[id.Obj]; ok {
								if d.helpers[fd.Name.Name] == nil {
									d.helpers[fd.Name.Name] = map[int]string{}
								}
								if _, known := d.helpers[fd.Name.Name][at]; !known {
									d.helpers[fd.Name.Name][at] = styleCall
									changed = true
								}
							}
							return true
						})
					})
					return true
				})
			}
		}
	}
	return d
}

func designViolations(t *testing.T) []designViolation {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		sources[name] = string(raw)
	}
	return scanDesign(t, sources)
}

func scanDesign(t *testing.T, sources map[string]string) []designViolation {
	t.Helper()
	files := map[string]*ast.File{}
	for name, src := range sources {
		f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = f
	}
	d := newDesignScan(files)
	var out []designViolation
	for name, f := range files {
		imports, styleImport, uiImport := importNames(f)
		type funcRange struct {
			name       string
			start, end token.Pos
		}
		var funcs []funcRange
		painters := map[*ast.Object]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				funcs = append(funcs, funcRange{x.Name.Name, x.Pos(), x.End()})
			case *ast.Field:
				if star, ok := x.Type.(*ast.StarExpr); ok {
					if sel, ok := star.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "Painter" {
						for _, n := range x.Names {
							painters[n.Obj] = true
						}
					}
				}
			}
			return true
		})
		fnAt := func(pos token.Pos) string {
			for _, fr := range funcs {
				if pos >= fr.start && pos <= fr.end {
					return fr.name
				}
			}
			return ""
		}
		add := func(rule string, pos token.Pos, format string, args ...any) {
			out = append(out, designViolation{rule, name, fnAt(pos), fmt.Sprintf(format, args...)})
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					val, err := strconv.Unquote(x.Value)
					if err != nil {
						return true
					}
					if hexColour.MatchString(val) {
						add("colour", x.Pos(), "hex string %q", val)
					}
					if oldStatusWords[val] {
						add("statusword", x.Pos(), "old status word %q", val)
					}
				}
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && styleImport != "" && id.Name == styleImport && x.Sel.Name == "Bold" {
					add("weight", x.Pos(), "style.Bold")
				}
			case *ast.CallExpr:
				d.styleArgs(x, imports, styleImport, func(styleCall string, arg ast.Expr) {
					rule, ok := checkedStyle(styleCall)
					// listGap is the gap of 2 that rows stacked in a list keep.
					if id, isID := arg.(*ast.Ident); rule == "" || rule == "gap" && isID && id.Name == "listGap" {
						return
					}
					vals := d.values(arg)
					if len(vals) == 0 && rule == "weight" {
						if sel, isSel := arg.(*ast.SelectorExpr); isSel && sel.Sel.Name == "Bold" {
							return // counted as style.Bold
						}
						// A helper's parameter is checked where it is called.
						if id, isID := arg.(*ast.Ident); !isID || id.Obj == nil {
							add(rule, x.Pos(), "FontWeight() not 400/600")
						}
					}
					for _, v := range vals {
						if !ok(v) {
							add(rule, x.Pos(), "%s(%v)", styleCall, v)
						}
					}
				})
				// The helpers of textsize.go.
				if id, ok := x.Fun.(*ast.Ident); ok {
					switch id.Name {
					case "textAt":
						add("textsize", x.Pos(), "textAt(), a size without a name")
					case "iconSize":
						for _, v := range d.values(x.Args[0]) {
							if v != 12 && v != 16 && v != 20 {
								add("textsize", x.Pos(), "iconSize(%v)", v)
							}
						}
					}
				}
				sel, ok := x.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				base := ""
				var obj *ast.Object
				if id, ok := sel.X.(*ast.Ident); ok {
					base, obj = id.Name, id.Obj
				}
				if at, ok := painterRadius[sel.Sel.Name]; ok && obj != nil && painters[obj] && at < len(x.Args) {
					for _, v := range d.values(x.Args[at]) {
						if !allowedCorners[v] {
							add("corner", x.Pos(), "Painter.%s radius %v", sel.Sel.Name, v)
						}
					}
				}
				if base == styleImport && styleImport != "" {
					switch sel.Sel.Name {
					case "Hex", "RGB", "RGBA", "Oklch", "LightDark":
						add("colour", x.Pos(), "style.%s", sel.Sel.Name)
					case "FontSize":
						add("textsize", x.Pos(), "style.FontSize")
					}
				}
				if base == uiImport && uiImport != "" && rawControlNames[sel.Sel.Name] {
					add("rawcontrol", x.Pos(), "ui.%s", sel.Sel.Name)
				} else if rawControlNames[sel.Sel.Name] {
					switch sel.Sel.Name {
					case "ContextMenu", "Menu", "MenuButton", "PopoverMenuButton", "MenuBase", "PopoverMenu",
						"AddToast", "Toast", "ToastAction", "CloseToast":
						add("rawcontrol", x.Pos(), ".%s()", sel.Sel.Name)
					}
				}
			}
			return true
		})
	}
	return out
}

// The scanner sees a size however it is written down.
func TestDesignRulesFollowConstantsHelpersAndPainters(t *testing.T) {
	src := `package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const base = 5
const twice = base * 2

func inner(gap float32)         { _ = s.Gap(gap) }
func outer(n int, gap float32)  { inner(gap) }
func view(p *ui.Painter, r ui.Rect, c s.Color) {
	_ = s.Gap(twice)
	_ = s.Height(base*2 + 5)
	outer(1, 10)
	outer(10, 8)
	p.Fill(r, c, 6)
	p.Border(r, c, 1, 8)
	p.Clip(r, 5, nil)
}
`
	var got []string
	for _, v := range scanDesign(t, map[string]string{"x.go": src}) {
		got = append(got, v.rule+" "+v.detail)
	}
	want := []string{"gap Gap(10)", "height Height(15)", "gap Gap(10)", "corner Painter.Fill radius 6", "corner Painter.Clip radius 5"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Nor can a size hide in a variable, a closure or a nudge to a struct field.
func TestDesignRulesFollowLocalsAndClosures(t *testing.T) {
	src := `package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type m struct{ gap, slot float32 }

func view(x m, roomy bool) {
	gap := float32(2)
	if roomy {
		gap = 0
	}
	var wide float32 = 6
	_ = s.Gap(gap)
	_ = s.Padding(wide)
	_ = s.Margin(0, x.slot*2+x.gap-3)
	corner := func() float32 {
		if roomy {
			return 5
		}
		return 8
	}
	_ = s.Radius(corner())
	_ = s.Height(func() float32 { return 30 })
	_ = s.Gap(x.gap + 8)
	ui.Popover(nil)
}
`
	var got []string
	for _, v := range scanDesign(t, map[string]string{"x.go": src}) {
		got = append(got, v.rule+" "+v.detail)
	}
	want := []string{"gap Gap(2)", "gap Padding(6)", "gap Margin(3)", "corner Radius(5)", "height Height(30)", "rawcontrol ui.Popover"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// An exception that excuses nothing any more is deleted, so that it cannot
// excuse something new later.
func TestDesignExceptionsAreAllNeeded(t *testing.T) {
	all := designViolations(t)
	for _, e := range designExceptions {
		if !slices.ContainsFunc(all, func(v designViolation) bool {
			return e.rule == v.rule && e.file == v.file && (e.fn == "*" || e.fn == v.fn)
		}) {
			t.Errorf("designExceptions: %s %s %s excuses nothing; delete it", e.rule, e.file, e.fn)
		}
	}
}

// baselinePath is the ratchet's recorded counts, one "rule<TAB>file<TAB>count"
// per line.
func designCounts(t *testing.T) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, v := range designViolations(t) {
		if excepted(v) {
			continue
		}
		counts[v.rule+"\t"+v.file]++
	}
	return counts
}

func baselineText(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Ratchet baseline for TestDesignRules: rule<TAB>file<TAB>count.\n")
	b.WriteString("# Update only when a count falls (or a new exception is added); step 10 deletes this file.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s\t%d\n", k, counts[k])
	}
	return b.String()
}

func TestDesignRules(t *testing.T) {
	counts := designCounts(t)
	path := filepath.Join("testdata", "design_baseline.txt")
	if os.Getenv("UPDATE_DESIGN_BASELINE") != "" {
		if err := os.WriteFile(path, []byte(baselineText(counts)), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run UPDATE_DESIGN_BASELINE=1 go test ./internal/app -run TestDesignRules to create it)", err)
	}
	baseline := map[string]int{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 3 {
			t.Fatalf("bad baseline line %q", line)
		}
		n, err := strconv.Atoi(fields[2])
		if err != nil {
			t.Fatal(err)
		}
		baseline[fields[0]+"\t"+fields[1]] = n
	}
	for key, n := range counts {
		was := baseline[key]
		if n > was {
			t.Errorf("%s rose from %d to %d", strings.ReplaceAll(key, "\t", " "), was, n)
		}
		if n < was {
			t.Errorf("%s fell from %d to %d; update testdata/design_baseline.txt", strings.ReplaceAll(key, "\t", " "), was, n)
		}
	}
	for key, was := range baseline {
		if counts[key] == 0 && was > 0 {
			t.Errorf("%s fell from %d to 0; update testdata/design_baseline.txt", strings.ReplaceAll(key, "\t", " "), was)
		}
	}
}
