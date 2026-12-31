import * as HostProcess from "./HostProcess.ts";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Path from "effect/Path";

const DEFAULT_LOKAL_HOME_DIR_NAME = ".lokal";
const LEGACY_FCODE_HOME_DIR_NAME = ".fcode";

export function defaultDataHomeCandidates(
  home: string,
  path: Pick<Path.Path, "join">,
): { readonly lokal: string; readonly legacy: string } {
  return {
    lokal: path.join(home, DEFAULT_LOKAL_HOME_DIR_NAME),
    legacy: path.join(home, LEGACY_FCODE_HOME_DIR_NAME),
  };
}

/**
 * Picks the default data directory without moving anything:
 * ~/.lokal if it exists, else ~/.fcode if it exists, else ~/.lokal.
 */
export const resolveDefaultDataHome = Effect.fn("dataHome.resolveDefaultDataHome")(function* (
  home: string,
): Effect.fn.Return<string, never, FileSystem.FileSystem | Path.Path> {
  const fs = yield* FileSystem.FileSystem;
  const path = yield* Path.Path;
  const { lokal, legacy } = defaultDataHomeCandidates(home, path);
  if (yield* fs.exists(lokal).pipe(Effect.orElseSucceed(() => false))) {
    return lokal;
  }
  if (yield* fs.exists(legacy).pipe(Effect.orElseSucceed(() => false))) {
    return legacy;
  }
  return lokal;
});

/**
 * Sync variant for scripts or tests that already have an exists predicate.
 */
export function resolveDefaultDataHomeSync(
  home: string,
  path: Pick<Path.Path, "join">,
  exists: (candidate: string) => boolean,
): string {
  const { lokal, legacy } = defaultDataHomeCandidates(home, path);
  if (exists(lokal)) return lokal;
  if (exists(legacy)) return legacy;
  return lokal;
}

const resolveBestEffort = (
  fs: FileSystem.FileSystem,
  path: Path.Path,
  target: string,
): Effect.Effect<string> =>
  fs.realPath(target).pipe(
    Effect.catch(() => {
      const parent = path.dirname(target);
      if (parent === target) return Effect.succeed(path.resolve(target));
      return resolveBestEffort(fs, path, parent).pipe(
        Effect.map((realParent) => path.join(realParent, path.basename(target))),
      );
    }),
  );

/**
 * True when `candidate` resolves to either ~/.lokal or ~/.fcode (including through symlinks).
 */
export const isLiveDataHome = Effect.fn("dataHome.isLiveDataHome")(function* (
  candidate: string,
  home: string,
  options?: { readonly platform?: string },
): Effect.fn.Return<boolean, never, FileSystem.FileSystem | Path.Path> {
  const fs = yield* FileSystem.FileSystem;
  const path = yield* Path.Path;
  const platform = options?.platform ?? (yield* HostProcess.Platform);
  const comparable = (value: string) => (platform === "linux" ? value : value.toLowerCase());
  const { lokal, legacy } = defaultDataHomeCandidates(home, path);
  const [resolvedCandidate, resolvedLokal, resolvedLegacy] = yield* Effect.all([
    resolveBestEffort(fs, path, path.resolve(candidate)),
    resolveBestEffort(fs, path, path.resolve(lokal)),
    resolveBestEffort(fs, path, path.resolve(legacy)),
  ]);
  const target = comparable(resolvedCandidate);
  return target === comparable(resolvedLokal) || target === comparable(resolvedLegacy);
});

/**
 * Resolves the canonical live data home paths (both ~/.lokal and ~/.fcode, plus their real paths).
 */
export const resolveLiveDataHomes = Effect.fn("dataHome.resolveLiveDataHomes")(function* (
  home: string,
  extraHomes: ReadonlyArray<string> = [],
): Effect.fn.Return<ReadonlyArray<string>, never, FileSystem.FileSystem | Path.Path> {
  const fs = yield* FileSystem.FileSystem;
  const path = yield* Path.Path;
  const { lokal, legacy } = defaultDataHomeCandidates(home, path);
  const candidates = [lokal, legacy, ...extraHomes];
  const resolved = yield* Effect.forEach(candidates, (dir) =>
    resolveBestEffort(fs, path, path.resolve(dir)),
  );
  return [...new Set(resolved)];
});
