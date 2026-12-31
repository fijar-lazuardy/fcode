# 14 — Diff comments and plan race

Status: **idea (2026-12-30)**. The big picture only; each part gets its own steps before it is built.

The aim is fewer "no, try again" rounds. Two features, in this order:

1. **Diff comments**: point at lines in the diff, write what is wrong, send all of it as one message.
2. **Plan race**: two models plan the same task, you pick a plan, and only that one is built.

Diff comments come first: they help with nearly every task, and should save tokens because the agent
does not have to guess what you mean. Plan race costs extra tokens, so it is for hard or open tasks.

## 1. Diff comments (desktop)

### What exists already

- **The phone has it.** Pick lines in a thread's diff, comment, and it goes with the next message.
- **The server needs no change.** A message carries comments as `review-comment` records
  (`packages/contracts/src/composerContext.ts`): file, lines, your text and that piece of the diff. The
  server spells them out for the agent.
- **The desktop has the parts.** Pull request diffs take comments on lines (`app/prdiff.go`), and the
  composer keeps quotes, each with a comment (`app/quotes.go`).
- **The gap:** in the changes panel, Comment only puts the file's name in the composer
  (`prefillComposer`), and the desktop does not send or show these records yet.

### How it should feel

- Click a line number or drag over lines in the changes panel. A comment box opens under them.
- Comments wait above the composer like quotes do, across files. Click one to go back to its line.
- Send puts them all in one message, with or without other text. They are saved with the draft.
- A sent message shows its comments, including those sent from the phone.

### Watch out for

- The agent may change the file while you write. The comment keeps the diff it was written on, and
  says when the lines have changed since. It is never silently moved to another line.
- Working tree, branch and thread diffs can show the same file differently. A comment remembers which.
- Use the phone's record as it is, so that both apps can read each other's comments.

## 2. Plan race

### How it should feel

1. In the composer, choose **Race plans** and two models. Three is the most.
2. Each model reads the code and writes a plan. Nobody changes files.
3. Compare the plans side by side, with the model, time and tokens where the provider reports them.
4. **Build this one** starts one implementation. The other plans stay readable.

You can stop a lane at any time, ask one for changes, or pick none.

### Cost

- Two plans and one build, not two builds. Each lane still reads the code itself, so it is not free.
- Always your choice per message, never a default. The composer says how many models will run.
- A time or token limit per lane is worth having, but not every provider reports tokens while it runs.

### Deciding which is best

You decide. The app only makes it quick:

- Every lane gets the same prompt, and is asked for the same parts: approach, files to change, risks,
  and how to check the result.
- Option to hide the model names until you pick, so that you judge the plan and not the brand.
- Later, a **Compare** button: a model lists where the plans differ and what each one misses. It does
  not pick a winner, because models can favor their own style and longer answers.

### What exists already

- Plan mode, plan cards and Implement on the desktop ([10](10-permission-and-plan-mode.md)).
- A message can implement a plan from another thread of the same project (`sourcePlanRef`), so the
  winning plan can go to a build thread.
- Read-only threads, from agent teams ([11](11-agent-teams.md)). Plan mode alone does not stop writes.

### To find out first

- **Can every model we care about give a plan the server will implement?** ACP agents report their plans
  as completed, and the server refuses to implement those. This decides whether a race can use the plan
  cards or needs plain text answers. Check it before designing the screen.
- Can a client start a read-only thread, or only a team's lead? If only a lead, that is a server change.
- What ties the lanes together, so that the sidebar shows one race and not three loose threads.

## Later, only if plan race gets used

- **Full race**: two models build it, each in its own worktree. Build, tests and lint decide who is
  still in, with the same checks for each and changed tests pointed out. Then you choose from the diffs.
  It costs about one full run per lane, and parallel builds need memory.
- **Scoreboard**: which model you pick for which kind of task, kept on your server. Few races make a
  poor statistic, so it shows counts and not only percentages.

## Not planned

- An AI that picks the winner by itself.
- Merging the best parts of several results automatically.
- Racing on every message.

## Order

| Step | Work                                                      | Done when                                                                     |
| ---- | --------------------------------------------------------- | ----------------------------------------------------------------------------- |
| 1    | Desktop: show the comments of sent messages               | A message with comments sent from the phone reads properly on the desktop     |
| 2    | Desktop: comment on lines in the changes panel, then send | Comments on two files reach the agent in one message with the right lines     |
| 3    | Try the plan questions above on the enabled providers     | We know which models can race, and whether the server must change             |
| 4    | Desktop: race two plans, compare, build one               | Two models plan, no file changes before the pick, and one implementation runs |
| 5    | Phone: compare and pick                                   | A race started on the desktop can be decided on the phone                     |

Stop after step 2 and use it for a week or two. Go on to plan race only if you still find yourself
asking a second model for its take.
