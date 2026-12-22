# 08 — Desktop queued messages

Status: **done (2026-12-22)**, branch `feat/desktop-queued-messages`.

The messages waiting for a thread, in a list above the composer: edit, remove, move, send now, and
resume a queue that Stop put on hold. Client-only; every command already existed.

- `state/queue.go`: delivery order, held state and whether a message can steer. Ported from
  `packages/client-runtime/src/state/threadWorkflows.ts`, checked against `Orchestrator.ts`. The
  thread projection now also keeps user messages and provider sessions, threads and turns.
- `app/queue.go`: the list and its editor.
- Send now steers into the running turn, or starts the message when nothing runs (which also
  releases the hold on the rest). It is hidden where the server would refuse or only reorder:
  a provider that cannot steer, slash commands, fresh-session and result-schema messages.
- If a message starts while it is being edited, the edit moves to the composer, after any draft.
- `Thread.ActiveRun` no longer counts queued runs. With a follow-up queued, Stop named the queued
  run and the server refused it.

## Different from T3

- Editing happens in the row, not in the composer, and changes text only.
- Move up and down buttons; T3's web list had none.

## Not done

- Automatic deliveries (delegated results, notifications) are not listed; a hold on them still shows
  Resume.
- Attachments show as a count, without thumbnails. Senders other than guests are not named.
- Not run in the real GTK window or against a server here; checked with tests and rendered snapshots.
