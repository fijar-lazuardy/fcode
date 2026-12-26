# 11 — Agent teams

Status: **in progress (2026-12-25)**, branch `feat/agent-teams`.

## Progress

Each stage ends in a commit with its checks passing. To resume: take the first stage not marked done,
and read its section under Chunks.

| Stage | Work                                                                | State |
| ----- | ------------------------------------------------------------------- | ----- |
| 1a    | `access` on threads and delegated tasks; `RuntimePolicy` applies it | done  |
| 1b    | Adapters enforce it: Claude, Codex, Antigravity, OpenCode           | done  |
| 1c    | Live proof: a real child on each enabled provider tries to write    | part  |
| 2a    | Team contracts, settings and project default                        | done  |
| 2b    | Thread team id; role lookup in `delegate_task`; capabilities        | done  |
| 3a    | Desktop: Teams page and editor                                      | done  |
| 3b    | Desktop: project default and composer picker                        | done  |
| 4a    | Eval cases, failing first                                           | done  |
| 4b    | Lead instructions for every enabled provider                        | done  |
| 5a-1  | Server: `team_brief`, the goal gate, caps, brief in every task      | done  |
| 5a-2  | Server: approval question, the answer RPC, rewinds and forks        | done  |
| 5b    | Desktop: brief card                                                 | done  |
| 6a-1  | Server: review verdicts                                             | done  |
| 6a-2  | Server: round limit, Fixed order, skip, reviews wait for writers    | done  |
| 6a-3  | Lead instructions and evals for these rules                         | done  |
| 6b-1  | Server: `getTeamProgress`, the steps and rounds for clients         | done  |
| 6b-2  | Desktop: steps, skip, verdicts, role and model, flow and rounds     | done  |
| M0–M6 | Phone: see [12-mobile-teams.md](12-mobile-teams.md)                 | later |

The aim is a self-hosted alternative to Ampcode that uses your own subscriptions.

A team assigns a provider and model to each kind of work. You talk to one lead agent. It writes down
the goal, then hands work to the others through `delegate_task`.

### 1c results (2026-12-25)

Each thread first wrote a file in Full access, was marked read-only, then tried to read a file, edit,
use the shell, and call `delegate_task`.

- **Claude: proven.** The read worked. Edit and shell tools were gone, and `delegate_task` was denied.
- **Codex: not run end to end.** The CLI is not logged in on this machine. Its own sandbox, run
  with `codex sandbox`, refused a shell write in `read-only` and allowed it in `workspace-write`.
- **Antigravity: proven**, through real team roles. Hydrogen wrote its file as implementer. As a
  read-only planner, Neon could read; its edit and its shell command were refused. It then ended its
  turn with no answer, so read-only workers are now told that shell commands are refused.
- **OpenCode: not run.** Rules are unit-tested for both versions. An external OpenCode server runs its
  tools on its own machine, silently in that machine's copy if the path exists there, and gets none of
  our tools, so it cannot lead. Use a local OpenCode on the machine that runs the server.

To finish: start a server with its own `--base-dir`, `fcode thread start --wait` on the provider, set
`$.access` to `read-only` in that server's `orchestration_v2_projection_threads.payload_json`, then
`fcode thread send --wait` the attempts. After 2b a team role does this without touching the database.

A read-only Claude has no shell, so it cannot run `git diff`. Give a reviewer the diff in its task.

### 4 results (2026-12-25)

`evals/agent-teams` runs a real server and real providers on subscriptions, with OpenCode's free model
by default. On the final wording, leads on Opus, Haiku and OpenCode did small changes themselves and
handed out a feature; all three asked the advisor about a permanent choice, OpenCode's not every time,
and none about a constant's name. A lead whose implementation role was switched off said so and asked.
One run went through to review, which found a real bug.

- OpenCode is now proven as a lead and as a worker, but not its read-only limits.
- In one of eight OpenCode runs the lead had no `delegate_task` tool, and said so. Not explained yet.
- Codex as a lead is only unit-tested. Pi gets no team instructions: it does not use the shared text.

## Decided

- Flow: both. **Auto** lets the lead choose the steps. **Fixed** makes it follow your order.
- The goal is written down before any work is handed out.
- Plan approval is a per-team toggle, on by default.
- Teams are global, with a default. A project can choose another team or none.
- Any enabled provider can fill any role.
- All roles share the thread's checkout, with one writer at a time.

## What exists already

- `delegate_task` runs a child on any enabled provider, in the parent's checkout or its own worktree.
  The child's end wakes the parent.
- It already takes `role`: `research`, `implementation`, `review`, `design`, `test`, `general`. Today
  this only adds "Act as the … sub-agent" to the prompt.
- Server settings already support per-project overrides.
- The desktop app already lists child threads, with status and Stop.
- This install can delegate to Claude, Codex and Antigravity. Neon and Hydrogen are both in
  Antigravity's model list. OpenCode, Cursor, Grok, fx, Kiro, Muse and Pi are disabled.

## Model

A team has a name, a lead model, `flow` (`auto` or `fixed`), `planApproval`, limits, and roles. A role
has a provider instance, model, options and optional instructions. Its access follows from the role:
only `implementation` writes.

| Role             | Example                                            | Access    | Returns                               |
| ---------------- | -------------------------------------------------- | --------- | ------------------------------------- |
| Lead             | Claude Opus                                        | thread's  | The answer to you                     |
| `research`       | Claude Haiku                                       | read-only | Files, facts, open questions          |
| `plan` (new)     | Gemini Neon                                        | read-only | Steps, risks, how each is checked     |
| `implementation` | Gemini Hydrogen                                    | write     | What changed, commands run, results   |
| `review`         | Codex, not the implementer                         | read-only | Pass or fail against each "done when" |
| `advisor`        | A strong model from another provider than the lead | read-only | A recommendation with reasons         |

- Settings: `agentTeams` (global list) and `defaultAgentTeamId` (global, overridable per project,
  `null` for none). To vary a team for one project, duplicate it and select the copy there.
- A thread stores its team id. New threads take the project's default when they are created; threads
  from before that, workflow steps and children have none. A change applies to later delegations.
- `delegate_task` with a `role` and no `target` uses the team's model. An explicit `target` wins, so
  "use Sonnet for this one" still works. Access follows the role even then. No team means today's behavior.
- If a role's provider is disabled or signed out, the call fails with that reason. No silent switch.

## Goal and approval

A new tool, `team_brief`, records:

- **Goal**: one or two sentences.
- **Done when**: checks someone else could verify.
- **Limits**: what not to touch.
- **Plan**: added later, before implementation.

Rules the server enforces in `delegateTask` when the thread has a team:

1. No role runs before there is a goal and at least one "done when". If your request is unclear, the
   lead asks you first.
2. With approval on, a role with write access is refused until you approve the brief and plan.
3. Changing the goal or plan cancels the approval.
4. The server adds the current goal, "done when" and limits to every child's task, so each model gets
   the same text and not the lead's retelling.

The brief is a card in the thread, with Approve, Edit and Request changes. Approving wakes the lead.
Approval is also asked as an ordinary question in the thread, so a client without the card, such as
today's phone app, can answer it.

### 5a design (2026-12-25)

Planned by the planner, checked by the advisor. Built.

- **Stored** as one optional field, `teamBrief`, on the thread, never on the shell. Internal commands
  change it and emit `thread.metadata-updated`; no new event, no migration.
- **Approval belongs to a revision and a team**, not to a flag. Each change of content gets a new
  server-made `revisionId`, and a decision names the revision and the team it is about. It is void once
  the latest run at the time of the decision was rolled back, by our rewind or by the provider's own.
- **Stored loosely, checked strictly**: sizes are limited on commands and tools only, the status is an
  open string, and anything unknown means not approved. Dropping an unreadable brief to null would
  delete it on the next write of the thread.
- **The question** is an ordinary message-type `user_input` request tied to the lead's current run, so it
  shows where it was asked and outlives the turn and a restart. It holds the whole brief. Only the exact
  Approve option approves; other text is a request for changes. `userOnly` requests are refused by the
  orchestrator unless the user's own websocket connection sent the answer.
- **One RPC for the card**: thread, revision, decision, optional feedback and the user's own edits. Edits
  make a new revision and its approval in one commit. It works with no question open, because a question
  can be dismissed, and settling or archiving a thread, or changing its team, cancels it.
- **The gate** runs in the orchestrator under the thread's lock, and its refusals leave no rejected
  receipt. It holds every task that is not read-only, also with the roles `design`, `test`, `general` or
  none. Whether a running child can write is read from its own thread.
- Recording the same content again does nothing if it is approved or waiting, and asks again otherwise.
- Children never get the brief field, only its text in their task. Forks keep the content without a
  decision. Each task records the revision it was given.
- A team that was deleted holds nothing back: only the user can delete one.
- `team_brief` is offered to every top-level thread while the server has teams. Hiding it by thread would
  lock out a thread that joins a team later, because providers keep the tool list of a session. Workflow
  steps and tasks from another machine see it too; it refuses them. A side chat keeps neither the team nor
  the brief.

With approval on, nothing goes to another machine before it: a task there can always write.

Left out on purpose: a running writer is not stopped when the brief changes, the lead is told. A message
to a finished writer is not gated yet. An agent with a shell and your credentials can act as a client. While a
question is open, a thread stopped by a usage limit does not resume by itself, as with any question.

### 6a design (2026-12-25)

Built. A full run with a Haiku team and a real Neon reviewer went through not verified, fail, stop, the
user's reply, pass, and a skipped step.

- **Verdict**: a review's run declares a result schema made from the brief's "done when", and the
  reviewer hands it in with `t3_submit_output`. The server derives the outcome. The checks are read back
  from the run's own schema, so a brief changed during the review does not change what was judged.
- **No verdict** is stored as `missing`: neither pass nor fail. A follow-up to a reviewer is a
  conversation and gives none. Neon ends its turn silently after a refused edit, which ends this way.
- **Not verified** completes the review step, because a read-only reviewer often cannot run tests and a
  Fixed team would be stuck. It still starts the count of rounds, so the lead cannot loop on it.
- **Rounds and order are worked out from stored rows** each time, never from a counter. After a failed
  review every task the lead starts that can change files counts, however it ends.
- **The user steps in** with a message, an answer or a plan decision that came over their own connection.
  `fcode thread send` does not count, because an agent with a shell can run it too.
- **A piece of work** ends when every step is done or skipped, and the user's next message starts another.
  `briefRevisionId` cannot mark it: adding a plan or editing the brief changes it midway.
- **A skip** belongs to the piece it was made in, or to the next one if that piece had ended. The server
  refuses a skipped step, which is how the lead learns of the skip.

- **Clients ask `orchestration.getTeamProgress`** for the steps and rounds. The stored skips include those of
  earlier pieces, so a client cannot tell which hold, and the rules should not exist once per client. The
  answer also changes with the team's settings.

## Flow

- **Auto**: the lead picks roles. It may skip any of them for a small fix. Rules 1–4 still apply.
- **Fixed**: an ordered list, by default research → plan → implementation → review. The server refuses
  a role whose earlier steps have not completed. You can skip a step (the button comes in 6b); the lead cannot.
- The **advisor** is not a step. In either flow the lead may ask it about a hard decision: a choice
  between approaches, a bug nobody can explain, or a reviewer and implementer who disagree. The lead
  still decides, or you do if the goal or plan would change. It never approves each step.
- A failed review goes back to a new `implementation` child with the findings, at most 2 rounds by
  default. Then the lead stops and asks you.
- Children running at once are capped, 4 by default. Only one child with write access runs at a time.
- A review waits until no child with write access is running.

All roles use the thread's checkout at first, so the reviewer sees the implementer's edits. Child
worktrees start from the parent's commit and would hide uncommitted work. Put the thread itself in a
worktree to keep your main checkout clean.

### Not using the workflow engine

It is durable and can already run agents on chosen models. But it is off by default, the desktop app
has no page for it, its runs are not children of your thread, and clients have no RPC to start one.
Fixed flow through `delegate_task` keeps one path. Use workflows later for unattended runs.

## Read-only

Plan mode is not a guarantee. On Codex it leaves Full access's sandbox open, and Antigravity's
adapter sets only a permission mode. The narrower runtime modes ask you; they do not block.

Add `access: "read-only"` to the child thread. `RuntimePolicy` turns it into the `readOnly` sandbox
policy, which some adapters already understand:

| Provider        | Today with a `readOnly` policy                                                       |
| --------------- | ------------------------------------------------------------------------------------ |
| Codex           | Passed to Codex's own sandbox                                                        |
| Claude          | Tools limited to Read, Glob and Grep, so no shell                                    |
| Antigravity     | Must also run in `default` mode, where it asks and we refuse. `yolo` would skip that |
| OpenCode        | The v1 adapter handles it; v2 needs checking                                         |
| Other providers | Check when enabled                                                                   |

Settings labels a provider "not enforced" until a test proves it. It can still be picked.

A read-only reviewer may be unable to run tests. The implementer therefore runs them and returns the
output, and the lead can rerun them.

## Desktop UI

- **Settings → Teams**: the list of teams, with add, duplicate, delete and "use by default".
- **Team editor**: name, lead, and one row per role with a model picker covering every enabled provider,
  that model's own options (such as effort), and optional instructions. Changes save at once. Auto or
  Fixed, plan approval and the limits are added with the stages that enforce them (5b, 6b), so that no
  switch does nothing.
- A role row warns when its provider is disabled or signed out, its model is gone, or read-only is not
  enforced there. A role can be left empty; the lead then does that work itself.
- **Project settings**: use the global default, another team, or none.
- **Composer**: a team picker beside the permissions. A new thread starts on its team's lead, unless
  you pick another model. Choosing a team in an existing thread moves it to that team's lead. Worker
  threads have no picker.
- **Thread**: the brief card, the steps in Fixed flow, and role and model on each child row.

## Chunks

Each one is usable by itself.

1. **Read-only proof.** Add `access`, then try to write a file through Claude, Codex and Antigravity
   children. This comes first because the role design depends on it.
2. **Teams on the server.** Contracts, settings, project default, thread team id, role lookup in
   `delegate_task`, and the `plan` role. `orchestrator_capabilities` returns the thread's team.
3. **Desktop: set up and pick a team.** The Teams page, project default and composer picker below.
4. **Lead instructions.** A section sent only to threads with a team, for every enabled provider. It
   must tell the lead to use `delegate_task` for team roles even on its own provider: today's text
   prefers native subagents, which would skip the team's rules. Add eval cases first.
5. **Brief and approval.** `team_brief`, the gate, the approve, edit and skip commands, and the caps,
   with the desktop brief card.
6. **Review loop.** Structured verdict per "done when", round limit, and Fixed order, with the desktop
   step list.
7. **Phone.** Its own plan, [12-mobile-teams.md](12-mobile-teams.md).

After chunk 4 you can try your example team, set up entirely in the app. Chunk 5 adds the enforced
goal and approval.

### Later: parallel writers

The lead splits work into parts that should not overlap and commits the starting point. Each writer
gets a worktree and commits to its own branch. The lead merges the branches one at a time, resolves
conflicts, and asks you when a conflict is a choice between two behaviors. Tests and review run on
the merged result.

Later: a backup model per role, usage per role, two implementers racing in worktrees, custom roles.

## Known limits

- The gate covers `delegate_task`. The lead can still edit files itself, or use its provider's native
  subagents. Instructions discourage it; only a read-only lead would prevent it.
- Dropping a request halfway and asking for something else keeps the steps already done. A new thread
  starts clean.
- A message from an unrelated thread to a finished writer does not hold back a review.
- A task on another machine follows the order and the rounds but holds back no review here. A message to a
  finished one counts as a round and is not refused.
- Children start without the thread's history. Bad briefs give bad results.
- One request spends several subscriptions. The caps bound the number of children, not their usage.
- Children on a linked environment use that machine's providers. Teams are local-only at first.

## Tests

- Role lookup: team, explicit target, project override, disabled provider.
- Gate: no goal, no approval, plan changed after approval, out of order, over the cap, retried call.
- Read-only: a write attempt per provider adapter.
- Restart while waiting for approval, and while a child runs.
- Evals: records a goal first, uses the team's roles, skips delegation for trivial work in Auto,
  stops after the last review round, asks the advisor on a hard choice and not on an easy one.
