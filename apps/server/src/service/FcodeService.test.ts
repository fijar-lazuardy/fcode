import * as NodeServices from "@effect/platform-node/NodeServices";
import { assert, it } from "@effect/vitest";
import * as HostProcess from "@t3tools/shared/HostProcess";
import * as Deferred from "effect/Deferred";
import * as Effect from "effect/Effect";
import * as Fiber from "effect/Fiber";
import * as FileSystem from "effect/FileSystem";
import * as Layer from "effect/Layer";
import * as Path from "effect/Path";
import * as Sink from "effect/Sink";
import * as Stream from "effect/Stream";
import { HttpClient, HttpClientResponse } from "effect/http";
import { ChildProcessSpawner } from "effect/process";
import * as TestClock from "effect/testing/TestClock";

import * as ProcessRunner from "../processRunner.ts";
import * as FcodeService from "./FcodeService.ts";
import { readUnitSettings, UNIT_TEMPLATE } from "./unitFile.ts";

interface World {
  readonly home: string;
  readonly unitPath: string;
  readonly calls: Array<string>;
  readonly asked: Array<string>;
  cgroup: string;
  userManager: boolean;
  dropIns: string;
  /** Hosts the fake server cannot listen on. */
  deadHosts: ReadonlyArray<string>;
  /** A version whose server never comes up. */
  deadVersion: string;
  /** The port a server given none picks. */
  readonly automaticPort: number;
  decline: boolean;
  tailscale: "missing" | "stopped" | "running";
  answer: string;
  /** Whether the server started last is one that died. */
  failed: boolean;
  readonly probedFailure: Deferred.Deferred<void>;
}

const descriptor = JSON.stringify({
  environmentId: "env",
  label: "test",
  platform: { os: "linux", arch: "x64" },
  serverVersion: "1.2.3",
  capabilities: { repositoryIdentity: true },
});

/** With `activate`, the CLI is version `new` as the install script unpacked it. */
const setup = Effect.fnUntraced(function* (unit?: string, activate?: { previous?: string }) {
  const fs = yield* FileSystem.FileSystem;
  const path = yield* Path.Path;
  const home = yield* fs.makeTempDirectoryScoped({ prefix: "fcode-service-" });
  const world: World = {
    home,
    unitPath: path.join(home, "config/systemd/user/fcode.service"),
    calls: [],
    asked: [],
    cgroup: "0::/user.slice/session.scope",
    userManager: true,
    dropIns: "",
    deadHosts: [],
    deadVersion: "",
    automaticPort: 3773,
    decline: false,
    tailscale: "missing",
    answer: "",
    failed: false,
    probedFailure: yield* Deferred.make<void>(),
  };
  yield* fs.makeDirectory(path.join(home, "config/systemd/user"), { recursive: true });
  yield* fs.makeDirectory(path.join(home, "bin"));
  yield* fs.writeFileString(path.join(home, "bin/tailscale"), "", { mode: 0o755 });
  yield* fs.writeFileString(path.join(home, "fcode.mjs"), "");
  if (unit !== undefined) yield* fs.writeFileString(world.unitPath, unit);

  const root = path.join(home, "root");
  const version = path.join(root, "versions/new");
  const link = path.join(home, ".local/bin/fcode");
  if (activate) {
    yield* fs.makeDirectory(version, { recursive: true });
    yield* fs.writeFileString(path.join(version, "fcode"), "");
    if (activate.previous !== undefined) {
      yield* fs.makeDirectory(path.join(root, "versions", activate.previous));
      yield* fs.symlink(`versions/${activate.previous}`, path.join(root, "current"));
      yield* fs.makeDirectory(path.dirname(link), { recursive: true });
      yield* fs.symlink(path.join(root, "current/fcode"), link);
    }
  }

  // What the fake systemd started last, as the real server would record it.
  const restart = Effect.gen(function* () {
    const settings = readUnitSettings(yield* fs.readFileString(world.unitPath), home);
    const statePath = path.join(home, ".fcode/userdata/server-runtime.json");
    yield* fs.makeDirectory(path.dirname(statePath), { recursive: true });
    yield* fs.remove(statePath, { force: true });
    const running = yield* fs
      .readLink(path.join(root, "current"))
      .pipe(Effect.orElseSucceed(() => ""));
    world.failed =
      world.deadHosts.includes(settings.host ?? "") || running === `versions/${world.deadVersion}`;
    if (world.failed) return;
    yield* fs.writeFileString(
      statePath,
      JSON.stringify({
        version: 1,
        pid: 42,
        port: settings.port === undefined ? world.automaticPort : Number(settings.port),
        origin: "",
        startedAt: "",
      }),
    );
  }).pipe(Effect.orDie);

  const runner = ProcessRunner.ProcessRunner.of({
    run: ({ command, args }) =>
      Effect.gen(function* () {
        const line = [command, ...args].join(" ");
        world.calls.push(line);
        let stdout = "";
        let code = 0;
        if (line.endsWith("show-environment")) code = world.userManager ? 0 : 1;
        else if (line.includes(" restart ")) yield* restart;
        else if (line.includes(" show fcode.service")) {
          if (world.failed) yield* Deferred.succeed(world.probedFailure, undefined);
          const state = world.failed ? "failed" : "active";
          stdout = `ActiveState=${state}\nMainPID=42\nDropInPaths=${world.dropIns}\n`;
        } else if (command === "loginctl") stdout = "yes\n";
        return {
          stdout,
          stderr: "",
          code: ChildProcessSpawner.ExitCode(code),
          timedOut: false,
          stdoutTruncated: false,
          stderrTruncated: false,
          stdoutInvalidUtf8: false,
          stderrInvalidUtf8: false,
        };
      }),
  });

  const spawner = ChildProcessSpawner.make(() => {
    const status = JSON.stringify({
      BackendState: world.tailscale === "running" ? "Running" : "Stopped",
      Self: { TailscaleIPs: ["100.101.102.103"] },
    });
    return Effect.succeed(
      ChildProcessSpawner.makeHandle({
        pid: ChildProcessSpawner.ProcessId(1),
        exitCode: Effect.succeed(ChildProcessSpawner.ExitCode(0)),
        isRunning: Effect.succeed(false),
        kill: () => Effect.void,
        unref: Effect.succeed(Effect.void),
        stdin: Sink.drain,
        stdout: Stream.make(new TextEncoder().encode(status)),
        stderr: Stream.empty,
        all: Stream.empty,
        getInputFd: () => Sink.drain,
        getOutputFd: () => Stream.empty,
      }),
    );
  });

  const fakeProc = FileSystem.FileSystem.of({
    ...fs,
    readFileString: (file, encoding) =>
      file.startsWith("/proc/")
        ? Effect.sync(() => world.cgroup)
        : fs.readFileString(file, encoding),
    exists: (file) =>
      file.endsWith("/bin/tailscale") && world.tailscale === "missing"
        ? Effect.succeed(false)
        : fs.exists(file),
    stat: (file) =>
      file.endsWith("/bin/tailscale") && world.tailscale === "missing"
        ? fs.stat(`${file}.missing`)
        : fs.stat(file),
  });

  // Fresh: the suite's memo map would otherwise reuse the first test's world.
  const context = yield* Layer.build(
    Layer.fresh(FcodeService.layer).pipe(
      Layer.provide(Layer.succeed(ProcessRunner.ProcessRunner, runner)),
      Layer.provide(Layer.succeed(ChildProcessSpawner.ChildProcessSpawner, spawner)),
      Layer.provide(Layer.succeed(FileSystem.FileSystem, fakeProc)),
      Layer.provide(
        Layer.succeed(
          HttpClient.HttpClient,
          HttpClient.make((request) =>
            Effect.succeed(
              HttpClientResponse.fromWeb(
                request,
                new Response(descriptor, { headers: { "content-type": "application/json" } }),
              ),
            ),
          ),
        ),
      ),
    ),
  ).pipe(
    Effect.provideService(HostProcess.Platform, "linux"),
    Effect.provideService(HostProcess.HomeDirectory, home),
    Effect.provideService(HostProcess.Environment, {
      XDG_CONFIG_HOME: path.join(home, "config"),
      XDG_RUNTIME_DIR: home,
      PATH: path.join(home, "bin"),
    }),
    Effect.provideService(
      HostProcess.ExecutablePath,
      activate ? path.join(version, "fcode") : "/usr/bin/node",
    ),
    Effect.provideService(HostProcess.Arguments, ["node", path.join(home, "fcode.mjs")]),
    Effect.provideService(HostProcess.IsExecutable, activate !== undefined),
  );

  const prompts: FcodeService.ServicePrompts = {
    text: (input) =>
      Effect.sync(() => {
        world.asked.push(input.message);
        return world.answer || input.value;
      }),
    confirm: () => Effect.sync(() => !world.decline),
  };
  const read = fs.readFileString(world.unitPath).pipe(Effect.orDie);
  return {
    world,
    prompts,
    service: yield* FcodeService.FcodeService.pipe(Effect.provide(context)),
    read,
    /** The version `current` names, what the link names, and what is unpacked. */
    installation: Effect.all({
      current: fs.readLink(path.join(root, "current")).pipe(Effect.orElseSucceed(() => null)),
      link: fs.readLink(link).pipe(Effect.orElseSucceed(() => null)),
      versions: fs.readDirectory(path.join(root, "versions")).pipe(Effect.orDie),
    }),
    root,
    settings: Effect.map(read, (text) => readUnitSettings(text, home)),
  };
});

const installed = UNIT_TEMPLATE.replace("--host 100.64.0.1", "--host 10.0.0.1");
const restarts = (world: World) => world.calls.filter((call) => call.includes(" restart ")).length;

it.layer(NodeServices.layer)("FcodeService", (it) => {
  it.effect("picks the host from the flag, the unit, Tailscale, then the person", () =>
    Effect.gen(function* () {
      const cases = [
        { flag: "10.9.9.9", tailscale: "running", answer: "", host: "10.9.9.9", asked: 0 },
        { flag: "localhost", tailscale: "running", answer: "", host: "127.0.0.1", asked: 0 },
        { unit: installed, tailscale: "running", answer: "", host: "10.0.0.1", asked: 0 },
        { tailscale: "running", answer: "", host: "100.101.102.103", asked: 0 },
        { tailscale: "stopped", answer: "", host: "127.0.0.1", asked: 1 },
        { tailscale: "missing", answer: "192.168.1.5", host: "192.168.1.5", asked: 1 },
        { tailscale: "missing", answer: "", host: "127.0.0.1", asked: 0, noTerminal: true },
      ] as const;
      for (const entry of cases) {
        const test = yield* setup("unit" in entry ? entry.unit : undefined);
        test.world.tailscale = entry.tailscale;
        test.world.answer = entry.answer;
        yield* test.service.install({
          host: "flag" in entry ? entry.flag : undefined,
          yes: true,
          prompts: "noTerminal" in entry ? undefined : test.prompts,
        });
        const settings = yield* test.settings;
        assert.equal(settings.host, entry.host);
        assert.equal(settings.port, "13780");
        assert.equal(test.world.asked.length, entry.asked, entry.host);
      }
    }),
  );

  it.effect("changes only the address, and nothing when it is unchanged", () =>
    Effect.gen(function* () {
      const test = yield* setup(installed);
      yield* test.service.set({ host: "10.0.0.1", port: "13780", yes: true });
      assert.equal(restarts(test.world), 0);
      yield* test.service.set({ port: "4000", yes: true });
      assert.equal(yield* test.read, installed.replace("--port 13780", "--port 4000"));
      assert.equal(restarts(test.world), 1);
    }),
  );

  it.effect("puts the old unit back when the server does not come up", () =>
    Effect.gen(function* () {
      const test = yield* setup(installed);
      test.world.deadHosts = ["10.0.0.2"];
      const running = yield* test.service
        .set({ host: "10.0.0.2", yes: true })
        .pipe(Effect.flip, Effect.forkChild);
      yield* Deferred.await(test.world.probedFailure);
      yield* TestClock.adjust("25 seconds");
      const error = yield* Fiber.join(running);
      assert.equal(error._tag, "ServiceNotHealthyError");
      assert.include(error.message, "journalctl --user -u fcode");
      assert.equal(yield* test.read, installed);
      assert.equal(restarts(test.world), 2);
    }),
  );

  it.effect("refuses when a drop-in replaces ExecStart", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const test = yield* setup(installed);
      const dropIn = `${test.world.home}/override.conf`;
      yield* fs.writeFileString(dropIn, "[Service]\nExecStart=\nExecStart=/x serve\n");
      test.world.dropIns = dropIn;
      const error = yield* test.service.set({ port: "4000", yes: true }).pipe(Effect.flip);
      assert.include(error.message, dropIn);
      assert.equal(yield* test.read, installed);
    }),
  );

  it.effect("hands the restart to a transient unit when run inside the service", () =>
    Effect.gen(function* () {
      const test = yield* setup(installed);
      test.world.cgroup = "0::/user.slice/app.slice/fcode.service";
      yield* test.service.set({ port: "4000", yes: true });
      const delegated = test.world.calls.find((call) => call.startsWith("systemd-run "))!;
      assert.include(delegated, `service set --port 4000 --yes`);
      assert.equal(restarts(test.world), 0);
      assert.equal(yield* test.read, installed);
    }),
  );

  it.effect("writes no unit without a systemd user manager", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const test = yield* setup();
      test.world.userManager = false;
      yield* test.service.install({ host: "127.0.0.1", yes: true });
      assert.isFalse(yield* fs.exists(test.world.unitPath));
    }),
  );

  const installedUnit = (root: string) =>
    installed.replace(/ExecStart=\S+ \S+ serve/, `ExecStart=${root}/current/fcode serve`);

  it.effect("goes back to the previous version when the new server does not come up", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      // A source build's unit, so the unit changes too.
      for (const fromSource of [false, true]) {
        const test = yield* setup(undefined, fromSource ? {} : { previous: "old" });
        const unit = fromSource ? installed : installedUnit(test.root);
        yield* fs.writeFileString(test.world.unitPath, unit);
        test.world.deadVersion = "new";
        const running = yield* test.service
          .install({ activate: true, yes: true })
          .pipe(Effect.flip, Effect.forkChild);
        yield* Deferred.await(test.world.probedFailure);
        yield* TestClock.adjust("65 seconds");
        assert.equal((yield* Fiber.join(running))._tag, "ServiceNotHealthyError");
        assert.equal(yield* test.read, unit);
        assert.deepEqual(yield* test.installation, {
          current: fromSource ? null : "versions/old",
          link: fromSource ? null : `${test.root}/current/fcode`,
          versions: fromSource ? [] : ["old"],
        });
        assert.equal(restarts(test.world), 2);
      }
    }),
  );

  it.effect("goes back when interrupted while waiting for the new server", () =>
    Effect.gen(function* () {
      const test = yield* setup(undefined, { previous: "old" });
      yield* (yield* FileSystem.FileSystem).writeFileString(
        test.world.unitPath,
        installedUnit(test.root),
      );
      test.world.deadVersion = "new";
      const running = yield* test.service
        .install({ activate: true, yes: true })
        .pipe(Effect.forkChild);
      yield* Deferred.await(test.world.probedFailure);
      yield* Fiber.interrupt(running);
      assert.equal((yield* test.installation).current, "versions/old");
      assert.equal(restarts(test.world), 2);
    }),
  );

  it.effect("switches nothing until the restart is confirmed and outside the service", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      for (const inside of [false, true]) {
        const test = yield* setup(undefined, { previous: "old" });
        yield* fs.writeFileString(test.world.unitPath, installedUnit(test.root));
        // The unit is running: ask, or hand over to a unit outside it.
        test.world.decline = !inside;
        if (inside) test.world.cgroup = "0::/user.slice/app.slice/fcode.service";
        const install = test.service.install({
          activate: true,
          yes: inside,
          prompts: test.prompts,
        });
        if (inside) {
          yield* install;
          const delegated = test.world.calls.find((call) => call.startsWith("systemd-run "))!;
          assert.include(
            delegated,
            "versions/new/fcode service install --host 10.0.0.1 --activate",
          );
        } else {
          assert.equal((yield* install.pipe(Effect.flip))._tag, "ServiceDeclinedError");
        }
        assert.equal((yield* test.installation).current, "versions/old");
        assert.equal(restarts(test.world), 0);
      }
    }),
  );

  it.effect("switches to the new version, and keeps it on a first install that fails", () =>
    Effect.gen(function* () {
      const updated = yield* setup(undefined, { previous: "old" });
      yield* updated.service.install({ activate: true, host: "10.0.0.1", yes: true });
      assert.deepEqual(yield* updated.installation, {
        current: "versions/new",
        link: `${updated.root}/current/fcode`,
        versions: ["new"],
      });

      const first = yield* setup(undefined, {});
      first.world.deadVersion = "new";
      const running = yield* first.service
        .install({ activate: true, host: "10.0.0.1", yes: true })
        .pipe(Effect.flip, Effect.forkChild);
      yield* Deferred.await(first.world.probedFailure);
      yield* TestClock.adjust("65 seconds");
      yield* Fiber.join(running);
      assert.equal((yield* first.installation).current, "versions/new");
    }),
  );

  it.effect("accepts the port the server picks when the unit names none", () =>
    Effect.gen(function* () {
      const portless = installed.replace(" --port 13780", "");
      const test = yield* setup(portless);
      const changed = yield* test.service
        .set({ host: "10.0.0.2", yes: true })
        .pipe(Effect.forkChild);
      yield* TestClock.adjust("25 seconds");
      yield* Fiber.join(changed);
      assert.equal(yield* test.read, portless.replace("10.0.0.1", "10.0.0.2"));
      assert.equal((yield* test.service.status).port, test.world.automaticPort);
      yield* test.service.install({ yes: true });
      assert.equal((yield* test.settings).port, undefined);
    }),
  );

  it.effect("refuses to change a unit that has no serve command", () =>
    Effect.gen(function* () {
      const wrapper = installed.replace(/ExecStart=.*/, "ExecStart=/opt/wrapper.sh --quiet");
      const test = yield* setup(wrapper);
      const error = yield* test.service.set({ port: "4000", yes: true }).pipe(Effect.flip);
      assert.equal(error._tag, "ServiceUnitRefusedError");
      assert.equal(yield* test.read, wrapper);
    }),
  );

  it.effect("removes the service only when it runs something in the directory", () =>
    Effect.gen(function* () {
      const fs = yield* FileSystem.FileSystem;
      const test = yield* setup(undefined, { previous: "old" });
      yield* fs.writeFileString(`${test.root}/current/fcode`, "");
      // The install directory and HOME reached through links, and a quoted %h.
      const alias = `${test.world.home}/alias`;
      yield* fs.symlink(test.world.home, alias);
      const ours = `[Service]\nExecStart="%h/root/current/fcode" serve\n`;
      for (const [unit, removed] of [
        [installed, false],
        [ours, true],
        [`[Service]\nExecStart=${alias}/root/current/fcode serve\n`, true],
      ] as const) {
        yield* fs.writeFileString(test.world.unitPath, unit);
        yield* test.service.uninstall({ onlyUnder: `${alias}/root/`, yes: true });
        assert.equal(yield* fs.exists(test.world.unitPath), !removed, unit);
      }
    }),
  );
});
