# 10 — Desktop permission mode and plan mode

Status: **done (2026-12-22)**, branch `feat/desktop-permission-and-plan-mode`.

The composer picks what an agent may do without asking, and whether it plans first. A proposed plan
is a card with Copy and Implement. Client-only.

- `app/modes.go`, `state/modes.go`: the permission control and the mode commands. A provider's
  missing modes are left out; modes above a managed policy's ceiling show, with the reason.
- `app/plan.go`, `state/plan.go`: the Plan toggle and the plan card. Implement leaves plan mode, then
  sends the plan with a `sourcePlanRef`, as T3 did.
- New threads start with the project's `defaultRuntimeMode`, else the server's, else Full access.

## Kept safe

- The control shows the mode in force. A pick shows only once the thread's stream carries it, so a
  failed change has nothing to undo.
- A message sent during a change waits for the server's answer, and is not sent if the change fails.
  Queue buttons and Implement are off meanwhile.
- A change reaches the next turn, never the running one. When the two differ, a line above the
  composer says what the running turn has (`startedModes` on the attempt).
- `thread.runtime-mode.set` closes sessions that cannot switch in place (Claude, Cursor, Grok, Pi and
  others), and a running turn with them. The menu is off while such a turn runs. Codex can switch.

## Different from T3

- T3 kept a pick in the draft and set it with the next message. Here it is set at once, so queued
  messages and other clients follow it too.
- Implement stays on the plan after Plan is turned off, until another turn runs outside plan mode.
- A plan counts as implemented when a run in the thread refers to it. Its `completed` status is not
  enough: ACP agents report every plan completed, and the server refuses to implement those, so they
  get no Implement.

## Not done

- Implement in a new thread, and saving a plan to a file.
- A default for new threads in the app's settings, and T3's `mod+shift+a` shortcut.
- Not run in the real GTK window or against a server here; checked with rendered snapshots.
