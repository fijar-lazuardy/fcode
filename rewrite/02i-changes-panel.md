# 02i — Right-side changes panel and file explorer

Covers the two §7 rows in [02e](02e-upstream-desktop-features.md#right-side-changes-panel-and-file-explorer): "Right-side changes panel beside chat" and "Workspace file tree explorer". Desktop (Go/MyGo) only.

## Why the Browse tab is broken

The Browse tab shows `rpc: server defect: "Unknown request tag: filesystem.listDirectory"`. The desktop calls two methods the server never had:

| Desktop calls ([gitpanel.go](../desktop/internal/app/gitpanel.go)) | Real server method     | Payload                                                                 |
| ------------------------------------------------------------------ | ---------------------- | ----------------------------------------------------------------------- |
| `filesystem.listDirectory {path}` (`loadFileBrowser`)              | `projects.listEntries` | `{cwd, directoryPath}` → `{entries[{path, kind, ignored?}], truncated}` |
| `filesystem.openInEditor {path}` (`openInEditor`)                  | `shell.openInEditor`   | `{cwd, editor, position?}`, opens on the **server host**                |

The other calls in the git panel (`vcs.refreshStatus`, `review.getDiffPreview`, `orchestration.getFullThreadDiff`, `orchestration.getTurnDiff`, `git.runStackedAction`) do exist in `packages/contracts/src/rpc.ts` and `orchestrationV2.ts`. Their JSON shapes haven't been checked against the Go structs. Step 0 does that.

Server facts the plan relies on (verified in source):

- `projects.listEntries` with `directoryPath` set reads **one directory level** (`apps/server/src/workspace/WorkspaceEntries.ts:425`). It refuses paths outside the workspace and inside `.git`, and it sets `ignored` on each entry. That gives us lazy loading and gitignore dimming with no server change.
- `projects.readFile {cwd, relativePath}` → `{contents, byteLength, truncated, exists?}` (`packages/contracts/src/project.ts:478`). That is enough for a read-only file viewer.
- **No server or contract change is needed.**

## Target UX

The thread page becomes `[sidebar | chat | right panel]`. The right panel can be toggled and resized, and it remembers its width. It has two views, chosen by a segmented control in its header:

1. **Changes**: the changed files with icon, path and `+N -N`, and a total at the top. The source is a selector: _Working tree_ (`vcs.refreshStatus` + `review.getDiffPreview`) or _This thread_ (`orchestration.getFullThreadDiff`). Clicking a file shows its diff below the list (or replaces the list, with a back button) as one section per file:
   - a header that collapses, with a copy-path button
   - old and new line numbers in gutters
   - added and removed lines tinted
   - runs of more than 6 unchanged lines folded into a "N unmodified lines" bar that expands on click
2. **Files**: the workspace as a `ui.Tree`. A folder loads its children through `projects.listEntries` the first time it opens. Folders are listed first, then files, each group by name. Ignored entries are dimmed. Clicking a file opens a read-only viewer (`projects.readFile`) in the panel, with line numbers and a "truncated" notice. A back button returns to the tree.

The existing inline git card keeps only **Actions** (commit/push/PR). Its Files, Diff and Browse tabs move into the panel, so there is one place for diffs instead of two.

**Out of scope (YAGNI):** editing files, syntax highlighting (follow-up, see Risks), rich previews, search in the tree, and the diff's side-by-side mode.

## Steps

Each step builds, passes `go vet`/`go test ./internal/...`, and is committed on its own.

### 0. Fix the wire calls (smallest useful fix, ships alone)

- `loadFileBrowser` → `projects.listEntries {cwd, directoryPath}` with a workspace-relative path. Map `kind`/`ignored` onto `fileEntry`. Drop `Size`, which the server doesn't send.
- Open in editor: `shell.openInEditor` launches on the server machine. **Decided (Q1 = b):** label it "Open on server", use the first entry of the server config's `availableEditors` that isn't `file-manager`, and hide the button when there is none.
- Add a Go test per RPC that decodes a JSON fixture shaped like the contract (the shape comes from the Schema in `packages/contracts`). It must fail on today's `{files:[…]}` struct, so the test has to fail before the fix.
- Check the other four calls' structs against their schemas in the same way. Report mismatches before fixing them.

**Done when:** Browse lists the workspace root and opens folders against the live server, with no error.

### 1. Panel shell

- `App` gets `rightPanelOpen bool` and `rightPanelWidth float32` (default 420). Width and open state are saved with the window-bounds settings from [02g](02g-window-bounds.md). 02g is planned, not built: if it hasn't landed, the panel starts at the default width each launch, and persistence follows 02g.
- In `thread.go`, wrap the chat column in `ui.Split` with `Direction` right-to-left, so `size` is the panel's width (MyGo `Split` docs: "Right to left, first is on the right"), plus `SplitReset(420)`. The panel is only shown on `pageThread` when `cwd != ""`.
- Toggle it from a header icon button, a menu item (Thread → "Show changes panel") and a shortcut, `Cmd/Ctrl+Shift+D` (check for clashes in `shortcutHelp`).
- Panel state is per-thread (the key is `gitPanelKey`). View, selection and folder open state survive switching threads.

### 2. Changes view

- Move `gitFilesTab` and `gitDiffTab` into the panel as one list plus a detail view, reusing the loaders.
- New `parseUnifiedDiff(diff) []fileDiff`. Each file has path, old path, change type and hunks. Each hunk has lines with old/new numbers. This replaces `parseDiffContext` and `filterWhitespaceChanges`'s string slicing.
- New `fileDiffView(c, fd, state)` that renders the gutters, tints, the collapsible header and the folded context. Folded runs are stored per file+hunk in a map on the panel state.
- Keep the inline review comment (click a line → prefill composer with `file:line`) because 02e §7 lists it as ✅.
- **Chat file-change rows follow upstream (Q2 = B).** Upstream's `V2ItemInspector.tsx` (in git history before `4d6764b5c9`) expands a `file_change` row to a summary only: the path, the `+N -N` counts, the list of operations (add/modify/delete, rename `old → new`) and an **Open diff** button that opens the right panel on that change. The diff text appears inline only when the edit failed. fcode does the same:
  - `fileChangeTurnItem`/`fileChangeDetail` in [diffview.go](../desktop/internal/app/diffview.go) show the summary and "Open diff", and no longer render the diff.
  - "Open diff" opens the panel (if it was closed) in the Changes view, with source _This thread_, and selects that file.
  - Checkpoint items get the same "Open diff" for their turn range instead of the inline `orchestration.getTurnDiff` render.
  - Failed edits keep their raw diff text inline, because there is nothing to open.
  - `turnDiffState` and its loader go away once nothing renders inline, which leaves one diff renderer.

### 3. Files view

- `fileTree` state: `children map[string][]fileEntry` (key = relative dir, `""` = root), `open map[string]bool`, `loading map[string]bool`, `err map[string]string`.
- Render with `ui.Tree` / `ui.TreeItem(label, &open, children)`. Opening a folder whose children aren't loaded triggers `listEntries`. A `truncated` result shows a "list truncated" row.
- `fileView` state: path, contents, truncated, loading, err. Render line numbers + text in a `ui.List` so large files stay virtualized.
- Refresh button reloads the open folders only.

### 4. Remove the old tabs

- Delete the Files, Diff and Browse tabs from `gitActionPanel` and their dead state fields once the panel covers them. The inline card is Actions only.
- Update 02e §7: the two new rows → ✅, and check the "Workspace file browser" / "Open workspace files in remote editors" rows, which are marked ✅ today but are broken (see step 0).

## Tests (written to fail first)

1. `listEntries` decode: a contract-shaped fixture decodes to the entries with their `ignored` flags. Fails on the current struct.
2. `parseUnifiedDiff`: rename, new file, deleted file, multiple hunks and `\ No newline at end of file` give the right paths, change types and line numbers. Line numbers are what the review-comment `file:line` relies on.
3. Folding: an 8-line unchanged run between changes folds to one bar, and a 3-line run does not. This guards against folding hiding a change.
4. Tree sort: folders first, then by name, so `src/` never sorts below `README.md`.
5. Tree loading: opening a folder twice issues one request, and a failed load can be retried. The fake backend counts the calls.
6. Per-thread state: switching threads and back keeps the selected file and open folders.
7. Chat file-change row: expanding it shows the path, counts and "Open diff", and no diff lines unless the edit failed. Clicking "Open diff" opens the panel with that file selected. This guards the single-renderer decision.

**Manual check:** run against the live server through `fc`, using throwaway threads only. Open the panel, resize, restart the app (width remembered), switch Changes sources, open a nested folder, view a large file (truncated notice), click a diff line (composer prefilled).

## Size

About 600 lines of Go across `thread.go`, a new `changespanel.go`, `gitpanel.go` (shrinks), `app.go` and the settings code, plus about 300 lines of tests. Step 0 alone is about 60 lines.

## Risks

- **Syntax highlighting:** MyGo has no code highlighter. Line tinting only for now. Highlighting means adding a tokenizer (e.g. chroma) and spans of styled text. It is a separate follow-up and only worth doing if the plain view feels poor.
- **Big diffs:** `review.getDiffPreview` returns the whole diff text. Parse once per load, not per frame, and render hunks through `ui.List`.
- **The git panel code is unformatted and its structs were never checked against the contracts** (that's how `filesystem.listDirectory` shipped). Step 0's fixture tests are the guard. Formatting the file stays a separate commit.

## Decisions

1. ~~Open in editor~~ **Decided: (b).** "Open on server", using the server's first available editor (done in step 0).
2. ~~Old inline diffs in the chat~~ **Decided: B.** Rows show a summary plus "Open diff", as upstream does (step 2).
3. ~~Order~~ **Decided:** step 0 shipped first, on its own.
