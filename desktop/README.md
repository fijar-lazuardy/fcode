# Lokal desktop

A native desktop client for a Lokal server, built with MyGo native UI (no webview). It never runs agents itself: projects, provider CLIs and threads all live on the server, and the client drives them over Tailscale. macOS and Linux.

See [DESIGN.md](DESIGN.md) for the desktop visual and interaction design rules.

## Install

### Linux

The quickest way is the release installer. It installs for your user, without root, and rerunning it updates:

```sh
curl -fsSL https://github.com/fijar-lazuardy/lokal/releases/latest/download/install.sh | bash -s -- desktop
```

Remove it with `... | bash -s -- desktop --uninstall`. The [releases page](https://github.com/fijar-lazuardy/lokal/releases) also has `.deb`, `.rpm` and `.tar.gz` packages and the macOS `.zip`.

The client needs GTK 4.14 or later at runtime, and nothing else. The `.deb` and `.rpm` packages also install WebKitGTK 6.0, which MyGo lists as a dependency by default.

```sh
sudo pacman -S gtk4            # Arch
sudo apt install libgtk-4-1    # Debian, Ubuntu
sudo dnf install gtk4          # Fedora
```

From a checkout, one script builds the client and installs it in `~/.local` with its icon and an applications-menu entry that handles `lokal://` links:

```sh
desktop/scripts/install.sh              # rerun after a git pull to update
desktop/scripts/install.sh --uninstall  # keeps settings and paired servers
```

It installs the command as `lokal-desktop`, because the server installer owns `lokal`.

Or install one of the packages `go tool mygo build` writes to `build/linux-amd64/`:

- any distro: `tar xzf lokal-<version>-linux-amd64.tar.gz && ./install.sh` (installs to `~/.local`)
- Debian/Ubuntu: `sudo apt install ./lokal_<version>_amd64.deb`
- Fedora: `sudo dnf install ./lokal-<version>-1.x86_64.rpm`
- Arch: `makepkg -si` next to `PKGBUILD` and the tarball

### macOS

Unzip the download (or take `build/darwin-universal/lokal.app`) and copy `lokal.app` to `/Applications`. The app isn't notarized, so the first time, right-click it and choose **Open**. If macOS says the app is damaged, run:

```sh
xattr -dr com.apple.quarantine /Applications/lokal.app
codesign --force --deep -s - /Applications/lokal.app   # only if it still won't open
```

## Build

Go 1.27+. MyGo needs no cgo, so one machine builds both platforms:

```sh
cd desktop
go tool mygo build -platform linux/amd64,darwin/universal -skip-dmg
```

The disk image (`.dmg`) can only be made on macOS: drop `-skip-dmg` there. For development, `go tool mygo dev` runs the app with live reload.

After changing `go.mod`, run `scripts/licenses.sh`. It copies the licenses of what the app ships, which **Settings → About** shows beside the versions of the app and its servers.

## Pair with your server over Tailscale

1. On the server, run `lokal pair`. It prints a pairing URL with the server's Tailscale address and a one-time code, plus a `Desktop link` (`lokal://pair?…`). Codes expire after 5 minutes.
2. Open the desktop link (in most terminals, Ctrl+click it, or Cmd+click on macOS) to bring up **Connect to a Lokal server** with the form filled in, then press **Connect**. It opens only in an installed build, because the package registers `lokal://`. Or copy `lokal pair` from the dialog, paste the pairing URL into **Pairing link**, or type **Server address** (`100.x.y.z:13780`) and **Code**. A bare address uses `http://`, because the server binds its Tailscale IP directly, with no TLS.
3. To add another server, or to pair again after the session expires (30 days), open **Settings** (Cmd/Ctrl+,) → **Servers**.

Each device pairs on its own, and several can stay connected at once. Under **Settings → Paired devices**, you can see each server's devices and revoke them. Removing a server under **Servers** only forgets it on this device.

## Window

The window has a 40-high top bar on every page with a hairline border across the sidebar. Drag the empty space in the top bar to move the window, and double-click there to maximize it. On Linux the minimize, maximize/restore, and close buttons sit flush at the top right; on macOS the system buttons sit at the top left.

The window reopens at the size it had when you closed it, maximized or in full screen if it was. It also returns to its place on the screen, except under Wayland, where the compositor places windows. To start over, delete `window-state.json` next to the client's `settings.json` while the client is closed.

## Size, times and other display options

Cmd/Ctrl and plus, minus or 0 make everything in the window larger, smaller, or its normal size, from 75% to 200%. A window too small for the zoom you chose shows as much of it as leaves room to work, and the rest once you make the window larger.

Drag the sidebar's divider to change its width; double-click it to go back to the usual one. Cmd/Ctrl+B, or the button at the top left, hides the sidebar and brings it back. In a narrow window the sidebar folds away by itself, and the same button opens it over the page. **Show archived** is in the menu of the filter button at the top of the sidebar.

**Settings → Appearance** lets you pick a color palette (including **High Contrast**, Dracula, Nord, Catppuccin, Tokyo Night, Gruvbox, Rosé Pine and Solarized, also in Cmd/Ctrl+K), change the zoom, change the size of text (**Font size**, also **Larger text** and **Smaller text** in Cmd/Ctrl+K) or of the threads in the sidebar (**Thread size**), choose between 12-hour and 24-hour times, stop long lines of code, files and changes from wrapping, and fold what an agent does between two messages into one line. Click that line to see the steps; an open running command streams its output live, raster images returned by tools show as zoomable previews, and notification, created-thread, and fork rows link to their thread. Messages, errors, plans, checkpoints and what an agent shows or asks you are never folded. These options apply to this device only.

## Command palette

Press Cmd/Ctrl+K, or **Search** at the top of the sidebar, to jump to a thread or run a command. It finds threads by title, project, branch or pull request number, archived ones included. Before you type, it lists your latest threads, so Cmd/Ctrl+K and Enter goes to the most recent one besides the open one.

It also searches the messages of every connected server, from two characters on. Threads found that way come after those found by name, with the matching words below the title, and choosing one opens it at that message with the find bar on those words. It lists one message per thread and at most ten threads.

## Find in a thread

Press Cmd/Ctrl+F in a thread to find text in its messages. Enter and Shift+Enter go to the next and previous match, and Escape returns you to the message box. Tool output is not searched.

## Find files and search in them

Press Cmd/Ctrl+P in a thread to find a file by name in the folder the thread works in. Type any letters of the path, in order, and the best matches come first. Press Cmd/Ctrl+Shift+F to search the text of the files instead, or switch between **File names** and **Inside files** above the file tree in the **Files** tab of the changes panel. The arrow keys and Enter, or a click, open a result, and the back button returns to the results. Clear the field to have the file tree back.

A text search lists lines by file and opens the file at the line. You can match case, whole words or a regular expression. Files that Git ignores are not searched.

At most 500 lines are listed, and the panel says when there are more. A single file lists its first 100.

## Review changes against a branch

In the **Changes** tab of the changes panel, **Filter files** narrows the list of changed files. **Branch** compares your working tree, uncommitted and untracked files included, with where it parted from another branch. Use **Compare with** to search local and remote branches, and **Default** to go back to the repository's default.

**Fetch** in the same list fetches every remote on the server, so new branches appear and branches deleted on a remote disappear. Your local branches are not touched.

## Agent teams

A team is a lead, which you talk to, and the models it hands work to: research, planning, implementation, review, and an advisor for hard decisions. Each can be any model of any provider your server has signed in, so Claude can lead while Gemini writes the code. Only implementation can change files.

Set teams up under **Settings → Teams**. A role without a model is work the lead does itself. **Add backup** gives a role a model to move on to when the first one fails or reaches its limit. To change the order, drag a model's number, select the number and press Up or Down, or use the menu beside the model, which can also remove it. Picking a model the role already has swaps the two. Each model has its reasoning and **Fast** settings beside it. Turn on **Use for new threads** to make a team the default; a project can have another one, or none, in **Project settings…**. Choose a team for a single thread from the **+** menu in the message box; the active team shows as a removable chip above the text and moves the thread to that team's lead model.

A team whose **Flow** is **Fixed** follows its steps in order, and the thread shows where it stands above the message box: click a step that is not done to skip it, and again to take that back. **Fix rounds after a failed review** says how often the lead may try to fix things before it waits for your reply. Each subagent in the list shows its role and model, and a finished review its verdict: click it for the reviewer's answer to each check.

Before its team changes files, the lead shows you its plan: **Approve plan**, **Request changes**, or **Edit** it and approve your own version. The ring at the top of the thread shows the goal and where the approval stands. To let a team start without asking, turn off **Ask me before changing files** under **Settings → Teams**.

## Subagent threads

When an agent hands work to subagents, their threads are listed above the message box of the thread that started them, with what each is doing. Click one to open it, and use the button at the start of its header to go back. Running app-owned subagents, side chats, and stoppable Claude native subagents (including workflow runs) show **Stop** both in that list and in the child thread's header. A subagent's approvals and questions appear on the parent thread, where you can answer them. Subagent threads are not in the sidebar; the parent says **Needs you** when one waits for your approval. Subagents that a provider runs itself can be read but take no messages.

## Side chats

A side chat lets you ask about a thread without adding to it, also while the thread is working. Choose **Start side chat** in the thread's menu or in Cmd/Ctrl+K, or select text in a reply and press **Ask in a side chat** to ask about that text.

The agent in a side chat knows the thread up to your first message there, and works in the same folder with the same model and permissions, which you can change. Nothing you ask goes back to the thread. Side chats are not in the sidebar: like subagents, they are listed above the message box of their thread, and the button at the start of the header leads back. A side chat you leave without writing anything is deleted, or the next time you start the app if you quit in it. Side chats and subagents cannot start side chats.

## When an agent asks for a secret or a machine

If an agent needs a token or password, a card in the thread asks for it. What you type goes straight to the server's secret store, not into the chat. To answer with a 1Password reference instead, use another client.

An agent can also ask to link another machine, so agents on this server can work there. Check the address, choose the access, and enter a code from `lokal pair` on that machine.

## When a provider or run fails

A banner under the thread's header says when the selected model's provider is signed out, not installed, turned off or not working, and when the last run failed or hit a usage limit. **Settings → Providers**, described below, says how to fix it.

## Start a thread from an issue

Open an issue from the thread's header and press **Start thread**. A new thread opens with the issue's key, title and link in the message box, for you to edit and send. Keep the link in the message to have the thread linked to the issue.

## Review a pull request

Open a pull request from the thread's header to see its overview or switch to **Changes** for its diff. Click a line number to draft a comment that goes with your next review, reply to or resolve review threads, and edit labels or reviewers where the host allows it. **Fix…** on a review thread or failing check copies it into this thread's message box or a new thread's, for you to edit and send. Stacks are not shown here.

## Quote a reply

Select text in an agent's reply and press **Quote in your message**. The quote goes above your message, with room for a comment on it. You can add several, also from different replies, and send them with or without a message of your own.

## Put a message aside

Cmd/Ctrl+S stashes the message you are writing, with its images and quotes, and empties the box. In any empty message box, on any server, Cmd/Ctrl+S lists what you stashed; click one to go on with it. Stashed messages stay on this device until you bring them back or delete them.

## Start work without following it

On the **New thread** screen, the strip along the bottom of the message box shows which **Server**, **Folder** (**Project folder** or **New worktree**), and **Branch** (or **from `<branch>`** for a new worktree) the thread will use, plus a link to an open pull request on the right when one exists. You can switch servers (keeping what you typed), switch or create a branch before starting the thread, or pick a base branch for a new worktree.

In a new thread, Cmd/Ctrl+Enter starts it in the background and leaves you with an empty new thread for the next task. In an open thread, Cmd/Ctrl+Alt+Enter sends your message and then opens a new thread. Right-clicking the send button offers the same. If a message is not sent, you stay with it.

## Favorite models

Star a model in the model picker to keep it under **Favorites**, where the picker then opens. Favorites are saved on the server, so your other devices have them too.

A provider's older models are behind **Show more** at the end of its list. Models you hid on another device are left out.

## Come back to a thread

When you open a thread that has news, a line marks what is new since your last visit. If it is out of view, **Go to what's new** takes you there.

A banner warns you when the model's provider has a tenth or less of a limit left, and when it has run out, with when it resets.

## Context, limits and thread details

The ring at the top of a thread shows how full the conversation's context is. Click it for how much of the limits its model uses is spent and, for a team, the goal and where its approval stands.

**Thread details**, in the thread's menu or Cmd/Ctrl+K, shows where the thread runs and its pull requests, issues and forks. Paste a pull request's address there to link it to the thread; the cross next to a link removes it.

## Threads with their own worktree

A thread that works in its own worktree has that folder under **Thread details**, and **Copy folder path** in the thread's menu copies it. Its changes, files, commits, scripts and @-mentions are all about the worktree, not the project's folder.

## Switch branches

Click the branch at the top of a thread to switch to another branch or make a new one from where you are. Uncommitted changes come along. If a switch would overwrite one, nothing happens and the list says why.

A thread without its own worktree shares the project's folder, so a switch changes the branch for every thread that works there. The app does not switch while an agent works in the folder.

## Commit and push

Commit in the **Changes** tab of the changes panel, with **Working tree** chosen. **Commit & push** is at the bottom, and the arrow beside it commits only, pushes only or opens a pull request. Leave the message empty to have it written for you, by the model picked beside the button.

## Run a project's scripts

The play button at the top of a thread runs the project's scripts in the folder the thread works in: those saved for the project, and those its `t3.json` suggests. They are in Cmd/Ctrl+K too. A `t3.json` comes with the repository, so check what a script does before you run one from a repository you don't trust; Cmd/Ctrl+K shows its command.

What a script prints shows under **Output** in the changes panel, where you can stop it or run it again. You can't type there, so a script that asks a question has to be answered from the mobile app's terminal.

Add or change a project's scripts in its settings, described next. Those from `t3.json` are changed in that file.

## Open a dev server's page

A link to `localhost` in a reply or in a script's output means the server's machine. Click it and the page opens in your own browser, also when the server is somewhere else: the client brings that port to this computer over its connection to the server, hot reload included. **Thread details** and Cmd/Ctrl+K also list the dev servers that the open thread is running.

The page keeps its port number unless that port is in use on this computer. It then gets another, which can break a sign-in that returns to a fixed address. A page stays open to this computer until you stop it, in **Thread details** or with **Stop opening** in Cmd/Ctrl+K, or quit the client. Only web pages work, not databases or other services, and other users of this computer can't reach them.

If the server doesn't allow it, the client says so. Opening pages needs a server with its preview tunnel turned on, as it is by default, and a device that was paired with full access.

## Arrange your projects

Click a project in the sidebar to fold it away; it stays so after a restart. A folded project still shows the thread you have open, and says **Needs you** or **Running** when a hidden thread does. Of a project with many threads you see the most recent ones first, then **Show more**.

Click **Add project** at the bottom of the sidebar to open the folder browser card. Type a path or prefix to filter the list, use the Up/Down arrow keys and Enter (or click a row) to open a folder, and use the up-arrow button to go up one folder. If the folder is already added, the button changes to **Open <Name>**.

Projects are sorted by name. **Sort projects by** in a project's menu, also in Cmd/Ctrl+K, changes that to the project you last wrote in or to your own order. **Move up** and **Move down** make the order shown your own and change it. This arrangement belongs to this computer, not to the server, so your other devices keep theirs.

A project shows the icon picked for it on another client, or the favicon the server finds in its folder.

## Filter and act on several threads

To keep related threads together, right-click a thread and choose **Group → New group…**; this works on several selected threads and from Cmd/Ctrl+K too. A group shows inside its project under a colored heading that folds, with the number of threads and whether one needs you or is running. Right-click the heading to rename it, change its color or ungroup its threads, which includes archived ones. Pinned, snoozed, settled and archived threads stay where they are until they are active again. Groups are saved on the server, so your other devices see them; folding is kept on this device. A server without groups needs an update.

The sidebar can narrow all projects and servers to threads that need you, are running, are unread, or have a pull request (also from Cmd/Ctrl+K). A thread you open stays visible even after reading it clears the filter, and archived threads stay excluded. Cmd/Ctrl+Shift+J jumps to the next thread that needs you.

Hold Cmd/Ctrl or Shift and click threads—or start with **Select threads** from Cmd/Ctrl+K and use Shift+arrows or Space—to pin, mark read or unread, settle, reopen, snooze, unsnooze, archive, unarchive, or delete several threads together across projects and servers. Most bulk actions offer a single **Undo** for the batch; if some threads fail, they stay selected with the reason. Escape clears the selection.

## Project settings

Right-click a project in the sidebar and choose **Project settings…**, or find it in Cmd/Ctrl+K. There you can rename the project, edit its scripts, override its default model, permission mode, team, worktree cleanup rules, provider instances, and MCP servers, and remove it from the server. Each setting that can follow the server is a single dropdown starting with **Same as server**, showing either what the server uses now (**Same as the server: …**) or **Only for this project.**.

Adding or editing a script opens a dialog with its name, command, icon, optional page to open (and auto-open option saved for desktop builds with an embedded preview), **Start it** mode (when pressed, when a worktree is created, or when a worktree is created and wait for it), **Stop when the thread settles**, **Run when a thread settles**, and a server-synced keyboard shortcut. Shortcuts with a condition that does not match this client are listed as inactive and left alone unless you remove them. Only one script of a project can run when a worktree is created or when a thread settles. Saving a script never runs it. **Import from t3.json** copies scripts from the repository's `t3.json` into the project without overwriting scripts of the same name or existing setup hooks. A project without scripts of its own uses the server's; the first change you make gives it its own copy, and **Use server scripts…** goes back to the server's. A script's shortcut works here too, in the threads of its project, unless you gave those keys to something else.

Removing a project opens a confirmation dialog listing what is **Deleted**, **Stopped**, and **Kept**: its threads (archived ones included) are deleted for good, while the files in its folder stay.

## Change the keyboard shortcuts

**Settings → Keyboard shortcuts** lists the shortcuts. Click one and press the keys you want; they work at once, in the menus too. You can also give keys to commands that have none, such as renaming or pinning a thread. Keys that another command, a text box or the window needs are refused. Your shortcuts stay on this computer, so another device keeps its own.

## Pictures in a thread

Pictures you sent, and those an agent shows from files on the server, open in a viewer when you click them. Scroll to zoom, drag to move, double-click for full size, and press 0 to see all of it again. A picture on the web shows as a button that opens it in your browser, so reading a thread never contacts other sites.

Right-click a picture or a diagram to copy it or save it on this computer; the viewer has buttons for both.

## Diagrams

A Mermaid code block, in a reply, a plan or a Markdown file, shows as its diagram once it is written to the end: flowcharts, sequence, state, class, entity and Gantt diagrams, pie charts and the other kinds of Mermaid 12. Click it to open it large, with the same zoom as a picture. **Show code** switches to its text, and **Copy** copies that. While the find bar has a match in a diagram, its code shows instead.

A diagram that cannot be drawn shows its code and the reason. Links and pictures within a diagram are left out.

## Math

LaTeX between `$…$`, `$$…$$`, `\(…\)` or `\[…\]`, and in a `math` code block, is typeset once it is closed; code is left alone, and so is `$5 and $10`. Display math has a **Copy** button for its source, and selected text copies it too. A formula that cannot be typeset shows as written: one with an error, of more than 4,000 characters or over a second of work, or one using a package other than the common ones (chemistry's `mhchem` is not among them).

## What an agent shows you

A chart, report or mockup an agent makes shows as a card in the thread. **Open** shows it in your browser, which has to reach the server, as over Tailscale. The link works for an hour; press **Open** again for a new one.

## Go back, undo and copy a link

Cmd/Ctrl+[ and Cmd/Ctrl+] go back and forward through the threads and pages you opened, as do the side buttons of a mouse.

**Pin** in a thread's menu puts it in a **Pinned** section at the top of the sidebar, together with the pinned threads of your other projects and servers. A pinned thread shows there instead of under its project, except while it is snoozed. **Move up** and **Move down** in its menu change the order, which all your devices share. They are off while a server whose threads would have to change is unreachable.

**Snooze** in a thread's menu, or in the command palette for the open thread, marks it as snoozed until a time. The choices are the server's snooze presets, the same on all your devices; **Pick a time…** takes any date and time. Change the presets under **Settings → Threads**.

After you archive, settle, snooze or unpin a thread, **Undo** shows for a few seconds and reverses it. Deleting cannot be undone.

**Copy thread link** in a thread's menu copies a link you can paste into a message to point an agent at that thread. A thread with a pull request has **Copy PR link** instead.

## Scheduled tasks

**Settings → Scheduled tasks** lists the prompts each server runs by itself, with when they run next and why the last run failed. You can run one now, pause it, delete it, or open the thread it runs in. To add or change one, ask an agent in a thread.

## Attachments

Drop files anywhere on the window to attach them to the message you are writing, paste them, or pick them with **Attach file** in the **+** menu. Any type of file works, up to 50 MB each, or 10 MB for PNG, JPEG, GIF and WebP images. A message takes up to 100 files and 80 MB of images. Folders cannot be attached. The app names what it leaves out and why. Files can go without a message.

To answer an agent's question with files, use the paperclip next to the answer.

The app keeps its own copy until the message is sent, so you can move or delete the original. Files upload when you send, which can take a while over a slow connection. The app shows how far it is, and **Cancel** gives you the message back. You can write and send in other threads meanwhile. In a sent message, click a file to download it in your browser.

A message can be up to 120,000 characters long, quotes included. The app says how much a longer one is over, and sends it once it fits. A pasted text that is too long by itself is attached as a file instead.

## File previews

The **Files** tab of the changes panel previews images, Markdown, Mermaid diagrams, CSV and TSV tables, Jupyter notebooks, PDFs, Word documents (`.docx`), and Excel spreadsheets (`.xlsx`), with a switch to the source for text files. Word documents and spreadsheets show extracted text and tables without full layout or formulas; PDFs, Word documents, and spreadsheets that are too large, password-protected, or unreadable fall back to a download card. Other files, such as PowerPoint decks, legacy Office formats, fonts, audio, and video, show their type and size with a button to download them in your browser. A preview that leaves something out, as for a very long table, says so.

## Defaults for new threads

**Settings → New threads** sets the model and permission mode that new threads start with on each server. The defaults are saved on the server, so your other devices use them too, and you can still choose something else for a single thread.

## Settings of a server

**Settings → Threads** and **Settings → Worktrees** change how each server treats its threads: the snooze choices, when threads settle by themselves, which model names threads and what it should keep to, default project scripts shared by projects without their own, how new branches are named, and when worktrees are deleted. They are saved on the server at once, so your other devices follow them too. If someone manages the server for you, the app says which settings they fixed.

Deleting worktrees is off until you turn a rule on. The server then clears them away within the hour, and right after a change here. Commits and branches stay, but files that Git ignores, such as `.env`, are gone for good unless you choose to keep worktrees with **any file not in Git**. A project with rules of its own keeps using those.

## Look after a server

**Settings → Maintenance** shows, for each connected server, how large its database is, which provider CLIs are installed, and which programs it runs with what CPU and memory they use.

**Clean up now** runs the cleanup that otherwise runs every hour, by the rules under **Settings → Worktrees**. It says what the rules delete before you confirm, and **Details** shows what the last run deleted or kept, and why. The size of attachments is not shown, and that of a worktree only where the last run measured it.

**Update** installs the newest version of a provider's CLI once its running work is done. Where the server cannot do that itself, you see the command to run on it. The server itself is updated on its machine: rerun the install script, or for a build from source, `git pull` and `packaging/install.sh`.

**Stop** asks a program to end; one that keeps running can be forced. Listing programs needs the resource monitor. Release downloads include it; `packaging/install.sh` does not build it. For a build from source, on the server, in the folder of the repository, run `cargo build --locked --release --manifest-path native/resource-monitor/Cargo.toml`, then restart the server.

**Show errors** reads the server's log for its latest errors. **Copy report** puts versions, load, programs and errors on the clipboard for a bug report. It leaves out commands and folders and hides what looks like a password, key or address, but read it through before you share it.

## Providers

**Settings → Providers** lists the agents each server can run, with their version and whether they are signed in. Open one to see what is wrong with it, rename it, set the path of its program, home folder, or driver options (such as launch arguments, Codex shadow home, Claude compaction, Antigravity sign-in method and API key, OpenCode server URL and password, or ACP agent ID and auth method), manage its environment variables and API keys, add or remove custom models, and choose which models the pickers show and in what order. Turning a provider off, removing it, or changing its program or folder stops the threads working with it; the app says so first.

Use **Browse ACP registry** next to **Add provider** to search the ACP registry, prepare an agent on the server, and add it as a provider. Some providers, such as Cursor, can be signed in from here: open the page on this computer, and if its last step does not load, paste that page's address back. For the others, copy the command shown and run it on the server, then **Check again**.

For a second account of Codex or Claude, add another provider and give it a home folder of its own before you sign in. Secret environment variables and keys saved for a provider stay on the server and are never shown.

## Notifications

While the window is in the background, the client notifies you when a turn finishes or fails, or when an agent needs your approval or asks a question. Click the notification to open the thread. The app icon's badge counts the threads waiting on you, where the dock supports it. macOS asks for permission the first time.

Under **Settings → Notifications**, choose which of these events notify you. All are on by default, and the badge counts waiting threads whatever you choose.

## Usage

**Usage**, in the sidebar, Settings and the command palette, has three views (press Escape to leave). **Cost** and **Tokens** show stacked bar charts over **24 hours**, **7 days** or **30 days** (using the accent, muted, and faint theme colors in order of share, with matching squares under **Providers**), plus breakdowns by model, project, thread and time, read from the providers' history on each server. Costs are estimates at API prices, not what a subscription charges. Choosing a thread opens it; history no thread accounts for shows as **Outside Lokal**. A provider or model without a known price shows **No price** with no bar or square, and a sum that includes some such usage is marked **≥**, a minimum; give the model a price under `usagePriceOverrides` in the server's `settings.json`.

**Limits** shows one card per provider with meters for how much of each subscription window is used and when it resets. Each row says **Will last until the reset** or **May run out early**. Meters turn warning from 80% and danger from 95%. An account used by several servers shows once. A limit 90% used or more is marked **Nearly used up**, then **Used up**.

## Measure memory

The target is under 50 MB of private memory. On Linux, RSS is the wrong number, because most of it is GPU driver code shared with every other GL process.

```sh
scripts/ram.sh            # launches ./build's binary
scripts/ram.sh -p <pid>   # or measures a client that's already running
```

Pair the client first. The script walks you through three phases (idle, a long thread, a streaming reply), samples each for 20 seconds (`SECONDS_PER_PHASE` changes that), and exits non-zero if any phase goes over the target.
