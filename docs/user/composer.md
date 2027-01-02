# Messages and context

Write a task in the message box and send it. Add files, quote an earlier reply, or name a skill when the
task needs more context.

A message can hold up to 120,000 characters. A long paste becomes an attached text file, so the agent
can read it without filling its context.

## Attach files

Attach up to 100 files per message. PNG, JPEG, GIF and WebP images can be 10 MB each and 80 MB together;
other files up to 50 MB each. The agent gets them on the server's machine.

- **Desktop app:** drop files on the window, paste them, or choose **Attach file** from the **+** menu.
- **Phone:** use the attachment button, or share files to Lokal from another app.

Whether the model itself sees an image depends on the provider and model. Other files reach the agent as a
path that it can open.

You can also attach files when you [answer an agent's question](./question-attachments.md).

## Mention files, models and commands

- `@` finds a file in the thread's folder, or names a model for the agent, such as `@opus`, when you want
  work handed to it. Naming a model doesn't change the thread's own model.
- `$` picks a skill your provider offers.
- `/` lists the provider's commands. They must start the message.
- On the phone, `#` finds a pull request, and `@` also finds another thread for the agent to read.

A copied thread link works in every message box: paste it to point the agent at that thread.

Some commands that work with several providers:

| Command        | What it does                                              |
| -------------- | --------------------------------------------------------- |
| `/model`       | Switches the model.                                       |
| `/compact`     | Summarizes a long conversation to free up context.        |
| `/goal <goal>` | Keeps the agent working until the goal is met. See below. |

On the phone, `/clear` starts a fresh session in the same thread: earlier messages stay readable, but the
agent no longer sees them.

## Quote a reply

- **Desktop app:** select text in a reply and press **Quote in your message**. You can add a comment to
  the quote, and add several quotes.
- **Phone:** long-press a reply, adjust the selection and choose **Cite**.

## Send while the agent is working

A message you send during a turn waits in the queue and starts when the turn ends. Queued messages are
saved on the server. You can edit or remove them, or choose **Send now** to give one to the agent while it
works, if the provider supports that.

On the phone, **Settings → Chat** sets whether a message waits or goes to the running turn. Long-press
the send button to do the other thing once.

If you stop the agent or the server restarts, the queue is held. Choose **Resume** or send a new message
to go on.

### Offline on the phone

You can write and queue messages without a connection. They are sent when the phone reconnects, also
after you close the app.

## Start work without following it

In the desktop app, press Cmd/Ctrl+Enter in a new thread to start it and stay with an empty new thread
for the next task. In an open thread, Cmd/Ctrl+Alt+Enter sends your message and opens a new thread.

## Put a message aside

In the desktop app, Cmd/Ctrl+S stashes the message you are writing, with its images and quotes. In an
empty message box, Cmd/Ctrl+S lists what you stashed. Stashed messages stay on that computer.

## Goals

With Codex, Claude, and OpenCode 2.2.5 or later, send `/goal` followed by what "done" means, for example
`/goal all tests in packages/api pass`. The agent keeps working across turns until it judges the goal met.

- `/goal` alone shows the current goal. `/goal clear` removes it.
- Codex and OpenCode also support `/goal pause` and `/goal resume`. Stopping their goal pauses it.
- Stopping Claude ends the turn, but the goal stays set for your next message.

To have several models work toward a goal, use an [agent team](./agent-teams.md).

## Voice input

On the phone, tap the microphone to dictate. See [Voice input](./voice-input.md).

## Files, pictures and pages in a thread

Click or tap a file link to read the file, also when it lies outside the project. Pictures open in a
viewer, and the desktop app previews Markdown, tables, notebooks, PDFs and Word and Excel files. What it
can't preview, you can download.

File links point to the server's machine. If the agent moves or deletes the file, the link stops working.

Both apps show LaTeX math; on the phone, turn on **Settings → Appearance → Render math** first. The
desktop app also draws Mermaid diagrams.
