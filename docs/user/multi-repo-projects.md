# Projects with several repositories

A project can cover more than one repository, so one thread can read and change all of them. This
fits three common setups:

- A plain folder that holds several repositories, such as `shop/api` and `shop/web`.
- A repository that works alongside others it depends on, anywhere on the machine.
- A repository with submodules.

The project folder does not have to be a Git repository itself.

## Which repositories a project covers

There is no list to keep. A project covers every repository inside its folder: Lokal looks one
level down, and one level further inside folders that are not repositories themselves, such as
`src` or `packages`. It reads the disk each time, so a repository you clone there is part of the
project straight away, and one you delete is gone from it. Worktrees of another repository are left
out.

On the phone, **Settings → Projects → Repositories** shows what the project covers on each server.

### Folders outside the project

A repository somewhere else on the machine has to be added, because adding it lets agents work in a
place they could not reach before.

- On the server, run `lokal project add <path> --track <folder>`, with the project's own path first.
- If the project folder has a `.code-workspace` file, the folders it lists outside the project are
  offered on the phone under **Repositories** with an **Add** button.

**Remove** takes an added folder out of the project. It never deletes files. Added folders are
paths on one machine, so the same project on another machine has its own. A project can cover up to
128 folders.

### Leave a repository out

To keep a repository inside the project folder out of the project, name it in the `t3.json` in the
project folder, relative to that folder:

```json
{
  "ignoreRepositories": ["vendor/big"]
}
```

It is then not reviewed on its own and gets no worktree. Because the file is checked in, the choice
applies on every machine.

### Submodules

Submodules are checked out when a worktree is created. If that fails, a submodule stays
uninitialized and the thread does not list it until you run `git submodule update --init` in the
thread's folder. A thread that changes one shows it as its own repository, with its own diff and
Git actions, while the repository that holds it shows the changed pin. A submodule never
gets a worktree of its own, because its parent repository decides where it is checked out.

## Review changes

Each turn lists the files it changed, grouped by repository, and its diff covers all of them. See
[Review changes](./source-control.md#review-changes).

## Commit, push, and open pull requests

Git actions run in one repository at a time. On the phone, open **Git controls** in the thread and tap one of
the **Repositories** for its own commit, push and pull request actions. In the desktop app, ask the agent to
commit in the other repositories.

A pull request opened in a repository is linked to the thread under that repository, not under the
project's.

## Worktree threads

**New worktree** works for these projects too. The thread gets its own folder laid out like the
project, and each repository you choose gets a worktree there, all on the thread's branch.

On the phone, choose the repositories before you send.
Every repository is included when the project covers eight or fewer; with more, none is
included until you choose. A repository with no commit yet is left out, since it has nothing to
branch from. To bring another repository into a running thread, pick it under **Other
repositories** in **Git controls**.

Each repository starts from the thread's base branch where it has a branch of that name, and from
its own default branch otherwise.

In a plain folder, the files outside your repositories are shared links to the originals, not
copies. Editing one changes it for every thread.

## Limits

- One Git action runs in one repository. There is no commit or push across several at once.
- Only the project folder's `t3.json` is read. Setup scripts and actions inside one of its
  repositories are not picked up.
