import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import { ProjectId } from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Layer from "effect/Layer";
import * as Path from "effect/Path";

import * as SqlitePersistence from "../persistence/Sqlite.ts";
import * as TaskFolderStore from "./TaskFolderStore.ts";

const database = SqlitePersistence.layerMemory.pipe(Layer.provideMerge(NodeServices.layer));

it.layer(database)("TaskFolderStore", (it) => {
  it.effect("finds a task folder by its real path after the data folder moved", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const path = yield* Path.Path;
      const home = yield* fs.realPath(
        yield* fs.makeTempDirectoryScoped({ prefix: "task-folder-store-" }),
      );
      const before = path.join(home, ".fcode");
      const after = path.join(home, ".lokal");
      const root = path.join(before, "worktrees", "task");
      yield* fs.makeDirectory(root, { recursive: true });
      yield* Effect.flatMap(TaskFolderStore.TaskFolderStore, (store) =>
        store.put({
          root,
          projectId: ProjectId.make("project:moved"),
          projectRoot: path.join(home, "project"),
          anchor: root,
          projectPath: root,
          projectIsWorktree: false,
          repositories: [],
        }),
      ).pipe(Effect.provide(TaskFolderStore.layer));

      yield* fs.rename(before, after);
      yield* fs.symlink(after, before);

      const found = yield* Effect.flatMap(TaskFolderStore.TaskFolderStore, (store) =>
        store.findContaining(path.join(after, "worktrees", "task", "src")),
      ).pipe(Effect.provide(Layer.fresh(TaskFolderStore.layer)));
      assert.equal(found?.root, root);
    }),
  );
});
