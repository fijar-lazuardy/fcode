# Working with threads

A thread is one conversation with an agent about one task. Start a new thread for a separate task, so
that several agents can work at the same time.

## Start a thread

Choose **New thread**, pick the project, write the task and send it. Your
[default model and permissions](./permission-modes.md) apply unless you change them. With an
[agent team](./agent-teams.md) set, the thread starts on the team's lead.

Choose **New worktree** when the thread will change code while other threads work in the same project. It
gets its own folder and branch, so the agents don't get in each other's way. Without one, threads share
the project's folder and branch.

### Without a project

On the phone, pick **No project** from the project list for a task that needs no code. The thread gets a
folder of its own on the server, under `~/.lokal/scratch`. If it grows into something, choose **Turn into
project** from the thread's menu.

## Keep the list tidy

- **Pin** keeps a thread at the top.
- **Snooze** hides a thread until a time you pick. It comes back early when the agent needs you or a run
  fails.
- **Settle** is for work that is done for now. The thread leaves the active list, and any new message
  brings it back.
- **Archive** puts a thread away. It refuses new messages, also from scheduled tasks, until you unarchive
  it.
- **Delete** can't be undone.

Pins, order, snoozes and settled threads are saved on the server, so all your devices show the same.

In the desktop app you can act on several threads at once: hold Cmd/Ctrl or Shift and click them. You can
also put related threads in a colored group with **Group → New group…** in a thread's menu. On the phone,
**Arrange threads** changes the order, and swiping a thread settles or snoozes it.

### Settle threads automatically

A server settles threads that were inactive for seven days, and threads whose pull request was merged.
Change this under **Settings → Threads**. Running work and open questions keep a thread active.

To keep a single thread from settling by itself, choose **Auto-settle behavior** in its menu on the phone
and pick **Never**.

Settling a thread closes its idle terminals. A dev server keeps running, unless its script is set to stop
when the thread settles. See [scripts](./project-settings.md#scripts).

## Find a thread

- **Desktop app:** press Cmd/Ctrl+K and type a title, project, branch or pull request number. From two
  characters on it searches messages too. Cmd/Ctrl+Shift+J jumps to the next thread that needs you.
- **Phone:** search the thread list. It finds messages as well.

Inside a thread, Cmd/Ctrl+F in the desktop app finds text in its messages.

## See what an agent does

Open a line in the conversation to see the command it ran and its output. On the phone, **Tool calls in
chat** under **Settings → Appearance** hides those steps: **Hide successful** shows only failed ones,
**Hide all** none, and **Zen** only your message and the final reply. In the desktop app, you can fold
them into one line under **Settings → Appearance**.

In the desktop app, the ring at the top of a thread shows how full the conversation's context is and how
much of your limits is used. **Thread details**, in the thread's menu, lists its pull requests, issues and
related threads.

### Subagents

When an agent hands work to subagents, they are listed above the message box. Open one to read its
thread. Their approvals and questions appear in the main thread, where you answer them. Stopping the main
thread stops its subagents too.

### When a usage limit stops the work

The thread says which limit ran out and when it resets. On the phone, choose **Resume at reset** to have
it go on by itself, or **Snooze until reset** to hide it until then. To make that the rule, turn on
**Resume after usage limits** under **Settings → Threads**. The server has to be on when the limit resets.

You can also switch the thread to another provider or account and go on at once.

## Side chats

A side chat lets you ask about a thread without adding to it, also while the agent works. It knows the
thread up to that moment and works in the same folder.

- **Desktop app:** choose **Start side chat** in the thread's menu, or select text in a reply and press
  **Ask in a side chat**.
- **Phone:** start a message with `/side`, then your question.

Side chats are listed above the message box of their thread. One you never wrote in is deleted.

## Copy, rename and link

Everything else is in the thread's menu: rename it, have a new title written, or copy a
[link to the thread](./prompt-links.md#share-a-thread). A link to a pull request can be added in **Thread
details**; see [Source control](./source-control.md#link-a-pull-request-to-a-thread).
