import { VcsProcessExitError } from "@t3tools/contracts";
import { unquoteGitPatchPath } from "@t3tools/shared/gitPatchPath";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Path from "effect/Path";

import type * as VcsProcess from "./VcsProcess.ts";

const operation = "GitVcsDriver.checkpoints.restoreCheckpoint";

// Paths stay as Git's C-quoted ASCII, so names that are not UTF-8 round-trip through stdin.
const canonical = (token: string) =>
  token.startsWith('"') && !token.includes("\\") ? token.slice(1, -1) : token;
const bare = (token: string) => token.replace(/^"|"$/g, "");
const isDirectoryEntry = (token: string) => bare(token).endsWith("/");
const withoutSlash = (token: string) => token.replace(/\/("?)$/, "$1");
const dotRelative = (token: string) =>
  token.startsWith('"') ? `"./${token.slice(1)}` : `./${token}`;

/**
 * Finds the files an undo must not delete or overwrite: those the checkpoint's rules ignore, and
 * those ignored just before the undo by rules the turn's new folders did not bring. Reads only.
 */
export const findIgnoredToProtect = Effect.fn("GitVcsDriver.checkpoints.findIgnoredToProtect")(
  function* (input: {
    readonly vcsProcess: VcsProcess.VcsProcess["Service"];
    readonly cwd: string;
    readonly commitOid: string;
    readonly scope: ReadonlyArray<string>;
  }) {
    const fileSystem = yield* FileSystem.FileSystem;
    const path = yield* Path.Path;

    const run = (
      cwd: string,
      args: ReadonlyArray<string>,
      options?: Partial<VcsProcess.VcsProcessInput>,
    ) =>
      input.vcsProcess.run({
        ...options,
        operation,
        command: "git",
        args: ["-C", cwd, "-c", "core.quotePath=true", "-c", "core.fsmonitor=false", ...args],
        cwd,
        spawnCwd: process.cwd(),
      });
    // Lists can pass the output limit, and acting on a cut one would delete files.
    const lines = (
      cwd: string,
      args: ReadonlyArray<string>,
      onLine: (line: string) => void,
      options?: Partial<VcsProcess.VcsProcessInput>,
    ) =>
      Effect.suspend(() => {
        const decoder = new TextDecoder();
        let pending = "";
        return run(cwd, args, {
          ...options,
          maxOutputBytes: 4_096,
          outputMode: "truncate",
          onStdoutChunk: (chunk) => {
            const parts = (pending + decoder.decode(chunk, { stream: true })).split("\n");
            pending = parts.pop()!;
            for (const part of parts) onLine(part);
          },
        });
      });

    const added = new Set<string>();
    yield* lines(
      input.cwd,
      [
        "-c",
        "diff.relative=false",
        "diff-index",
        "--cached",
        "--name-only",
        "--no-renames",
        "--ita-visible-in-index",
        "--diff-filter=A",
        input.commitOid,
        "--",
        ...input.scope,
      ],
      (line) => added.add(canonical(line)),
    );
    const untracked: string[] = [];
    const ignoredListing: string[] = [];
    // "matching" does not descend into a directory a rule ignores, such as node_modules.
    yield* lines(
      input.cwd,
      [
        "status",
        "--porcelain=v1",
        "--no-renames",
        "--untracked-files=all",
        "--ignored=matching",
        "--ignore-submodules=all",
        "--",
        ...input.scope,
      ],
      (line) => {
        const state = line.slice(0, 2);
        if (state === "!!") ignoredListing.push(canonical(line.slice(3)));
        else if (state === "??") untracked.push(canonical(line.slice(3)));
      },
      { env: { GIT_OPTIONAL_LOCKS: "0" } },
    );

    const [topLevel = "", gitDir = "", prefix = ""] = (yield* run(input.cwd, [
      "rev-parse",
      "--show-toplevel",
      "--absolute-git-dir",
      "--show-prefix",
    ])).stdout.split("\n");

    const links = new Map<string, boolean>();
    const isLink = Effect.fnUntraced(function* (target: string) {
      let link = links.get(target);
      if (link === undefined) {
        link = yield* fileSystem.readLink(target).pipe(
          Effect.as(true),
          Effect.orElseSucceed(() => false),
        );
        links.set(target, link);
      }
      return link;
    });
    // False for a path that is gone, or only reached through a symlink, which Git refuses to check.
    const isOnDisk = Effect.fnUntraced(function* (token: string) {
      const name = unquoteGitPatchPath(withoutSlash(token));
      // A name that is not UTF-8 cannot be looked up, so keep it.
      if (name.includes("\uFFFD")) return true;
      const segments = name.split("/");
      let current = topLevel;
      for (const segment of segments.slice(0, -1)) {
        current = path.join(current, segment);
        if (yield* isLink(current)) return false;
      }
      const target = path.join(current, segments.at(-1)!);
      return (
        (yield* fileSystem.exists(target).pipe(Effect.orElseSucceed(() => false))) ||
        (yield* isLink(target))
      );
    });
    const onDisk = (tokens: Iterable<string>) =>
      Effect.sync(() => links.clear()).pipe(
        Effect.andThen(Effect.filter(tokens, isOnDisk, { concurrency: 16 })),
      );

    const ignoredNow = yield* onDisk(new Set([...added, ...ignoredListing]));
    const candidates = yield* onDisk(new Set([...added, ...ignoredListing, ...untracked]));
    if (candidates.length === 0) return { unstage: [], keep: [], onDisk };

    // Maps each ignored path to the file holding the rule that ignores it.
    const checkIgnore = Effect.fnUntraced(function* (
      cwd: string,
      tokens: ReadonlyArray<string>,
      env?: NodeJS.ProcessEnv,
    ) {
      const sources = new Map<string, string>();
      if (tokens.length === 0) return sources;
      const result = yield* lines(
        cwd,
        ["check-ignore", "--no-index", "--verbose", "--stdin"],
        (line) => {
          const match = /^(.*?):\d+:(.*)\t([^\t]+)$/.exec(line);
          if (match === null || match[2]!.startsWith("!")) return;
          const token = match[3]!;
          sources.set(canonical(token.replace(/^("?)\.\//, "$1")), bare(match[1]!));
        },
        {
          // ./ keeps a leading ":" from reading as pathspec magic.
          stdin: tokens.map((token) => `${dotRelative(token)}\n`).join(""),
          allowNonZeroExit: true,
          ...(env === undefined ? {} : { env }),
        },
      );
      if (result.exitCode !== 0 && result.exitCode !== 1) {
        return yield* new VcsProcessExitError({
          operation,
          command: "git check-ignore",
          cwd,
          exitCode: result.exitCode,
          detail: result.stderr.trim() || "git check-ignore failed",
        });
      }
      return sources;
    });

    // Check-ignore reads rules from disk, so lay out the checkpoint's own rule files.
    const scratch = yield* fileSystem.makeTempDirectoryScoped({ prefix: "t3-checkpoint-ignore-" });
    const rules = path.join(scratch, "rules");
    yield* fileSystem.makeDirectory(rules);
    const ruleFiles = [":(glob)**/.gitignore"];
    const workspaceFolders = new Set([""]);
    let parent = "";
    for (const folder of prefix.split("/").filter(Boolean)) {
      ruleFiles.push(`:(top,literal)${parent}.gitignore`);
      parent += `${folder}/`;
      workspaceFolders.add(parent.slice(0, -1));
    }
    // --show-prefix is raw, while the other listings escape names outside ASCII.
    const holdsWorkspace = (folder: string) =>
      workspaceFolders.has(unquoteGitPatchPath(`"${folder}"`));
    const indexEnv = { GIT_INDEX_FILE: path.join(scratch, "index") };
    const plain = ["-c", "core.sparseCheckout=false", "-c", "submodule.recurse=false"];
    yield* run(input.cwd, [...plain, "reset", "--quiet", input.commitOid, "--", ...ruleFiles], {
      env: indexEnv,
    });
    yield* run(topLevel, [...plain, "checkout-index", "--all", `--prefix=${rules}/`], {
      env: indexEnv,
    });
    const atCheckpoint = yield* checkIgnore(rules, candidates, {
      GIT_DIR: gitDir,
      GIT_WORK_TREE: rules,
    });
    const before = yield* checkIgnore(topLevel, ignoredNow);

    const folders = new Set<string>();
    yield* lines(
      topLevel,
      ["ls-tree", "-r", "-d", "--name-only", "--full-tree", input.commitOid],
      (line) => folders.add(bare(line)),
    );

    const protectedPaths = candidates.filter((token) => {
      if (atCheckpoint.has(token)) return true;
      const source = before.get(token);
      if (source === undefined) return false;
      const segments = source.split("/");
      // info/exclude and the global excludes, which may also be named .gitignore.
      if (segments.pop() !== ".gitignore" || /^(?:\/|~|[A-Za-z]:)/.test(source)) return true;
      // The turn's own rule file would go on hiding its other files.
      if (/(?:^|\/)\.gitignore$/.test(bare(token))) return false;
      const folder = segments.join("/");
      return folders.has(folder) || holdsWorkspace(folder);
    });

    // A directory the checkpoint also has files in cannot be held whole.
    const keep: string[] = [];
    for (const token of protectedPaths) {
      const folder = bare(withoutSlash(token));
      const inCheckpoint = folders.has(folder);
      if (!isDirectoryEntry(token)) {
        // A file where the checkpoint has a folder gets replaced, so there is nothing to hold.
        if (!inCheckpoint) keep.push(token);
        continue;
      }
      if (!inCheckpoint && !holdsWorkspace(folder)) {
        keep.push(token);
        continue;
      }
      const name = unquoteGitPatchPath(token);
      if (name.includes("\uFFFD")) {
        return yield* new VcsProcessExitError({
          operation,
          command: "git ls-files",
          cwd: input.cwd,
          exitCode: 0,
          detail: "Cannot protect an ignored folder whose name is not valid UTF-8.",
        });
      }
      // Only what the closing reset covers may enter the index.
      const [workspace, ...excluded] = input.scope;
      const within = holdsWorkspace(folder) ? workspace! : `:(top,literal)${name}`;
      yield* lines(
        input.cwd,
        ["ls-files", "--others", "--full-name", "--", within, ...excluded],
        (line) => keep.push(canonical(line)),
      );
    }

    return { unstage: keep.filter((token) => added.has(token)), keep, onDisk };
  },
  Effect.scoped,
);

/** `update-index --index-info` input that takes paths out of the index, leaving the files. */
export const unstageEntries = (commitOid: string, tokens: ReadonlyArray<string>) =>
  tokens.map((token) => `0 ${"0".repeat(commitOid.length)}\t${token}\n`).join("");

/**
 * Input that tracks paths for the length of `git clean`, which leaves tracked ones. A gitlink
 * entry covers a whole directory. The reset afterwards drops every entry.
 */
export const holdEntries = (commitOid: string, tokens: ReadonlyArray<string>) =>
  tokens
    .map(
      (token) =>
        `${isDirectoryEntry(token) ? "160000" : "100644"} ${commitOid}\t${withoutSlash(token)}\n`,
    )
    .join("");
