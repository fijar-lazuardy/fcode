# Lokal desktop design guide

This document is the design reference for `desktop/`. It combines the current design rules, the top bar and right panel details that do not conflict with them, and the settled implementation decisions. Parts marked **Later** at the end are agreed ideas not yet built.

All sizes are in app units (DIPs) at 100% scale, before screen and text scaling.

## Seven rules

1. Grey fill means selected, open, pressed, or under the mouse. Nothing else. Blue is never used for selection.
2. Gaps make groups: `4` inside, `16` between. Lines only between sections.
3. One main (blue) button per view.
4. One status has one word and one colour everywhere.
5. Every popup uses the same background, border, corner, and shadow.
6. The window frame is square. Things inside it are rounded.
7. If a size is not in this file, do not use it.

## Colours

Use theme names in view code, never hex numbers. `TestDesignRules` enforces this.

| Name              | Dark      | Light     | Use                                            |
| ----------------- | --------- | --------- | ---------------------------------------------- |
| `background`      | `#000000` | `#FCFCFC` | Main area                                      |
| `sidebar`         | `#111111` | `#FAFAFA` | Left sidebar, window edge                      |
| `popup`           | `#111111` | `#FFFFFF` | Menus, dialogs, command box, short messages    |
| `surface`         | `#141414` | `#FFFFFF` | Cards, fields, message box                     |
| `surface-hover`   | `#1F1F1F` | `#F4F4F5` | Under the mouse, code inside a card            |
| `surface-pressed` | `#2A2A2A` | `#E4E4E7` | Selected, open, pressed, empty part of a meter |
| `message`         | `#1E1E1E` | `#EBEBED` | The user's own messages                        |
| `border`          | `#292929` | `#E4E4E7` | Cards, popups, dividers                        |
| `field-border`    | `#383838` | `#D4D4D8` | Fields, normal buttons, dropdowns              |
| `text`            | `#F5F5F5` | `#18181B` | Titles, main text                              |
| `text-muted`      | `#A3A3A3` | `#62626B` | Second lines, icons at rest                    |
| `text-faint`      | `#808080` | `#71717A` | Ages, placeholders, shortcuts                  |
| `accent`          | `#2F66F0` | `#1D4ED8` | Main button, links, Running, focus             |
| `on-accent`       | `#FFFFFF` | `#FFFFFF` | Words on accent                                |
| `success`         | `#34D399` | `#059669` | Done, added lines                              |
| `warning`         | `#FBBF24` | `#B45309` | Something to act on                            |
| `danger`          | `#F87171` | `#DC2626` | Failed, delete, removed lines                  |

All nine palettes (Default, High Contrast, Dracula, Nord, Catppuccin, Tokyo Night, Gruvbox, Rosé Pine, Solarized) define light and dark values for every name.

### Allowed literal colour exceptions

Only these keep literal colours outside `theme.go`:

- Syntax highlighting (`codecolors.go`)
- Brand and file icons (`icons.go`)
- User-chosen project and group colours (`projecticon.go`)
- Forge label colours (`pullrequests.go:parseHexColor`)
- Diagram ink on coloured nodes (`mermaid.go:textOn`)
- PDF paper (`pdfpreview.go:pdfPageView`)
- Settings palette preview swatches (`settings.go:paletteSwatch`)

Shadows and dimmer scrims are named once in `theme.go`.

### MyGo `LightDark` pair cap

MyGo's `style.LightDark` tracks at most **224** distinct pairs per process before falling back to the light colour. Only the five names MyGo lacks (`sidebar`, `popup`, `message`, `fieldBorder`, `textFaint`) allocate pairs via `palColor`; `Alpha()` is free, `Mix()` on a pair is not. Code syntax themes (`codecolors.go`) store resolved plain colours per `(palette, dark)` instead of pairs.

## Text

- **Host Grotesk** (variable font, weights 400 and 600) for words.
- **Geist Mono** (bundled, OFL) for code, commands, paths, and shortcuts.
- Sentence case everywhere (e.g. "Copy thread link", "Pick a time…").
- Nothing is smaller than `12`.

| Helper (`textsize.go`) | Size | Line height | Weight                   | Use                                |
| ---------------------- | ---- | ----------- | ------------------------ | ---------------------------------- |
| `textBig`              | 28   | 36          | 600                      | Big numbers on Usage               |
| `textPage`             | 20   | 28          | 600                      | Page title                         |
| `textSection`          | 16   | 24          | 600                      | Section title, dialog title        |
| `textBody`             | 14   | 20          | 400 (600 for titles)     | Chat, thread titles, setting names |
| `textControl`          | 13   | 18          | 400 (600 on main button) | Buttons, menus, tabs, fields, code |
| `textSmall`            | 12   | 16          | 400                      | Second lines, ages, counts, keys   |

Thread size keeps four steps (Compact, Normal, etc.) as a slider; smaller-than-12 text is gone, so Compact saves space through height and padding. Fixed heights scale with text size via `scaled`, `tall`, and `high`.

## Space, corners, heights, and widths

- **Gaps and padding:** `4`, `8`, `12`, `16`, `24`. Page padding `24`, or `40` at the top of a page. Rows stacked in a list keep `listGap` (`2`).
- **Exception:** joined buttons use padding `2`, gap `2`, and inner corner `6`.
- **Heights:** `28` buttons, `32` fields and one-line rows, `36` the "where it runs" strip, `40` top bar, tab rows, back rows, and filter rows, `48` two-line rows.
- **Icons:** Lucide, `16` (`12` for small chevrons/arrows), stroke width `1.5` on the 24 grid (`1` at size 16). Status dot `8`, attention dot on an icon `6`.
- **Widths:** sidebar `240` (`200` to `360`), right panel `400` (min `300`, min chat `320`), chat and Usage column max `720`, settings column `640`, dialog `440`, command box `560`, menu min `200`.

### Corners

| Corner      | Where                                                                |
| ----------- | -------------------------------------------------------------------- |
| `0`         | Window, sidebar, main area, top bar, window buttons, dividers        |
| `4`         | Project and agent icons, meters, small marks, matched text highlight |
| `8`         | Buttons, fields, sidebar rows, menu rows, tags such as a team name   |
| `12`        | Message box, user messages, cards, menus, dialogs                    |
| Full circle | Send/stop, status/attention dots, toggles, slider handles            |

The sidebar and main area touch the window edge with a `1`-px `border` line between them. A filled child flush against a rounded box edge takes `outerRadius - borderWidth`.

## Window and top bar

Lokal draws its own top bar (`TitleBarStyle: mygo.TitleBarHidden`, `TitleBarHeight: 40`, `HideWindowButtons: true`).

- Height `40` on every page with a `1`-px bottom `border` continuing across the sidebar.
- Left part above sidebar: `sidebar` fill, side padding `10`, gap `8`, sidebar button `28`, logo `18`, "Lokal" `14`/`600`.
- Main part: `background` fill, `16` left padding, flush right. Title `14`/`600`, then status.
- Right side of a thread: branch, pull request, issue, usage ring, play, right panel, more, window buttons.
- Window buttons (Linux): minimise, maximise/restore (Lucide copy), close. Each `40` wide × full bar height, corner `0`, gap `0`, flush top-right. Hover: `surface-hover`; close hover: `danger` fill with `background` icon.
- Inactive window: words and icons dim to `text-faint`; status dot and ring keep colour.
- Sidebar closed: sidebar button stays put; title shows `Project / Thread title` with `Project /` in `text-muted`.
- Narrow (bar < `480` scaled): status and branch lose their words; title truncates with ellipsis; no button disappears.
- Empty bar space drags the window and double-clicks to maximise. Buttons never drag.
- Window narrower than `720`: sidebar folds away behind a top-left overlay button.

## Status

| Word          | Dot colour   | When                                                             |
| ------------- | ------------ | ---------------------------------------------------------------- |
| `Running`     | `accent`     | The agent is working                                             |
| `Needs you`   | `warning`    | Stopped to ask something                                         |
| `Failed`      | `danger`     | Stopped on an error                                              |
| `Done`        | `success`    | Finished and not opened yet (clears on open; kept on children)   |
| `Snoozed`     | `text-faint` | Hidden until a chosen time (shows the time)                      |
| `Stopped`     | `text-faint` | Interrupted/cancelled/stopped (top bar & child rows only)        |
| `Rolled back` | none         | Plain `text-faint` word                                          |
| `Archived`    | none         | Plain `text-faint` word (wins over all except Needs you/Running) |

Dot of `8`, then word at `12` in `text-muted`. No pills. Dot-only mode carries a tooltip with the word. Full access uses normal grey text and a shield icon, not yellow. Idle shows nothing.

## Controls, menus, and popups

All screens use shared helpers instead of raw MyGo widgets (`controls.go`, `menus.go`, `surfaces.go`).

- **Buttons:** height `28`, side padding `12`, corner `8`, text `13`. Kinds: main (`accent`/`on-accent`, `600`), normal (`field-border`/`text`), quiet (bare/`text-muted`), delete (`field-border`/`danger`), final delete (`danger`/`background`, `600`), icon (`28 × 28`, tooltip required). Hover `surface-hover`, open/pressed `surface-pressed` (filled buttons fade to `85%`/`70%`). Disabled `40%`. Groups bottom-right: quiet, normal, main.
- **Fields & choosers:** height `32`, `surface` fill, `field-border`, corner `8`, side padding `12`, text `13`. Focus turns border `accent`; invalid turns it `danger` with one line of `12` below. Search fields put the search icon on the left. 2–4 short choices use joined buttons (dropdown if narrow); toggles are `32 × 20`; sliders are `140 × 4` track with `16` handle and word value.
- **Menus & popovers:** `popup` fill, `1`-px `border`, corner `12`, padding `4`, shadow `0 12 32` black at `35%`. Rows `32` high, corner `8`, side padding `8`, icon `16`, gap `8`, text `13`. Right side holds one thing: shortcut, check mark, or submenu arrow (checks never on the left). Delete last after a divider. Choice lists with > 8 items show a search field. Drawn in-window menus everywhere; macOS menu bar stays native title case.
- **Dialogs:** width `440`, padding `24`, title `16`. For irreversible actions (delete thread/task/team/project/draft/secret/tracker, revoke device) or short forms (snooze, group name, thread details). Buttons ending in `…` ask first. Words: **Delete** (gone for good), **Remove** (can be added again), **Revoke** (a device).
- **Short messages (toasts):** top right, `360` wide, at least `48` high, never over the message box. Auto-dismiss after **5 seconds** (or **8 seconds** for Undo messages so there is time to read and act).
- **Persistent banners:** above the chat, one at a time.
- **Empty states:** icon, title, one line of help, optional button.

## Chat, message box, and child threads

- **Thread groups:** inside a project: Working (open), open threads (no heading), Settled (closed, `text-muted`, no status word). Pinned threads sit above projects. Group headings are `24` high, fold arrow `12`, `12`/`600` `text-muted`, count `text-faint`. User groups keep their colours. "Show archived" lives in the filter menu.
- **Cards in chat:** `surface` fill, `border`, corner `12`, padding `16`, gap `12` for approval, question, plan, code, and errors. Tool steps are plain `32` rows folded to one line when finished. Error cards show plain words, error code on line 2, and `Try again` (refills the message box without sending).
- **Message box:** padding `12`, gap `12`. Tool row: `+` menu (attach file, mention file, preview, saved drafts, plan mode, team), permission, model, send/stop (`28` circle). Active plan mode or team shows as a removable `28` chip (`surface-hover`, corner `8`). Empty send is `surface-hover` with `text-faint` arrow; non-empty is `accent`. Waiting messages sit above as `32` rows. Narrow: permission shows icon only, model keeps icon and name; row never wraps. "Send and start new thread" is in the send right-click menu and command palette.
- **New thread:** centered heading (`28`, `text-muted` with project name `text`/`600`), `24` gap to the `720`-max message box, and an integrated `36`-high bottom `"where it runs"` strip (`sidebar` fill, `1`-px top `border`, `4` padding and gap, clipped inside the `12`-corner card). Quiet `28` buttons: Server (`monitor`/`server` icon; offline shows `danger` dot + `Offline`; `280` menu with `48` rows matching projects by `RepoKey`, else title/basename), Folder (`folder`/`folder-git-2`, icon-only when narrow; `336` menu with `48` rows), Branch (`git-branch` + `6`-px `warning` dirty dot, or `git-branch-plus` + `from <branch>`; `360`/`320` menu with search and `32` rows), and right-aligned open PR (`#N`, `success` icon). Notes sit `12` below the box for offline servers (`danger` `circle-alert`) and busy folders (`warning` `circle-alert` + **Use new worktree**).
- **Child threads & teams:** one card, `32` rows with name, model, status, arrow; heading counts only what needs attention. Child approval cards name the asking thread. Team steps sit in a `24` line above the message box (check when done, `accent` dot for current, `text-faint` dot for next).
- **Command palette & message search:** `560` wide, same frame as popups, "New thread" first.
- **Meters & charts:** meters `8` high, corner `4`, `accent` to 79%, `warning` from 80%, `danger` from 95% (ring dot from 90%). Usage limits show "Will last until the reset" or "May run out early" with no pace mark. Stacked bar charts use `accent`, `text-muted`, `text-faint` (matching `8` squares in legend; unpriced items omit bar and square). Only max-value top line and time bottom line.

## Right panel and open items

Default width `400` (min `300`). Tabs: `Changes`, `PRs`, `Issues`, `Files`, `Output` (`40` high, `accent` `2`-px underline, spinning refresh icon on the right).

- **Open item chrome:** PR, issue, file, and diff views open inside their tab with a `40`-high top bar, `1`-px bottom `border`, left arrow (`iconArrowLeft`), visible list/file name, and trailing icons.
- **Pull request detail:** title → status dot (`8`) + word in `text-muted` (no tinted pill; `Open` green, `Merged` muted, `Closed` red) + `#N by Author` → `96`-wide detail rows (`Branch`, `Changes`, `Reviewers`, `Checks`, `Labels`) → actions row (`View changes`, etc.) → `Description` → `Review threads` → `Conversation` cards (`surface`, `border`, corner `12`, padding `12`) → `Review` → pinned bottom comment box (`Write a comment…`, `Comment` normal, `Merge…` main only when no inline reply or review composer is open).
- **Review diff:** `40`-high back row with file path and `k of N` counter. Changed lines use `surface` fill, `2`-px left bar and `+`/`-` in `success`/`danger`, and normal code text colours. Inline comment cards use the card frame (`surface`, `border`, corner `12`, padding `12`), clearly mark unsent drafts ("You, not sent yet"), and show a bottom bar counting unsent comments with `Finish review…`.
- **Issue detail:** `40`-high back row (`← All issues`, edit/open trailing) → title + `KEY by Author` → `96`-wide details (`Status` chooser with dot + word, `Assigned to`, `Labels`) → `Start thread` (`main` button) → `Description` → `Comments` cards → `Activity` → pinned bottom comment box (`Write a comment…`, `Comment` normal).
- **Files search:** `File names` / `Inside files` joined buttons, search field with `toggleChip` options (`Aa`, `ab`, `.*`), and matched text shown with border + bold (no yellow).
- **Output:** script selector dropdown, status dot + word, `Open page` (when a script defines a preview URL), `Stop` / `Run again` / `Close`, mono output.
- **Thread details dialog:** `96`-wide fact labels (`Folder`, `Branch`, `Server`, `Started`), web pages, linked PRs/issues, related threads.
- **Snooze dialog:** up to four ready preset rows with right-aligned times, `Date` and `Time` fields side by side, `Cancel` and `Snooze`.

## Settings, Project settings, Add project, and Connecting

- **Settings pages:** `640` column below the `40` top bar. Five parts: title (`20` + one line of `14`), section heading (`13`/`600` `text-muted`, server name above its card), card (`surface`, `border`, corner `12`, padding `4` vertical / `16` horizontal, `1`-px dividers), setting row (`12` vertical padding, name `14`, help `12`, aligned right-hand controls), foot note (`12` `text-faint`). Palette tiles are `40` high, 3 per row. Shortcut fields highlight `accent` and say "Press the new keys".
- **Project settings:** overrides are `180`-wide dropdowns starting with "Same as server", with help saying "Same as the server: …" or "Only for this project.". Scripts card has Import and Add script. Remove project dialog lists Deleted, Stopped, Kept.
- **Add project:** `640` column, optional Server dropdown, one card with path bar (up button + filter field), `40`-high folder rows, and bottom bar (`Add <name>` or `Open <name>`).
- **Connecting:** one `440`-wide card with the `lokal pair` command to copy, pairing link field, address + code fields, and inline errors above **Connect**.

## Automated invariants

- `TestDesignRules` (`designrules_test.go`) fails on any unexcepted colour literal, forbidden size/gap/corner/weight/height, old status word, or raw MyGo control outside shared components. There is no baseline ratchet.
- `TestDesignExceptionsAreAllNeeded` ensures every entry in `designExceptions` still excuses a real violation.
- `TestFeaturesAreReachable` and `TestButtonLabelsAreKept` (`features_test.go`) keep `testdata/features.txt` intact; intentional renames/moves are recorded in `featureRenames`.

## Before you merge

- [ ] No colour numbers in view code
- [ ] Only sizes from this file
- [ ] Frame corners `0`, things inside `4`, `8`, or `12`
- [ ] Top bar `40` high, window buttons flush in the corner
- [ ] One blue button per view
- [ ] Status words from the table
- [ ] Checked in Default dark, Default light, and one other palette
- [ ] Nothing wraps or overlaps at `480` wide (including `1.35x` text)
- [ ] Every icon button has a tooltip, and keyboard focus is visible

## Later: do not build yet

Agreed ideas for a later version (keep current selection behavior as-is until moved out of this section):

- **Selecting and deleting several threads:** hover menu on the Settled heading (`Select all`, `Delete all settled…`), hover tick boxes replacing provider icons, Shift/Ctrl selection with Escape to clear, bottom selection bar (`3 selected`, Settle, Delete…, close), confirmation dialog listing up to five titles plus `"and N more"` and running-thread warning with cursor starting on Cancel.
