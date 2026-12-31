import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Path from "effect/Path";

import {
  isLiveDataHome,
  resolveDefaultDataHome,
  resolveDefaultDataHomeSync,
  resolveLiveDataHomes,
} from "./dataHome.ts";

it.layer(NodeServices.layer)("dataHome", (it) => {
  it.effect("prefers ~/.lokal, falls back to ~/.fcode, else ~/.lokal", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const path = yield* Path.Path;
      const home = yield* fs.makeTempDirectoryScoped({ prefix: "lokal-data-home-" });
      const lokal = path.join(home, ".lokal");
      const legacy = path.join(home, ".fcode");

      // Neither exists -> ~/.lokal
      assert.equal(yield* resolveDefaultDataHome(home), lokal);
      assert.equal(
        resolveDefaultDataHomeSync(home, path, () => false),
        lokal,
      );

      // Only ~/.fcode exists -> ~/.fcode
      yield* fs.makeDirectory(legacy);
      assert.equal(yield* resolveDefaultDataHome(home), legacy);
      assert.equal(
        resolveDefaultDataHomeSync(home, path, (p) => p === legacy),
        legacy,
      );

      // Both exist -> ~/.lokal
      yield* fs.makeDirectory(lokal);
      assert.equal(yield* resolveDefaultDataHome(home), lokal);
      assert.equal(
        resolveDefaultDataHomeSync(home, path, () => true),
        lokal,
      );

      // ~/.fcode is a symlink to ~/.lokal -> ~/.lokal
      yield* fs.remove(legacy, { recursive: true });
      yield* fs.symlink(lokal, legacy);
      assert.equal(yield* resolveDefaultDataHome(home), lokal);
    }),
  );

  it.effect("recognizes both ~/.lokal and ~/.fcode as live homes, including through symlinks", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const path = yield* Path.Path;
      const home = yield* fs.makeTempDirectoryScoped({ prefix: "lokal-live-home-" });
      const lokal = path.join(home, ".lokal");
      const legacy = path.join(home, ".fcode");
      const other = path.join(home, "custom");

      // Even before either exists on disk
      assert.isTrue(yield* isLiveDataHome(lokal, home));
      assert.isTrue(yield* isLiveDataHome(legacy, home));
      assert.isFalse(yield* isLiveDataHome(other, home));

      // After migration (~/.fcode -> ~/.lokal)
      yield* fs.makeDirectory(lokal);
      yield* fs.symlink(lokal, legacy);
      const alias = path.join(home, "alias-to-legacy");
      yield* fs.symlink(legacy, alias);

      assert.isTrue(yield* isLiveDataHome(lokal, home));
      assert.isTrue(yield* isLiveDataHome(legacy, home));
      assert.isTrue(yield* isLiveDataHome(alias, home));
      assert.isFalse(yield* isLiveDataHome(other, home));

      const homes = yield* resolveLiveDataHomes(home);
      assert.deepEqual(homes, [yield* fs.realPath(lokal)]);
    }),
  );
});
