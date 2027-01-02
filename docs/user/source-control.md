# Source control

Review what an agent changed, commit and push it, and handle pull requests and issues. Lokal works with
GitHub, GitLab, Forgejo, Gitea, Bitbucket, Azure DevOps, GitCafe and Cursor Origin.

## Review changes

Open the changes panel in the desktop app (Cmd/Ctrl+Shift+D), or a turn's changed files on the phone. The
desktop panel has tabs for **Changes**, **PRs**, **Issues**, **Files** and script **Output**.

- **A turn** shows only what the agent changed in it. Files that a pull, merge or rebase brought in are
  left out.
- **Uncommitted** changes (**Working tree** in the desktop app) show what is not committed yet.
- **Branch**, in the **Changes** tab of the desktop app, compares everything with another branch. Pick one
  under **Compare with**. **Fetch** gets the newest branches first.

Click a line number to comment on it. The comment goes to the agent with your next message.

In a project with several repositories, see [Review changes](./multi-repo-projects.md#review-changes).

## Commit, push and open a pull request

In the desktop app, open the **Changes** tab of the changes panel and choose **Working tree**. With
uncommitted changes, press **Commit & push** at the bottom; with only commits left to send, press **Push**.
The arrow beside it has **Commit**, **Commit, push & create PR**, **Push** and **Create PR**. Where the
branch can't be pushed, for example without a remote, the button says **Commit**.

On the phone, use **Git controls**: **Commit**, **Commit & Push** or **Commit, Push & PR**.

Leave the message empty to have it written for you. In the desktop app, pick the model that writes it
beside the button. Once a branch is pushed, **Create PR** is also in the thread's menu.

A pull request made this way is linked to the thread. So is one that an agent makes with `gh pr create` or
`glab mr create`.

### Switch branches

Click the branch at the top of a thread to switch to another or make a new one. Uncommitted changes come
along; if the switch would overwrite one, nothing happens. Threads without their own worktree share the
project's folder, so a switch changes the branch for all of them. Lokal doesn't switch while an agent
works there.

## Pull requests

**Pull requests** lists the pull requests of your projects. Open one to read it, look at its checks,
comment on lines, submit a review, merge it, or change its title, labels and reviewers, as far as the host
allows it. GitLab calls them merge requests. In the desktop app, the pull request button at the top of a
thread opens them in the **PRs** tab; press it again to close the panel.

A merge or review counts for the commits you were looking at. If someone pushed since, refresh first.

- **Desktop app:** **Fix…** on a comment or failed check puts it in a message for an agent, in this thread
  or a new one.
- **Phone:** **Work on PR** opens a new thread on the pull request's branch.

GitHub and GitLab also let you merge automatically once the checks pass, where the project allows it. Turn
on **Remove agent credits when merging** under **Settings → Source control & issues** on the phone to leave
"co-authored by" lines of agents out of GitHub merge and squash messages.

### Link a pull request to a thread

Paste its address in **Thread details** in the desktop app. On the phone, open the thread's git overview to
see what is linked.

The pull request's state shows on the thread, and the thread can
[settle by itself](./thread-sidebar.md#settle-threads-automatically) once it is merged.

### Have an agent watch a pull request

Ask the agent to watch or babysit a pull request. The server then checks it every two minutes and wakes
the agent when a check fails, the checks pass, someone comments, or the branch gets a conflict. Watching
ends when the pull request is merged or closed, and when you stop, settle or archive the thread.

### Review guides

A review guide is a tour of a pull request, written by a model: what to read first, and where a decision is
needed. It is a beta feature. On the phone, turn on **Review guides** under **Settings → Source control &
issues**, open a pull request's **Guide** tab and choose **Write guide**. Claude and Codex can write them.

## Issues

**Issues** lists the issues of your projects on GitHub, GitLab, Azure DevOps and Forgejo. Open one to read,
comment, edit or close it. In the desktop app, the issue button at the top of a thread opens them in the
**Issues** tab, and **Start thread** opens a new thread with the issue in the message.

To add Linear issues, connect Linear with an API key under **Settings → Source control and issues** in the
desktop app (or **Settings → Source control & issues** on the phone), then pick the teams for each project.

## Add a project

In both apps, **Add project** opens a folder that is already on the server. On the phone you can also:

- **Clone** a repository: pick a host or paste a Git address. The clone runs in the background, and you can
  write your first message meanwhile.
- Make a **New project**: Lokal creates a repository under `~/.lokal/projects` with a first commit, and a
  private one on GitHub if you want.

In the desktop app, ask an agent to clone or create a repository instead.

## Connect an account

Git and its sign-in live on the server. Install Git there and sign in to your host as the user that runs
Lokal. Pushing over SSH or HTTPS uses Git's own keys and passwords, apart from the sign-ins below.

On the phone, **Settings → Source control & issues** shows what each server found. Choose **Scan again**
after you sign in. There you can also save a token instead of using a host's command-line tool, and choose
which hosts to offer.

### GitHub

Any of these works. Lokal uses the first one it finds:

1. A token saved in the phone's settings.
2. `GH_TOKEN` in the [server's environment](./install.md#set-environment-variables), or
   `GH_ENTERPRISE_TOKEN` with `GH_HOST` for GitHub Enterprise Server.
3. [GitHub CLI](https://cli.github.com/) 2.81.0 or newer, signed in with `gh auth login`.

### GitLab

Install the [GitLab CLI](https://gitlab.com/gitlab-org/cli) and run `glab auth login`.

### Forgejo and Gitea

Install the [Forgejo CLI](https://codeberg.org/forgejo-contrib/forgejo-cli) or the
[Gitea CLI](https://gitea.com/gitea/tea) 0.16 or later. Sign in for each server you use, Codeberg included,
with `fj --host https://your-server auth add-token` or `tea login add`.

### Bitbucket

Save an access token, or your Atlassian email and an API token, in the phone's settings. The API token needs
read and write access to repositories and pull requests, and read access to your user and workspace. Or set
these in the server's environment:

```ini
Environment=T3CODE_BITBUCKET_EMAIL=you@example.com
Environment=T3CODE_BITBUCKET_API_TOKEN=your-token
```

For an access token, set `T3CODE_BITBUCKET_ACCESS_TOKEN` alone.

### Azure DevOps

Install the [Azure CLI](https://learn.microsoft.com/en-us/cli/azure/), then run:

```sh
az extension add --name azure-devops
az login
```

### GitCafe

```sh
bun install -g @gitcafe/cli
cafe auth login --host https://git.cafe/api
```

### Cursor Origin

Install the [Origin CLI](https://cursor.com/docs/origin/cli) and run `origin auth login`. If cloning or
pushing asks for a username, run `origin auth setup-git`.

## If something doesn't work

- **A host shows as not signed in:** run its login command on the server, as the user that runs Lokal, then
  scan again.
- **Pushing fails although the account is connected:** check Git's own keys or password for that remote.
- **A pull request doesn't load:** open it on the host's site, and check whether you hit its rate limit.
