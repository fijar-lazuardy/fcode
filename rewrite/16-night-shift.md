# 16 — Night shift

Status: **idea (2026-12-30)**. The big picture only. Needs [15](15-while-you-were-away.md) as its report.

A list of small tasks the server works through while you sleep, using subscription quota that would
otherwise go unused.

## How it should feel

1. During the day, add tasks from the desktop or phone: project, prompt, and a model if not the default.
2. Set the shift once: start and end time, how much quota to leave, and whether it is on tonight.
3. The server runs the tasks in your order, one at a time, each in its own worktree and thread.
4. In the morning, [While you were away](15-while-you-were-away.md) shows each one: finished, failed,
   needs an answer, or not started and why.

Nothing is merged or pushed. You open the thread, look at the diff, and decide.

Good tasks are small, clear and checkable: a flaky test, a cleanup, a missing test, a bug with steps to
repeat it. "Redesign settings" is not one.

## What exists already

- **Scheduled tasks** run a prompt once or on repeat, with a model, permission mode and a new worktree.
  The desktop can list, run, pause and delete them, but not create or edit them.
- **Continue after a usage limit**: a server setting, off by default (`autoResumeLimitedThreads`).
- **Usage limits** for Claude, Codex and Antigravity, with reset times.

You can already try the idea by hand: ask an agent to schedule three tasks an hour apart tonight.

## What is new

- **A list instead of times.** The next task starts when the last one ends, not on a guessed clock.
- **A quota floor.** Before each task, check what is left. Below the floor, start nothing more. Where a
  provider's limits are unknown, a cap on tasks and time applies instead.
- **An end.** No new task starts after the end time, and one that is still running is stopped. Its work
  stays in the worktree.
- **A reason for every task that did not run.**
- Adding, editing and reordering tasks in the apps.

## Rules to stay safe while nobody watches

1. **Off until you turn it on**, with one switch that stops it at once.
2. **One try.** A failed task is reported, not repeated. The shift goes on with the next one.
3. **No waiting all night.** A task that asks something is left for the morning, and the next one starts.
4. **You choose the permission mode for the shift.** Asking modes will stop often. Full access will not,
   but an agent can then do anything your user can, and a worktree does not prevent that. Say so where
   it is chosen.
5. **A limit ends the shift for that provider.** Resuming by itself must not carry a night task into your
   morning quota.
6. **After a restart**, go on with the next task. Never start one twice.

## How to build it

A small server feature that starts threads the way scheduled tasks do. Not built on workflows: they are
off by default, need a script, and the Go server leaves them out.

The Go server gets scheduled tasks at level 6 ([13](13-go-server.md)). Building this on Node first means
writing it again, so keep it small, and cover it in the suite that scores both servers. The Go server also
leaves out Antigravity's limits, so there it depends on the task and time cap.

## To find out first

- How fresh are the usage readings when no client is connected? The floor is only as good as they are.
- How much quota does a typical small task use? Run a few and measure before choosing a default floor.
- Weekly limits: a full night can eat into the week even if the short window resets. The floor probably
  has to look at both.
- Do worktrees of a real project build at night without your setup steps?

## Not planned

- Merging, pushing or opening pull requests by itself.
- The agent finding its own work to do.
- Several tasks at once. It drains quota faster and makes a bad night harder to read.

## Order

| Step | Work                                                      | Done when                                                           |
| ---- | --------------------------------------------------------- | ------------------------------------------------------------------- |
| 1    | Two or three nights by hand, with scheduled tasks         | We know whether the results are worth having, and what a task costs |
| 2    | Server: the list, start and end, one at a time, rules 1–6 | Restarting the server mid-shift neither loses nor repeats a task    |
| 3    | Server: the quota floor                                   | A shift stops at the floor and says so                              |
| 4    | Desktop: add, edit, reorder, turn on, stop                | A shift is set up and stopped without asking an agent               |
| 5    | Phone: add a task, turn on, stop                          | An idea on the couch becomes a task in a few taps                   |

If step 1 gives mostly work you throw away, stop there.
