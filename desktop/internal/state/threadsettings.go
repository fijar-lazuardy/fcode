package state

import "encoding/json"

// ThreadSettings are the server's settings about threads and their branches
// (ServerSettings in packages/contracts/src/settings.ts).
type ThreadSettings struct {
	SettleAfterDays  *float64 `json:"sidebarAutoSettleAfterDays"` // nil for never
	SettleOnMerge    bool     `json:"sidebarAutoSettleOnMerge"`
	KeepPullRequests bool     `json:"sidebarAutoSettleKeepPullRequests"`

	TextModel         *ModelSelection `json:"textGenerationModelSelection"`
	TitleInstructions string          `json:"threadTitleInstructions"`

	BranchNaming       string `json:"branchNamingMode"` // static, semantic or custom
	BranchPrefix       string `json:"branchNamePrefix"`
	BranchInstructions string `json:"branchNameInstructions"`
}

// CleanupRules say when the server deletes the worktrees of threads.
type CleanupRules struct {
	KeepWhen     string   `json:"worktreeKeepWhen"`         // any-local-files, uncommitted-changes or tracked-changes
	AfterDays    *float64 `json:"worktreeAfterDays"`        // nil for never, as below
	SettledAfter *float64 `json:"worktreeSettledAfterDays"` // days
	OnMerge      bool     `json:"worktreeOnMerge"`
	OnDelete     bool     `json:"worktreeOnDelete"`
	Unchanged    bool     `json:"worktreeUnchanged"`
}

// CleanupRulesFor are the rules for a project's worktrees, or the server's own
// for "" (resolveWorktreeCleanup in packages/shared/src/projectSettings.ts).
func (c *Config) CleanupRulesFor(projectID string) CleanupRules {
	raw := c.worktreeCleanup
	if own := c.projectModels[projectID].WorktreeCleanup; len(own) > 0 {
		raw = own
	}
	mode, rules := cleanupPolicy(raw)
	switch mode {
	case "off":
		return CleanupRules{KeepWhen: c.storageCleanup.KeepWhen}
	case "custom":
		return rules
	}
	return c.storageCleanup
}

func cleanupPolicy(raw json.RawMessage) (mode string, rules CleanupRules) {
	var policy struct {
		Mode  string       `json:"mode"`
		Rules CleanupRules `json:"rules"`
	}
	_ = json.Unmarshal(raw, &policy)
	return policy.Mode, policy.Rules
}

// CleanupPatch is the change of the server's settings that sets one of its
// rules, by its wire name. The rules stand in one of two fields.
func (c *Config) CleanupPatch(rule string, value any) map[string]any {
	rules := map[string]any{}
	switch mode, _ := cleanupPolicy(c.worktreeCleanup); mode {
	case "off":
		// The server fills in rules left out from storageCleanup, which could
		// turn on others that are off now.
		raw, _ := json.Marshal(c.CleanupRulesFor(""))
		_ = json.Unmarshal(raw, &rules)
	case "custom":
	default:
		return map[string]any{"storageCleanup": map[string]any{rule: value}}
	}
	rules[rule] = value
	return map[string]any{"worktreeCleanup": map[string]any{"mode": "custom", "rules": rules}}
}

// DeletesWorktrees reports that the server clears away the worktrees of a
// project's deleted threads.
func (c *Config) DeletesWorktrees(projectID string) bool {
	return c.CleanupRulesFor(projectID).OnDelete
}
