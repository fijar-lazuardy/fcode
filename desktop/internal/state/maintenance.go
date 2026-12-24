package state

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// What the maintenance page reads: the server's storage, processes and trace
// (packages/contracts/src/server.ts, settings.ts and resourceTelemetry.ts).

// option is an Effect Option on the wire: {"_tag":"Some","value":…} or None.
type option[T any] struct {
	Tag   string `json:"_tag"`
	Value T      `json:"value"`
}

type optionalMessage option[struct {
	Message string `json:"message"`
}]

type DatabaseStorage struct {
	DatabaseBytes    float64 `json:"databaseBytes"`
	ReclaimableBytes float64 `json:"reclaimableBytes"` // empty space inside the file
}

// FileCleanup says when the server's cleanup deletes files other than worktrees.
type FileCleanup struct {
	BrowserFilesAfterDays *float64 `json:"browserArtifactsAfterDays"` // nil for never
	LogsAfterDays         *float64 `json:"logsAfterDays"`
}

// Any reports a rule that is on.
func (r CleanupRules) Any() bool {
	return r.AfterDays != nil || r.SettledAfter != nil || r.OnMerge || r.OnDelete || r.Unchanged
}

// HasOwnCleanup reports a project that does not follow the server's rules.
func (c *Config) HasOwnCleanup(projectID string) bool {
	mode, _ := cleanupPolicy(c.projectModels[projectID].WorktreeCleanup)
	return mode != ""
}

type CleanupEntry struct {
	Kind        string   `json:"kind"`    // worktree, browser-artifacts or logs
	Outcome     string   `json:"outcome"` // removed, kept or failed
	Reason      string   `json:"reason"`
	Path        string   `json:"path"`
	ThreadTitle string   `json:"threadTitle"`
	Bytes       *float64 `json:"bytes"`
}

type CleanupReport struct {
	FinishedAt string         `json:"finishedAt"`
	Entries    []CleanupEntry `json:"entries"`
	Counts     struct {
		Removed int `json:"removed"`
		Kept    int `json:"kept"`
		Failed  int `json:"failed"`
	} `json:"counts"`
	OmittedCount int     `json:"omittedCount"`
	BytesFreed   float64 `json:"bytesFreed"`
}

type HostResources struct {
	CPU             *float64 `json:"cpuUtilization"` // 0 to 1
	CPUCount        int      `json:"cpuCount"`
	AvailableMemory int64    `json:"availableMemoryBytes"`
	TotalMemory     int64    `json:"totalMemoryBytes"`
}

// ServerProcess is a process the server started. The start time tells it from
// a later one with the same pid.
type ServerProcess struct {
	PID         int     `json:"pid"`
	StartTimeMs int64   `json:"startTimeMs"`
	CPUPercent  float64 `json:"cpuPercent"` // of one core
	Memory      int64   `json:"rssBytes"`
	Elapsed     string  `json:"elapsed"`
	Command     string  `json:"command"`
}

// Name is the program the command line runs, without its arguments, which can
// hold secrets.
func (p ServerProcess) Name() string {
	base := func(path string) string {
		path = strings.Trim(path, `"'`)
		return path[strings.LastIndexAny(path, `/\`)+1:]
	}
	args := strings.Fields(p.Command)
	if len(args) == 0 {
		return "unknown"
	}
	name := base(args[0])
	switch strings.TrimSuffix(name, ".exe") {
	case "node", "bun", "deno", "python", "python3", "sh", "bash", "zsh":
	default:
		return name
	}
	// An interpreter says little; the script it runs, if it comes right after, says more.
	if len(args) > 1 && !strings.HasPrefix(args[1], "-") && strings.ContainsAny(args[1], `/\.`) && !strings.ContainsAny(args[1], "=:") {
		return name + " " + base(args[1])
	}
	return name
}

type ProcessList struct {
	Processes []ServerProcess
	Problem   string // why the list may be missing processes
}

// Processes reads the list, the busiest first.
func Processes(raw json.RawMessage) (ProcessList, error) {
	var res struct {
		Processes []ServerProcess `json:"processes"`
		Error     optionalMessage `json:"error"`
	}
	err := json.Unmarshal(raw, &res)
	slices.SortStableFunc(res.Processes, func(x, y ServerProcess) int {
		return cmp.Or(cmp.Compare(y.CPUPercent, x.CPUPercent), cmp.Compare(y.Memory, x.Memory))
	})
	return ProcessList{res.Processes, res.Error.Value.Message}, err
}

// SignalProblem is why the server did not signal a process, or "" if it did.
func SignalProblem(raw json.RawMessage) (string, error) {
	var res struct {
		Signaled bool           `json:"signaled"`
		Message  option[string] `json:"message"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Signaled {
		return "", err
	}
	if res.Message.Value == "" {
		return "The server could not stop it.", nil
	}
	return res.Message.Value, nil
}

// ServerFailure is something that went wrong on the server, once or more.
type ServerFailure struct {
	Text  string // one line
	Count int
	Last  string // when, ISO
}

// ServerFailures reads the newest failures from the server's trace. A failure
// passes through several spans of one trace, each of which records it, so
// those count as one.
func ServerFailures(raw json.RawMessage) (failures []ServerFailure, problem string, err error) {
	type event struct {
		Cause   string `json:"cause"`
		Message string `json:"message"`
		Level   string `json:"level"`
		EndedAt string `json:"endedAt"`
		SeenAt  string `json:"seenAt"`
		TraceID string `json:"traceId"`
	}
	var res struct {
		Failures []event         `json:"latestFailures"`
		Logs     []event         `json:"latestWarningAndErrorLogs"`
		Error    optionalMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, "", err
	}
	at := map[string]int{}
	seen := map[[2]string]bool{}
	add := func(text, when, trace string) {
		text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
		i, known := at[text]
		if !known {
			i = len(failures)
			at[text] = i
			failures = append(failures, ServerFailure{Text: text})
		}
		f := &failures[i]
		f.Last = max(f.Last, when) // the server writes every time in the same form
		if !seen[[2]string{text, trace}] {
			seen[[2]string{text, trace}] = true
			f.Count++
		}
	}
	for _, f := range res.Failures {
		add(f.Cause, f.EndedAt, f.TraceID)
	}
	for _, l := range res.Logs {
		if level := strings.ToLower(l.Level); level == "error" || level == "fatal" {
			add(l.Message, l.SeenAt, l.TraceID)
		}
	}
	slices.SortStableFunc(failures, func(x, y ServerFailure) int { return strings.Compare(y.Last, x.Last) })
	return failures, res.Error.Value.Message, nil
}

// ProviderVersions is the part of a provider about its CLI's version.
type ProviderVersions struct {
	Version          string  `json:"version"`
	InstalledVersion *string `json:"installedVersion"` // when it is not the running one
	VersionAdvisory  *struct {
		Status        string `json:"status"` // unknown, current or behind_latest
		LatestVersion string `json:"latestVersion"`
		UpdateCommand string `json:"updateCommand"`
		CanUpdate     bool   `json:"canUpdate"`
	} `json:"versionAdvisory"`
	CompatibilityAdvisory *struct {
		LatestVersionStatus string `json:"latestVersionStatus"`
	} `json:"compatibilityAdvisory"`
	UpdateState *struct {
		Status  string `json:"status"` // idle, queued, running, succeeded, failed or unchanged
		Message string `json:"message"`
	} `json:"updateState"`
}

func (v ProviderVersions) CLIVersion() string {
	if v.InstalledVersion != nil && *v.InstalledVersion != "" {
		return *v.InstalledVersion
	}
	return v.Version
}

// Newer is the version there is to update to, or "".
func (v ProviderVersions) Newer() string {
	if v.VersionAdvisory == nil || v.VersionAdvisory.Status != "behind_latest" {
		return ""
	}
	return v.VersionAdvisory.LatestVersion
}

// NewerUnfit reports that this server does not work with the newest version;
// it refuses to install that.
func (v ProviderVersions) NewerUnfit() bool {
	c := v.CompatibilityAdvisory
	return c != nil && (c.LatestVersionStatus == "broken" || c.LatestVersionStatus == "unsupported")
}

func (v ProviderVersions) Updating() bool {
	return v.UpdateState != nil && (v.UpdateState.Status == "queued" || v.UpdateState.Status == "running")
}
