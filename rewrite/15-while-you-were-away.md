# 15 — While you were away

Status: **idea (2026-12-30)**. The big picture only.

One screen that answers "what happened, and what do I do now?" for every project and server. It
costs no tokens: it only shows what is already stored. It is also the morning report for
[night shift](16-night-shift.md), so it comes first.

## How it should feel

Opened from the sidebar, or offered when you come back after a few hours. Three groups, in this order:

1. **Needs you**: approvals, questions, plans waiting for a decision.
2. **Failed or stopped**: with the reason in one line, such as a usage limit and when it resets.
3. **Finished**: the thread, its project, how long ago, and its pull request if it has one.

Below them, one quiet line for what is still running.

- Open a row to go to its thread. Coming back keeps your place in the list.
- Mark one or all finished rows as seen. Marking can be undone.
- A row leaves by itself once you deal with it, here or on another device.
- Nothing to show is a good result, and says so.

## What exists already

- **"Seen" is per thread and shared by your devices** (`lastVisitedAt`). So the list is built from what
  you have not seen, and needs no "last time I was here" clock that would differ between phone and desktop.
- The thread list already carries status, the waiting request, the last error, the limit's reset time,
  when the last run ended and linked pull requests.
- The desktop sidebar can filter by Needs you, Running or Unread, across projects and servers.
- Desktop and phone notifications say when something happens. This screen is for after the fact.

So a first version should be desktop only, with no server change.

## What is new

- The three groups on one page. The sidebar filters show one list at a time.
- Failures as their own group. No filter shows them today.
- Later: the last lines of the agent's answer and the size of its diff. The list does not carry these.
  Fetch them for the rows on screen only, never for every thread at start.

## Watch out for

- **Today's "unread" is not enough.** `IsUnread` in the desktop's `state/types.go` says no for a thread that
  was never opened and for one whose run was stopped. Night shift makes both. This page needs its own
  rule, without filling the list with every old thread that was never opened.
- **It must not become a second sidebar.** No sorting, folders or search. If it needs those, it failed.
- Subagents report to their parent. Show the parent once, not each child.
- An unreachable server is named as such. Its threads are not shown as "all done".
- No AI summary at first. It would cost tokens each morning, and could hide a failure behind nice words.

## Order

| Step | Work                                       | Done when                                                                       |
| ---- | ------------------------------------------ | ------------------------------------------------------------------------------- |
| 1    | Desktop page with the three groups         | After a night away, you know what to do first without opening a thread          |
| 2    | Answer lines and diff size on visible rows | You can dismiss small results without opening them                              |
| 3    | Phone                                      | The same threads in the same groups, and marking one there clears it on desktop |
