# Project settings

A project is a folder on a server. Its settings change how agents work in that folder. What you don't
change follows the server's settings.

- **Desktop app:** right-click the project in the sidebar and choose **Project settings…**.
- **Phone:** open **Settings** and pick the project in the filter at the top. The pages you open then
  change that project. **Use defaults** goes back to the server's settings.

You can give a project its own default model, permission mode, [agent team](./agent-teams.md), worktree
cleanup rules and scripts, and turn providers off for it. **Same as server** undoes a choice in the desktop
app (**Follow server** on the phone).

The server's own settings are under **Settings → New threads**, **Threads** and **Worktrees** in the
desktop app, and under **Settings → Threads** and **Worktrees** on the phone. Both apps save them on the
server, so your other devices follow them.

## Add, archive and remove a project

Choose **Add project** and pick a folder on the server. On the phone you can also clone a repository or
create a new one; see [Source control](./source-control.md#add-a-project).

On the phone, **Settings → Projects → Organize** pins a project to the top of the project lists, or
archives one you are done with. Its threads and files stay.

Removing a project deletes its threads for good. The files in its folder stay.

## Scripts

A script is a command you run often, such as a dev server or the tests. Add them in the project's settings
in the desktop app, and run them with the play button at the top of a thread. They run on the server, in
the folder the thread works in.

One script can run by itself when a worktree is created, for example to install packages, and one when a
thread settles, for example to delete build files. You can also let a script stop when its thread settles.

A repository can suggest scripts in a `t3.json` file. **Import from t3.json** copies them into the project.
Check what a script does before you run one from a repository you don't trust.

## Worktrees

**Settings → Worktrees** sets how a server makes worktrees.

- **Folder:** where new worktrees go. Empty means `~/.lokal/worktrees`. Existing ones stay where they are.
- **Branch names:** a fixed prefix, a prefix by kind of work such as `feat/` or `fix/`, or your own
  instructions. The default prefix is `t3/`.

### Delete old worktrees

Worktrees take up space. Cleanup is off until you turn on a rule: when a thread is settled, when its pull
request is merged, when it was inactive for a number of days, when it has no new commits, or when its
thread is deleted. The server checks once an hour.

Commits and branches stay, and a thread you go on with gets its worktree back. Files that are not in Git
can be lost, so choose what protects a worktree from being deleted:

| Keep a worktree with     | What can still be lost                                       |
| ------------------------ | ------------------------------------------------------------ |
| **Changed or new files** | Files that Git ignores, such as `.env`. This is the default. |
| **Any file not in Git**  | Only `node_modules`.                                         |
| **Changed files only**   | New files not added to Git, and files that Git ignores.      |

**Settings → Maintenance → Clean up now…** runs the rules at once and shows what was deleted or kept, and
why.

### Large repositories and submodules

New worktrees check out every file and all submodules. In the repository's `t3.json` you can change that:

- `"worktreeSubmodules"`: `"top-level"` checks out only the submodules the repository itself declares, and
  `"none"` skips them.
- `"worktreeSparsePatternsPath"`: a file with Git sparse-checkout patterns. New worktrees then hold only
  the files that match. This needs Git 2.35 or newer.

## Scheduled tasks

A scheduled task sends a prompt by itself, for example every weekday at 9. Ask an agent to make one, such
as "every weekday at 9, summarize new issues", or create it on the phone under **Settings → Scheduled
tasks**. Both apps list the tasks, run one now, pause or delete it.

Times are in the server's time zone, and the server has to be on. A task that missed a one-time run does
it when the server is back.

A task can start a new thread for each run, or post every run in one thread. One that posts in a thread
you archived fails until you unarchive the thread, so settle the thread instead.

### Start a task from another service

Choose **On webhook** as the schedule to run a task when another service calls its address. Lokal gives
you the path: put your server's address in front of it, such as `http://100.x.y.z:13780`. Only services
that can reach your server can call it, so a service on the internet such as GitHub can't, unless you
publish that address yourself.

Put values from the request in the prompt with placeholders: `{{body.path}}` for a JSON or form field,
`{{headers.name}}`, `{{query.name}}`, `{{body}}` or `{{request}}`.

Anyone who has the address can start a run and write part of the prompt, so keep it private. The agent is
told that these values are untrusted, but that is no guarantee. **Rotate** makes a new address and stops
the old one.

## Several repositories

A project can cover more than one repository. See
[Projects with several repositories](./multi-repo-projects.md).
