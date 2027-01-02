package app

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// designModels are the models of the design pictures.
var designModels = func() string {
	option := func(id string) string {
		return `{"id":"` + id + `","label":"Reasoning","type":"select","options":[{"id":"low","label":"Low"},{"id":"medium","label":"Medium"},{"id":"high","label":"High","isDefault":true},{"id":"max","label":"Max"}]}`
	}
	const fast = `{"id":"fastMode","label":"Fast","type":"boolean"}`
	provider := func(id, driver, name string, models ...string) string {
		return `{"instanceId":"` + id + `","driver":"` + driver + `","displayName":"` + name + `","enabled":true,"status":"ready","models":[` + strings.Join(models, ",") + `]}`
	}
	model := func(slug, name string, options ...string) string {
		return `{"slug":"` + slug + `","name":"` + name + `","capabilities":{"optionDescriptors":[` + strings.Join(options, ",") + `]}}`
	}
	return `{"type":"snapshot","config":{"environment":{"capabilities":{"agentTeamFallbacks":true}},"providers":[` + strings.Join([]string{
		provider("claude", "claudeAgent", "Claude",
			model("opus", "Claude Opus 5.6", option("effort"), fast),
			model("sonnet", "Claude Sonnet 5.6", option("effort"), fast),
			model("haiku", "Claude Haiku 5.5", option("effort"))),
		provider("codex", "codex", "Codex",
			model("gpt", "GPT-6", option("reasoningEffort"), fast),
			model("mini", "GPT-6 Mini", `{"id":"contextWindow","label":"Context window","type":"select","options":[{"id":"200k","label":"200k","isDefault":true},{"id":"1m","label":"1M"}]}`,
				`{"id":"thinking","label":"Thinking","type":"boolean"}`)),
		provider("gravity", "antigravity", "Antigravity", model("neon", "Gemini 4 Neon"), model("flash", "Gemini 4 Flash")),
		provider("grok", "grok", "Grok", model("grok", "Grok 5")),
	}, ",") + `],"settings":{}}}`
}()

func sel(instance, model string) string {
	return `{"instanceId":"` + instance + `","model":"` + model + `"}`
}

func role(models ...string) string {
	return `{"modelSelection":` + models[0] + `,"fallbacks":[` + strings.Join(models[1:], ",") + `]}`
}

var (
	opus, sonnet, haiku = sel("claude", "opus"), sel("claude", "sonnet"), sel("claude", "haiku")
	gpt, mini           = sel("codex", "gpt"), sel("codex", "mini")
	neon, grok          = sel("gravity", "neon"), sel("grok", "grok")
)

func avengers(roles string) string {
	return `"agentTeams":{"a":{"name":"Avengers","lead":` + opus + `,"roles":{` + roles + `}}},"defaultAgentTeamId":"a"`
}

var designRoles = `"research":` + role(sonnet) + `,"plan":` + role(neon) + `,"implementation":` + role(sonnet, gpt, neon) + `,"review":` + role(neon, grok)

func openDesign(t *testing.T, config, settings string, width, height float32) *harness {
	h := openThreadDefaults(t, withSettings(config, settings))
	h.replyOrder()
	h.resize(width, height)
	h.openSidebar()
	h.click("Teams")
	for _, info := range h.tt.AccessAll() {
		if strings.HasPrefix(info.Name, "Avengers, ") {
			h.click(info.Name)
			return h
		}
	}
	t.Fatalf("no team in %q", h.tt.Texts())
	return nil
}

func (h *harness) rect(label string) ui.Rect {
	h.t.Helper()
	r, ok := h.tt.Find(label)
	if !ok {
		h.t.Fatalf("no %q in %q", label, h.tt.Texts())
	}
	return r
}

func (h *harness) offers(label string) bool {
	h.t.Helper()
	for _, info := range h.tt.AccessAll() {
		if info.Name == label && info.Role != ui.RoleText {
			return true
		}
	}
	return false
}

// rest lets rows that slide arrive.
func (h *harness) rest() {
	h.tt.Advance(time.Second)
	h.settle()
}

// roleOrder is a role's models as the last change sent them.
func (h *harness) roleOrder(part string) string {
	h.t.Helper()
	patches := h.patches()
	if len(patches) == 0 {
		h.t.Fatal("nothing sent")
	}
	m := patches[len(patches)-1].(jsonMap)["agentTeams"].(jsonMap)["a"].(jsonMap)["roles"].(jsonMap)[part].(jsonMap)
	names := []string{fmt.Sprint(m["modelSelection"].(jsonMap)["model"])}
	list, _ := m["fallbacks"].([]any)
	for _, v := range list {
		names = append(names, fmt.Sprint(v.(jsonMap)["model"]))
	}
	return strings.Join(names, " ")
}

func TestTeamColumnsLineUp(t *testing.T) {
	h := openDesign(t, designModels, avengers(designRoles), 1100, 1840)
	lead, first, second := h.rect("Lead: Opus 5.6"), h.rect("Research: Sonnet 5.6"), h.rect("Implementation backup 1: GPT-6")
	unset := h.rect("Advisor: Not set")
	for _, r := range []ui.Rect{first, second, unset} {
		if r.X+r.W != lead.X+lead.W || r.H != 32 {
			t.Fatalf("models end at %v and %v", lead, r)
		}
	}
	if first.X != lead.X+32 || second.X != first.X || unset.X != lead.X {
		t.Fatalf("models start at %v, %v, %v, lead %v", first, second, unset, lead)
	}
	for _, name := range []string{"Lead", "Research", "Implementation backup 1"} {
		effort := h.rect(name + " reasoning: High")
		fast := h.rect(name + " fast mode")
		if effort.X != lead.X+lead.W+8 || effort.W != 148 || fast.X != effort.X+156 || fast.W != 68 {
			t.Fatalf("%s: reasoning %v, fast %v, lead %v", name, effort, fast, lead)
		}
	}
	rank, more := h.rect("Research: Sonnet 5.6, place 1 of 1"), h.rect("More: Research")
	if rank.W != 24 || rank.X != lead.X || more.W != 28 || more.X != lead.X+lead.W+8+224+8 {
		t.Fatalf("rank %v, more %v, lead %v", rank, more, lead)
	}
	if top := h.rect("Implementation: Sonnet 5.6"); second.Y-top.Y != 40 {
		t.Fatalf("rows are %v apart", second.Y-top.Y)
	}
	h.shows(noExtraSettings, readOnlyNotice)
	h.snapshot("teammodels-wide")
	h.click("Implementation reasoning: High")
	h.snapshot("teammodels-reasoning")
}

func TestTeamSettingsThatAreMissing(t *testing.T) {
	roles := `"research":` + role(haiku) + `,"plan":` + role(neon) + `,"implementation":` + role(sonnet, gpt, neon) +
		`,"review":{"modelSelection":` + neon + `,"fallbacks":[` + grok + `],"instructions":"Run the tests first. Point out anything that could lose data."},"advisor":` + role(opus)
	set := strings.Replace(avengers(roles), `"fallbacks":[`+gpt, `"fallbacks":[`+gpt, 1)
	set = strings.Replace(set, `"implementation":{"modelSelection":`+sonnet, `"implementation":{"modelSelection":{"instanceId":"claude","model":"sonnet","options":[{"id":"effort","value":"max"},{"id":"fastMode","value":true}]}`, 1)
	h := openDesign(t, designModels, set, 1100, 1840)
	// Haiku has reasoning and no fast mode.
	h.wantControl("Research reasoning: High")
	h.shows("–", noExtraSettings)
	if h.offers("Research fast mode") {
		t.Fatal("fast mode for a model without it")
	}
	if h.offers("Planning reasoning: High") || h.offers("Planning fast mode") {
		t.Fatal("settings for a model without them")
	}
	// A single advisor has no order.
	if h.offers("More: Advisor") || h.offers("Advisor: Add backup") || h.offers("Advisor: Opus 5.6, place 1 of 1") {
		t.Fatal("an order for one advisor")
	}
	h.wantControl("Advisor fast mode")
	if !h.checked("Implementation fast mode") || h.checked("Implementation backup 1 fast mode") {
		t.Fatal("fast mode is not shown")
	}
	h.click("Instructions: Review")
	h.snapshot("teammodels-changed")
}

func TestTeamFastMode(t *testing.T) {
	h := openDesign(t, designModels, avengers(designRoles), 1100, 1840)
	h.replySettings(strings.Replace(avengers(designRoles), `"lead":`+opus, `"lead":{"instanceId":"claude","model":"opus","options":[{"id":"fastMode","value":true}]}`, 1))
	h.click("Lead fast mode")
	lead := h.patches()[0].(jsonMap)["agentTeams"].(jsonMap)["a"].(jsonMap)["lead"]
	if fmt.Sprint(lead) != "map[instanceId:claude model:opus options:[map[id:fastMode value:true]]]" {
		t.Fatalf("sent %v", lead)
	}
	if !h.checked("Lead fast mode") {
		t.Fatal("not on")
	}
	h.refuseSettings("no")
	h.click("Lead fast mode")
	h.shows("Not saved: no")
	if !h.checked("Lead fast mode") {
		t.Fatal("shows what the server does not have")
	}
}

func TestTeamOptionsOtherThanReasoning(t *testing.T) {
	h := openDesign(t, designModels, avengers(`"research":`+role(mini)), 1100, 1840)
	// Without reasoning the column has the first other option.
	h.wantControl("Research context window: 200k")
	h.click("Research context window: 200k")
	h.shows("200k", "1M", "Thinking", "On", "Off")
	h.snapshot("teammodels-options")
	if on := h.control("On"); on.Description != "Thinking" {
		t.Fatalf("On is of %q", on.Description)
	}
	if !h.control("200k").Selected || h.control("1M").Selected {
		t.Fatal("the choice is not reported")
	}
	h.click("On")
	if got := fmt.Sprint(h.patches()[0].(jsonMap)["agentTeams"].(jsonMap)["a"].(jsonMap)["roles"].(jsonMap)["research"]); !strings.Contains(got, "options:[map[id:thinking value:true]]") {
		t.Fatalf("sent %v", got)
	}
}

func TestTeamPickingAUsedModelSwaps(t *testing.T) {
	roles := `"implementation":{"modelSelection":{"instanceId":"claude","model":"sonnet","later":1},"fallbacks":[` + gpt + `,{"instanceId":"gravity","model":"neon","later":3}]}`
	h := openDesign(t, designModels, avengers(roles), 1100, 1840)
	h.click("Implementation backup 1: GPT-6")
	// The menu says where a used model is, and which this row has.
	for _, want := range []string{"Claude, place 1 in this role", "Antigravity, place 3 in this role", "Codex"} {
		found := false
		for _, info := range h.tt.AccessAll() {
			found = found || info.Description == want
		}
		if !found {
			t.Fatalf("no %q", want)
		}
	}
	if h.offers("Not set") {
		t.Fatal("offers to leave a role with backups to nobody")
	}
	h.snapshot("teammodels-menu")
	h.click("GPT-6") // what it has already
	h.wantPatches()

	h.click("Implementation backup 1: GPT-6")
	h.click("Gemini 4 Neon")
	if got := h.roleOrder("implementation"); got != "sonnet neon gpt" {
		t.Fatalf("order %s", got)
	}
	sent, _ := json.Marshal(h.patches()[0])
	for _, want := range []string{`{"instanceId":"gravity","later":3,"model":"neon"}`, `{"instanceId":"claude","later":1,"model":"sonnet"}`} {
		if !strings.Contains(string(sent), want) {
			t.Fatalf("lost %s in %s", want, sent)
		}
	}

	h.click("Implementation: Add backup")
	if h.offers("Claude Sonnet 5.6") || h.offers("GPT-6") || h.offers("Gemini 4 Neon") || !h.offers("Claude Opus 5.6") || h.offers("Not set") {
		t.Fatalf("offers %q", h.tt.Texts())
	}
	h.rest() // the menu is over rows still sliding into place
	h.snapshot("teammodels-add")
}

func TestTeamNotSet(t *testing.T) {
	h := openDesign(t, designModels, avengers(`"research":`+role(sonnet)+`,"advisor":`+role(opus)), 1100, 1840)
	h.click("Lead: Opus 5.6")
	if h.offers("Not set") {
		t.Fatal("a team needs a lead")
	}
	h.click("Lead: Opus 5.6") // closes
	h.click("Research: Sonnet 5.6")
	h.click("Not set")
	if _, ok := h.patches()[0].(jsonMap)["agentTeams"].(jsonMap)["a"].(jsonMap)["roles"].(jsonMap)["research"]; ok {
		t.Fatalf("sent %v", h.patches())
	}
	h.click("Advisor: Opus 5.6")
	h.click("Not set")
	if len(h.patches()) != 2 {
		t.Fatalf("sent %v", h.patches())
	}
}

func TestTeamAdvisorKeepsAnOrderItHas(t *testing.T) {
	h := openDesign(t, designModels, avengers(`"advisor":`+role(opus, gpt)), 1100, 1840)
	h.wantControl("More: Advisor backup 1")
	h.wantControl("Advisor: Opus 5.6, place 1 of 2")
	if h.offers("Advisor: Add backup") {
		t.Fatal("an advisor gets no backups")
	}
	h.click("More: Advisor backup 1")
	h.click("Remove: Advisor backup 1")
	if got := h.roleOrder("advisor"); got != "opus" {
		t.Fatalf("order %s", got)
	}
}

func TestTeamServerWithoutBackups(t *testing.T) {
	config := strings.Replace(designModels, `"agentTeamFallbacks":true`, `"agentTeamFallbacks":false`, 1)
	h := openDesign(t, config, avengers(designRoles), 1100, 1840)
	lead, research := h.rect("Lead: Opus 5.6"), h.rect("Research: Sonnet 5.6")
	if research.X != lead.X || research.W != lead.W {
		t.Fatalf("lead %v, research %v", lead, research)
	}
	for _, info := range h.tt.AccessAll() {
		if strings.HasPrefix(info.Name, "More:") || strings.Contains(info.Name, "Add backup") || strings.Contains(info.Name, "place ") {
			t.Fatalf("offers %q", info.Name)
		}
	}
	h.click("Research: Sonnet 5.6")
	h.wantControl("Not set")
}

func TestTeamMoreMenu(t *testing.T) {
	roles := `"implementation":` + role(sonnet, gpt, neon) + `,"research":` + role(haiku)
	h := openDesign(t, designModels, avengers(roles), 1100, 1840)
	h.click("More: Implementation backup 1")
	h.snapshot("teammodels-more")
	for _, item := range []string{"Make first choice", "Move up", "Move down", "Remove"} {
		h.wantControl(item + ": Implementation backup 1")
	}
	h.click("Make first choice: Implementation backup 1")
	if got := h.roleOrder("implementation"); got != "gpt sonnet neon" {
		t.Fatalf("order %s", got)
	}
	h.click("More: Implementation")
	if !h.control("Move up: Implementation").Disabled || !h.control("Make first choice: Implementation").Disabled {
		t.Fatal("moves past the first place")
	}
	h.click("Move down: Implementation")
	if got := h.roleOrder("implementation"); got != "sonnet gpt neon" {
		t.Fatalf("order %s", got)
	}
	h.click("More: Research")
	if h.offers("Move up: Research") || !h.offers("Remove: Research") {
		t.Fatal("one model can only be removed")
	}
}

// replyOrder has the server answer every change with the team it was sent.
func (h *harness) replyOrder() {
	h.b.reply["server.updateSettings"] = func(payload jsonMap) (any, error) {
		patch, err := json.Marshal(payload["patch"])
		return json.RawMessage(patch), err
	}
}

var ordered = avengers(`"review":` + role(neon, grok, sonnet))

func TestTeamArrowKeysMoveAModel(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	if err := h.tt.Focus("Review backup 1: Grok 5, place 2 of 3"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyDown)
	h.settle()
	h.rest()
	if got := h.roleOrder("review"); got != "neon sonnet grok" {
		t.Fatalf("order %s", got)
	}
	// The focus stays on the model moved.
	if !h.tt.Focused("Review backup 2: Grok 5, place 3 of 3") {
		t.Fatalf("focus lost: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyDown)
	h.settle()
	if len(h.patches()) != 1 {
		t.Fatalf("moved past the end: %v", h.patches())
	}
	h.tt.Key(0, ui.KeyUp)
	h.settle()
	h.rest()
	if got := h.roleOrder("review"); got != "neon grok sonnet" {
		t.Fatalf("order %s", got)
	}
}

func TestTeamDragMovesAModel(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	first := h.rect("Review: Gemini 4 Neon, place 1 of 3").Center()
	second := h.rect("Review backup 1: Grok 5, place 2 of 3").Center()
	from := h.rect("Review backup 2: Sonnet 5.6, place 3 of 3").Center()
	neonAt := h.rect("Review: Gemini 4 Neon").Y

	h.stale = true // the row under the pointer shows a grip
	h.tt.PressButton(from, 0, 1)
	h.tt.MoveTo(ui.Point{X: from.X, Y: first.Y - 4})
	h.settle()
	h.rest()
	// The others make room while it is dragged, and nothing is sent yet.
	if at := h.rect("Review backup 1: Gemini 4 Neon").Y; at <= neonAt {
		t.Fatalf("no room: %v was %v", at, neonAt)
	}
	if at := h.rect("Review: Sonnet 5.6").Y; at > neonAt || at < neonAt-8 {
		t.Fatalf("dragged row at %v, place %v", at, neonAt)
	}
	h.wantPatches()
	h.tt.ReleaseButton(ui.Point{X: from.X, Y: first.Y - 4}, 0)
	h.settle()
	h.rest()
	if got := h.roleOrder("review"); got != "sonnet neon grok" {
		t.Fatalf("order %s", got)
	}
	if at := h.rect("Review: Sonnet 5.6").Y; at != neonAt {
		t.Fatalf("rests at %v, not %v", at, neonAt)
	}

	// A drag let go where it began sends nothing.
	h.tt.Drag(second, ui.Point{X: second.X, Y: second.Y + 6})
	h.settle()
	if len(h.patches()) != 1 {
		t.Fatalf("sent %v", h.patches())
	}
}

func TestTeamRowsSlideUnlessMotionIsReduced(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		t.Run(strconv.FormatBool(reduce), func(t *testing.T) {
			h := openDesign(t, designModels, ordered, 1100, 1840)
			h.tt.SetReduceMotion(reduce)
			h.rest()
			top := h.rect("Review: Gemini 4 Neon").Y
			h.click("More: Review backup 1")
			h.stale = true // a fresh view has nothing to slide from
			h.click("Move up: Review backup 1")
			at := h.rect("Review: Grok 5").Y
			if reduce != (at == top) {
				t.Fatalf("reduce motion %v: at %v, place %v", reduce, at, top)
			}
			h.tt.Advance(200 * time.Millisecond)
			if at := h.rect("Review: Grok 5").Y; at != top {
				t.Fatalf("at %v after 200 ms, place %v", at, top)
			}
		})
	}
}

func TestTeamRowsOnANarrowCard(t *testing.T) {
	h := openDesign(t, designModels, avengers(designRoles), 330, 2500)
	h.withinWindow(330)
	model, effort, fast := h.rect("Research: Sonnet 5.6"), h.rect("Research reasoning: High"), h.rect("Research fast mode")
	if effort.Y != model.Y+model.H+8 || effort.X != model.X || fast.X != effort.X+156 || effort.W != 148 || fast.W != 68 {
		t.Fatalf("model %v, reasoning %v, fast %v", model, effort, fast)
	}
	if more := h.rect("More: Research"); more.Y != model.Y || more.X != model.X+model.W+8 {
		t.Fatalf("model %v, more %v", model, more)
	}
	lead := h.rect("Lead: Opus 5.6")
	if lead.X != model.X-32 || lead.X+lead.W != model.X+model.W+36 {
		t.Fatalf("lead %v, model %v", lead, model)
	}
	h.snapshot("teammodels-narrow-600")
}

// A window this narrow leaves the card next to nothing beside the sidebar.
// Nothing may be drawn past it.
func TestTeamRowsOnATinyCard(t *testing.T) {
	h := openDesign(t, designModels, avengers(designRoles), 420, 2500)
	name := h.rect("Name")
	edge := name.X + name.W
	for _, label := range []string{
		"Lead: Opus 5.6", "Lead reasoning: High", "Research: Sonnet 5.6", "Research reasoning: High",
		"Research fast mode", "More: Research", "Instructions: Research",
	} {
		if r := h.rect(label); r.X < name.X || r.X+r.W > edge {
			t.Errorf("%q spans %v to %v, outside %v to %v", label, r.X, r.X+r.W, name.X, edge)
		}
	}
	h.snapshot("teammodels-narrow-420")
}

func TestTeamLockedByPolicyCannotBeChanged(t *testing.T) {
	policy := `,"managedPolicy":{"organization":"Acme","lockedSettings":["agentTeams"]}`
	h := openDesign(t, designModels[:len(designModels)-2]+policy+"}}", avengers(designRoles), 1100, 2000)
	h.shows("Set by Acme. You can't change it here.")
	h.tt.Focus("Implementation: Sonnet 5.6, place 1 of 3")
	h.tt.Key(0, ui.KeyDown)
	from, to := h.rect("Implementation: Sonnet 5.6, place 1 of 3"), h.rect("Implementation backup 2: Gemini 4 Neon, place 3 of 3")
	h.tt.Drag(ui.Point{X: from.X + from.W/2, Y: from.Y + from.H/2}, ui.Point{X: to.X + to.W/2, Y: to.Y + to.H})
	// A disabled control takes no click, which is not an error here.
	for _, label := range []string{
		"More: Implementation", "Implementation: Add backup", "Implementation: Sonnet 5.6",
		"Implementation reasoning: High", "Implementation fast mode",
	} {
		_ = h.tt.Click(label)
		h.settle()
	}
	h.wantPatches()
	if h.tt.HasText("Make first choice") || h.tt.HasText("Search models…") {
		t.Fatalf("a menu opened: %q", h.tt.Texts())
	}
}

// grab takes the model by its number and carries it to another's, without
// letting go.
func (h *harness) grab(model, over string) ui.Point {
	h.t.Helper()
	from, to := h.rect(model).Center(), h.rect(over).Center()
	at := ui.Point{X: from.X, Y: to.Y - 4}
	h.stale = true // a fresh view has no grip and no drag
	h.tt.PressButton(from, 0, 1)
	h.tt.MoveTo(at)
	h.settle()
	return at
}

func (h *harness) release(at ui.Point) {
	h.tt.ReleaseButton(at, 0)
	h.settle()
	h.rest()
}

const (
	reviewFirst = "Review: Gemini 4 Neon, place 1 of 3"
	reviewLast  = "Review backup 2: Sonnet 5.6, place 3 of 3"
)

// wantDrag drags the last review model to the first place, which has to send.
func (h *harness) wantDrag() {
	h.t.Helper()
	sent := len(h.patches())
	h.release(h.grab(reviewLast, reviewFirst))
	if len(h.patches()) != sent+1 || h.roleOrder("review") != "sonnet neon grok" {
		h.t.Fatalf("drag is dead: %v", h.patches())
	}
}

func TestTeamDragLetGoWhileATeamChangeIsOnItsWay(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	e := h.a.env(envID)
	at := h.grab(reviewLast, reviewFirst)
	const key = "agentTeams.a.review.claude/sonnet"
	e.saving[key] = true
	h.release(at)
	h.wantPatches()
	delete(e.saving, key)
	h.settle()
	h.wantDrag()
}

func TestTeamArrowKeysWaitForADrag(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	at := h.grab(reviewLast, reviewFirst)
	// The preview has it first already; the server still has it last.
	if err := h.tt.Focus("Review: Sonnet 5.6, place 1 of 3"); err != nil {
		t.Fatal(err)
	}
	h.tt.Key(0, ui.KeyUp)
	h.wantPatches()
	h.release(at)
	if len(h.patches()) != 1 {
		t.Fatalf("sent %v", h.patches())
	}
}

func TestTeamDragEndsWhenItsRowsGo(t *testing.T) {
	for name, gone := range map[string]func(h *harness){
		"model removed": func(h *harness) {
			h.settingsUpdated(avengers(`"review":` + role(neon, grok)))
			h.settingsUpdated(ordered)
		},
		"team closed": func(h *harness) {
			h.a.settings.team = teamForm{}
			h.settle()
			h.a.settings.team = newTeamForm(envID + "/a")
			h.settle()
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := openDesign(t, designModels, ordered, 1100, 1840)
			top := h.rect("Review: Gemini 4 Neon").Y
			at := h.grab(reviewLast, reviewFirst)
			gone(h)
			h.rest()
			if got := h.rect("Review: Gemini 4 Neon").Y; got != top {
				t.Fatalf("a preview stays: at %v, not %v", got, top)
			}
			h.release(at)
			h.wantPatches()
			h.wantDrag()
		})
	}
}

func TestTeamFocusAfterAPick(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	// A swap leaves the focus on the row that now has the model picked.
	h.click("Review backup 1: Grok 5")
	h.click("Claude Sonnet 5.6")
	h.rest()
	if !h.tt.Focused("Review backup 1: Sonnet 5.6") {
		t.Fatalf("focus on %q", h.a.settings.team.focus)
	}
	h.refuseSettings("no")
	h.click("Review backup 1: Sonnet 5.6")
	h.click("Gemini 4 Flash")
	h.shows("Not saved: no")
	if h.a.settings.team.focus != "" {
		t.Fatalf("would take the focus later: %q", h.a.settings.team.focus)
	}
}

func TestTeamModelMenuFollowsTheServer(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	h.click("Review: Gemini 4 Neon")
	place := func(name string) (string, bool) {
		info := h.control(name)
		return info.Description, info.Selected
	}
	if d, on := place("Gemini 4 Neon"); d != "Antigravity" || !on {
		t.Fatalf("%q, selected %v", d, on)
	}
	// The server swaps the two while the menu of the first row is open.
	h.settingsUpdated(avengers(`"review":` + role(neon, sonnet, grok)))
	if d, _ := place("Grok 5"); d != "Grok, place 3 in this role" {
		t.Fatalf("Grok %q", d)
	}
	if d, _ := place("Claude Sonnet 5.6"); d != "Claude, place 2 in this role" {
		t.Fatalf("Sonnet %q", d)
	}
}

func TestTeamOpenMenusSendNothingWhileTeamsCannotChange(t *testing.T) {
	for menu, item := range map[string]string{
		"Implementation: Sonnet 5.6":     "Claude Opus 5.6",
		"Implementation: Add backup":     "Claude Opus 5.6",
		"Implementation reasoning: High": "Max",
	} {
		t.Run(menu, func(t *testing.T) {
			h := openDesign(t, designModels, avengers(designRoles), 1100, 1840)
			h.click(menu)
			h.a.env(envID).saving["agentTeams.a.lead"] = true
			h.settle()
			if !h.control(item).Disabled {
				t.Fatalf("%q looks usable", item)
			}
		})
	}
}

// A press may come before the button shows that it takes none.
func TestTeamFastModeNotTakenShowsTheStoredValue(t *testing.T) {
	h := openDesign(t, designModels, avengers(designRoles), 1100, 1840)
	h.a.env(envID).saving["agentTeams.a.research"] = true
	h.stale = true
	h.click("Lead fast mode")
	h.wantPatches()
	if h.checked("Lead fast mode") {
		t.Fatal("looks taken")
	}
}

func TestTeamChangesThatChangeNothingSendNothing(t *testing.T) {
	h := openDesign(t, designModels, ordered, 1100, 1840)
	for label, key := range map[string]ui.Key{reviewFirst: ui.KeyUp, reviewLast: ui.KeyDown} {
		if err := h.tt.Focus(label); err != nil {
			t.Fatal(err)
		}
		h.tt.Key(0, key)
		h.settle()
	}
	h.wantPatches()
	// The model goes before the menu that edits it hears of it.
	h.click("More: Review backup 1")
	h.b.opts.OnConfig(json.RawMessage(`{"type":"settingsUpdated","payload":{"settings":{` + avengers(`"review":`+role(neon, sonnet)) + `}}}`))
	h.stale = true
	h.click("Remove: Review backup 1")
	h.wantPatches()
}

func TestTeamUnavailableModelAndLoneNumber(t *testing.T) {
	h := openDesign(t, designModels, avengers(`"research":`+role(sel("claude", "retired"))), 1100, 1840)
	h.shows(goneNotice)
	// A number that cannot move is no button.
	for _, info := range h.tt.AccessAll() {
		if strings.HasSuffix(info.Name, "place 1 of 1") && info.Role == ui.RoleButton {
			t.Fatalf("a button: %q", info.Name)
		}
	}
	if err := h.tt.Focus("Research: retired, place 1 of 1"); err == nil {
		t.Fatalf("takes the focus: %q", h.tt.Texts())
	}
}
