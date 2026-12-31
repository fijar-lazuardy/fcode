// @effect-diagnostics nodeBuiltinImport:off -- the user's name, id and network interfaces come from the host.
import * as NodeNet from "node:net";
import * as NodeOS from "node:os";

import { ExecutionEnvironmentDescriptor } from "@t3tools/contracts";
import { writeFileStringAtomically } from "@t3tools/shared/atomicWrite";
import { defaultDataHomeCandidates, resolveDefaultDataHome } from "@t3tools/shared/dataHome";
import * as HostProcess from "@t3tools/shared/HostProcess";
import { isPrivateNetworkHost, isWildcardHost } from "@t3tools/shared/hostClassification";
import { resolveCommandPath } from "@t3tools/shared/shell";
import { readTailscaleStatus } from "@t3tools/tailscale";
import * as Clock from "effect/Clock";
import * as Console from "effect/Console";
import * as Context from "effect/Context";
import * as Effect from "effect/Effect";
import * as FileSystem from "effect/FileSystem";
import * as Layer from "effect/Layer";
import * as Option from "effect/Option";
import * as Path from "effect/Path";
import * as Schedule from "effect/Schedule";
import * as Schema from "effect/Schema";
import { HttpClient, HttpClientResponse } from "effect/http";
import { ChildProcessSpawner } from "effect/process";

import * as ProcessRunner from "../processRunner.ts";
import { readPersistedServerRuntimeState } from "../serverRuntimeState.ts";
import {
  endsWithServiceRestart,
  hostProblem,
  isInServiceCgroup,
  localServiceUrl,
  parseAssignments,
  parsePort,
  readUnitSettings,
  rewriteUnit,
  serviceUrl,
  setsExecStart,
  UNIT_TEMPLATE,
  type UnitSettings,
} from "./unitFile.ts";

const SERVICE_UNIT = "lokal.service";
const LEGACY_SERVICE_UNIT = "fcode.service";
const DEFAULT_PORT = 13_780;
const LOOPBACK = "127.0.0.1";
const POLL_INTERVAL = "500 millis";
// `set` changes only the address. An install may also wait for an updated database to migrate.
const SET_HEALTH_TIMEOUT = "20 seconds";
const INSTALL_HEALTH_TIMEOUT = "60 seconds";
const PROBE_TIMEOUT = "2 seconds";

export class ServiceUnsupportedError extends Schema.TaggedError<ServiceUnsupportedError>()(
  "ServiceUnsupportedError",
  { platform: Schema.String },
) {
  override get message(): string {
    return `\`lokal service\` manages a systemd user service, so it works only on Linux, not ${this.platform}. Run \`lokal serve\` instead.`;
  }
}

export class ServiceNoUserManagerError extends Schema.TaggedError<ServiceNoUserManagerError>()(
  "ServiceNoUserManagerError",
  {},
) {
  override get message(): string {
    return "Could not reach the systemd user manager (`systemctl --user`). Run this from a login session of the user who owns the service.";
  }
}

export class ServiceNotInstalledError extends Schema.TaggedError<ServiceNotInstalledError>()(
  "ServiceNotInstalledError",
  {
    unitPath: Schema.String,
    legacyUnitPath: Schema.optional(Schema.String),
  },
) {
  override get message(): string {
    if (this.legacyUnitPath !== undefined) {
      return `Only the legacy ${LEGACY_SERVICE_UNIT} is installed (${this.legacyUnitPath}). Run \`lokal service install\` first to migrate to ${SERVICE_UNIT}.`;
    }
    return `There is no ${this.unitPath}. Run \`lokal service install\` first.`;
  }
}

export class ServiceUnitRefusedError extends Schema.TaggedError<ServiceUnitRefusedError>()(
  "ServiceUnitRefusedError",
  {
    path: Schema.String,
    problem: Schema.Literals(["drop-in", "masked", "no-serve"]),
    unit: Schema.optional(Schema.String),
  },
) {
  override get message(): string {
    const unitName = (this.unit ?? SERVICE_UNIT).replace(/\.service$/, "");
    return {
      "drop-in": `${this.path} overrides ExecStart, so a change to the unit would have no effect. Edit that file, or remove it.`,
      masked: `${this.path} is masked. Run \`systemctl --user unmask ${unitName}\` first.`,
      "no-serve": `ExecStart in ${this.path} has no \`serve\` command to rewrite. Edit it by hand.`,
    }[this.problem];
  }
}

export class ServiceLegacyDataConflictError extends Schema.TaggedError<ServiceLegacyDataConflictError>()(
  "ServiceLegacyDataConflictError",
  { legacyDir: Schema.String, lokalDir: Schema.String },
) {
  override get message(): string {
    return `Both ${this.legacyDir} and ${this.lokalDir} exist. Refusing to merge or overwrite them. Move or remove one of them, or pass --base-dir explicitly.`;
  }
}

export class ServiceInvalidValueError extends Schema.TaggedError<ServiceInvalidValueError>()(
  "ServiceInvalidValueError",
  { field: Schema.String, value: Schema.String, problem: Schema.String },
) {
  override get message(): string {
    return `Invalid ${this.field} "${this.value}": ${this.problem}.`;
  }
}

export class ServiceNeedsValuesError extends Schema.TaggedError<ServiceNeedsValuesError>()(
  "ServiceNeedsValuesError",
  {},
) {
  override get message(): string {
    return "Pass --host or --port: there is no terminal to ask on.";
  }
}

export class ServiceDeclinedError extends Schema.TaggedError<ServiceDeclinedError>()(
  "ServiceDeclinedError",
  {},
) {
  override get message(): string {
    return "Cancelled. Nothing was changed.";
  }
}

export class ServiceCommandError extends Schema.TaggedError<ServiceCommandError>()(
  "ServiceCommandError",
  { command: Schema.String, cause: Schema.optional(Schema.Defect()) },
) {
  override get message(): string {
    return `\`${this.command}\` failed.`;
  }
}

export class ServiceFileError extends Schema.TaggedError<ServiceFileError>()("ServiceFileError", {
  path: Schema.String,
  cause: Schema.Defect(),
}) {
  override get message(): string {
    return `Could not read or write ${this.path}.`;
  }
}

export class ServiceNotHealthyError extends Schema.TaggedError<ServiceNotHealthyError>()(
  "ServiceNotHealthyError",
  { address: Schema.String },
) {
  override get message(): string {
    return `The Lokal server did not come up at ${this.address}. See why with: journalctl --user -u lokal -n 50 --no-pager`;
  }
}

export type ServiceError =
  | ServiceUnsupportedError
  | ServiceNoUserManagerError
  | ServiceNotInstalledError
  | ServiceUnitRefusedError
  | ServiceLegacyDataConflictError
  | ServiceInvalidValueError
  | ServiceNeedsValuesError
  | ServiceDeclinedError
  | ServiceCommandError
  | ServiceFileError
  | ServiceNotHealthyError;

/** How to ask a person. Absent when there is no terminal, or for agents. */
export interface ServicePrompts {
  readonly text: (input: {
    readonly message: string;
    readonly value: string;
    readonly problem: (value: string) => string | undefined;
  }) => Effect.Effect<string, ServiceDeclinedError>;
  readonly confirm: (input: {
    readonly message: string;
    readonly initial: boolean;
  }) => Effect.Effect<boolean, ServiceDeclinedError>;
}

interface Interaction {
  readonly yes: boolean;
  readonly prompts?: ServicePrompts | undefined;
}

export interface ServiceAddressInput extends Interaction {
  readonly host?: string | undefined;
  readonly port?: string | undefined;
}

export interface ServiceInstallInput extends ServiceAddressInput {
  readonly node?: string | undefined;
  readonly baseDir?: string | undefined;
  /** Switch `current` to the version this executable is in, and back if it does not come up. */
  readonly activate?: boolean | undefined;
}

export interface ServiceUninstallInput extends Interaction {
  /** Leave the service alone unless it runs something in this directory. */
  readonly onlyUnder?: string | undefined;
}

export interface ServiceStatus {
  readonly installed: boolean;
  readonly unitPath: string;
  readonly state: string;
  readonly host: string | null;
  readonly port: number | null;
  readonly url: string | null;
  readonly program: string | null;
  /** The running server's version, or null when it does not answer. */
  readonly version: string | null;
}

export class LokalService extends Context.Service<
  LokalService,
  {
    readonly install: (input: ServiceInstallInput) => Effect.Effect<void, ServiceError>;
    readonly set: (input: ServiceAddressInput) => Effect.Effect<void, ServiceError>;
    readonly status: Effect.Effect<ServiceStatus, ServiceError>;
    readonly uninstall: (input: ServiceUninstallInput) => Effect.Effect<void, ServiceError>;
  }
>()("t3/service/LokalService") {}

interface Expected {
  readonly host: string | undefined;
  /** Undefined when the unit names none: the server then picks one and reports it. */
  readonly port: number | undefined;
  readonly baseDir: string;
}

interface MoveData {
  readonly from: string;
  readonly to: string;
  /** The data is already at `to`; only the link is missing. */
  readonly moved: boolean;
}

/** A version the install script unpacked, about to become the current one. */
interface Activation {
  readonly switchTo: Effect.Effect<void, ServiceFileError>;
  /** Undefined on a first install: there is nothing to go back to. */
  readonly goBack:
    | {
        readonly revert: Effect.Effect<void, ServiceFileError>;
        readonly discard: Effect.Effect<void>;
      }
    | undefined;
  readonly prune: Effect.Effect<void>;
}

const make = Effect.gen(function* () {
  const fs = yield* FileSystem.FileSystem;
  const path = yield* Path.Path;
  const runner = yield* ProcessRunner.ProcessRunner;
  const http = yield* HttpClient.HttpClient;
  const spawner = yield* ChildProcessSpawner.ChildProcessSpawner;
  const platform = yield* HostProcess.Platform;
  const env = yield* HostProcess.Environment;
  const home = yield* HostProcess.HomeDirectory;
  const executablePath = yield* HostProcess.ExecutablePath;
  const argv = yield* HostProcess.Arguments;
  const isExecutable = yield* HostProcess.IsExecutable;

  const configHome = env.XDG_CONFIG_HOME || path.join(home, ".config");
  const unitPath = path.join(configHome, "systemd/user", SERVICE_UNIT);
  const legacyUnitPath = path.join(configHome, "systemd/user", LEGACY_SERVICE_UNIT);
  const backupPath = `${unitPath}.bak`;

  const requireLinux = Effect.suspend(() =>
    platform === "linux"
      ? Effect.void
      : Effect.fail(new ServiceUnsupportedError({ platform: String(platform) })),
  );

  // `su`, cron and some SSH setups drop XDG_RUNTIME_DIR, which `systemctl --user` needs.
  const runtimeDir = `/run/user/${NodeOS.userInfo().uid}`;
  const commandEnv =
    env.XDG_RUNTIME_DIR || !(yield* fs.exists(runtimeDir).pipe(Effect.orElseSucceed(() => false)))
      ? env
      : { ...env, XDG_RUNTIME_DIR: runtimeDir };

  const run = (command: string, args: ReadonlyArray<string>) =>
    runner
      .run({ command, args, env: commandEnv, timeout: "90 seconds" })
      .pipe(
        Effect.mapError(
          (cause) => new ServiceCommandError({ command: [command, ...args].join(" "), cause }),
        ),
      );

  const checked = Effect.fnUntraced(function* (command: string, args: ReadonlyArray<string>) {
    const result = yield* run(command, args);
    if (result.code !== 0) {
      yield* Console.error(result.stderr.trim());
      return yield* new ServiceCommandError({ command: [command, ...args].join(" ") });
    }
    return result.stdout;
  });

  const systemctl = (...args: ReadonlyArray<string>) => checked("systemctl", ["--user", ...args]);

  const hasUserManager = run("systemctl", ["--user", "show-environment"]).pipe(
    Effect.map((result) => result.code === 0),
    Effect.orElseSucceed(() => false),
  );

  const unitProperties = Effect.fn("LokalService.unitProperties")(function* (
    unit: string = SERVICE_UNIT,
  ) {
    const output = yield* systemctl(
      "show",
      unit,
      "--property=ActiveState,SubState,MainPID,DropInPaths,Environment",
    );
    return new Map(
      output.split("\n").flatMap((line) => {
        const split = line.indexOf("=");
        return split > 0 ? [[line.slice(0, split), line.slice(split + 1).trim()] as const] : [];
      }),
    );
  });

  const isRunning = (properties: ReadonlyMap<string, string>) =>
    ["active", "activating", "reloading", "deactivating"].includes(
      properties.get("ActiveState") ?? "",
    );

  const isUnitEnabled = (unit: string) =>
    run("systemctl", ["--user", "is-enabled", unit]).pipe(
      Effect.map((result) => result.code === 0 && result.stdout.trim() === "enabled"),
      Effect.orElseSucceed(() => false),
    );

  const fileError = (filePath: string) => (cause: unknown) =>
    new ServiceFileError({ path: filePath, cause });

  const readUnitAt = Effect.fn("LokalService.readUnitAt")(function* (
    targetPath: string,
    unit: string,
  ) {
    if (!(yield* fs.exists(targetPath).pipe(Effect.mapError(fileError(targetPath))))) {
      return undefined;
    }
    if (
      (yield* fs.realPath(targetPath).pipe(Effect.mapError(fileError(targetPath)))) === "/dev/null"
    ) {
      return yield* new ServiceUnitRefusedError({ path: targetPath, problem: "masked", unit });
    }
    return yield* fs.readFileString(targetPath).pipe(Effect.mapError(fileError(targetPath)));
  });

  const readUnit = () => readUnitAt(unitPath, SERVICE_UNIT);
  const readLegacyUnit = () => readUnitAt(legacyUnitPath, LEGACY_SERVICE_UNIT);

  const writeUnit = (filePath: string, contents: string) =>
    writeFileStringAtomically({ filePath, contents }).pipe(
      Effect.provideService(FileSystem.FileSystem, fs),
      Effect.provideService(Path.Path, path),
      Effect.mapError(fileError(filePath)),
    );

  const realPath = (file: string) => fs.realPath(file).pipe(Effect.orElseSucceed(() => file));
  const isSymlink = (file: string) =>
    fs.readLink(file).pipe(
      Effect.as(true),
      Effect.orElseSucceed(() => false),
    );

  /** What `systemctl daemon-reload` will run beyond the unit file itself. */
  const loadedUnit = Effect.fn("LokalService.loadedUnit")(function* (unit: string = SERVICE_UNIT) {
    yield* systemctl("daemon-reload");
    const properties = yield* unitProperties(unit);
    for (const dropIn of (properties.get("DropInPaths") ?? "").split(" ").filter(Boolean)) {
      const text = yield* fs.readFileString(dropIn).pipe(Effect.mapError(fileError(dropIn)));
      if (setsExecStart(text)) {
        return yield* new ServiceUnitRefusedError({ path: dropIn, problem: "drop-in", unit });
      }
    }
    return properties;
  });

  /** The address the unit's server listens on now; flags win over the environment. */
  const currentAddress = (
    settings: UnitSettings,
    properties: ReadonlyMap<string, string> | undefined,
    fallbackBaseDir: string,
  ) => {
    const environment = new Map([
      ...settings.environment,
      ...parseAssignments(properties?.get("Environment") ?? ""),
    ]);
    const port = settings.port ?? environment.get("T3CODE_PORT");
    return {
      host: settings.host ?? environment.get("T3CODE_HOST"),
      port: port === undefined ? undefined : parsePort(port),
      baseDir: settings.baseDir ?? environment.get("T3CODE_HOME") ?? fallbackBaseDir,
    };
  };

  const requireHost = (value: string) => {
    const bare = value.replace(/^\[(.*)\]$/, "$1");
    // The server and the health check can resolve `localhost` to different addresses.
    const host = bare.toLowerCase() === "localhost" ? LOOPBACK : bare;
    const problem = hostProblem(host);
    return problem === undefined
      ? Effect.succeed(host)
      : Effect.fail(new ServiceInvalidValueError({ field: "host", value, problem }));
  };

  const requirePort = (value: string) => {
    const port = parsePort(value);
    return port === undefined
      ? Effect.fail(
          new ServiceInvalidValueError({
            field: "port",
            value,
            problem: "it must be a number from 1 to 65535",
          }),
        )
      : Effect.succeed(port);
  };

  const warnAboutHost = Effect.fn("LokalService.warnAboutHost")(function* (host: string) {
    if (isWildcardHost(host)) {
      yield* Console.log(
        `Warning: ${host} listens on every network interface. Traffic is plain HTTP, so anyone who can reach this machine can read it.`,
      );
      return;
    }
    if (!isPrivateNetworkHost(host)) {
      yield* Console.log(
        `Warning: ${host} does not look like a private address. Traffic is plain HTTP and can be read on the way.`,
      );
    }
    const local = Object.values(NodeOS.networkInterfaces())
      .flatMap((addresses) => addresses ?? [])
      .map((address) => address.address);
    if (NodeNet.isIP(host) !== 0 && !local.includes(host) && !host.startsWith("127.")) {
      yield* Console.log(
        `Warning: ${host} is not an address of this machine right now; the server cannot start until it is.`,
      );
    }
  });

  const tailscaleHost = Effect.fn("LokalService.tailscaleHost")(function* () {
    const installed = yield* resolveCommandPath("tailscale", { env }).pipe(
      Effect.provideService(FileSystem.FileSystem, fs),
      Effect.provideService(Path.Path, path),
      Effect.provideService(HostProcess.Platform, platform),
    );
    if (installed === null) return { address: undefined, problem: "Tailscale is not installed." };
    const status = yield* readTailscaleStatus.pipe(
      Effect.provideService(ChildProcessSpawner.ChildProcessSpawner, spawner),
      Effect.provideService(HostProcess.Platform, platform),
      Effect.option,
    );
    const address = Option.getOrUndefined(status)?.running
      ? Option.getOrUndefined(status)?.tailnetIpv4Addresses[0]
      : undefined;
    return { address, problem: "Tailscale is installed but not connected." };
  });

  const chooseHost = Effect.fn("LokalService.chooseHost")(function* (
    explicit: string | undefined,
    existing: string | undefined,
    prompts: ServicePrompts | undefined,
  ) {
    const given = explicit ?? existing;
    if (given !== undefined) return yield* requireHost(given);
    const tailscale = yield* tailscaleHost();
    if (tailscale.address !== undefined) {
      yield* Console.log(`Using this machine's Tailscale IP, ${tailscale.address}.`);
      return tailscale.address;
    }
    yield* Console.log(tailscale.problem);
    if (prompts === undefined) {
      yield* Console.log(
        `There is no terminal to ask on, so Lokal listens on ${LOOPBACK} (this machine only). Change it with \`lokal service set --host <ip>\`.`,
      );
      return LOOPBACK;
    }
    const answer = yield* prompts.text({
      message: `Host to listen on (Enter for ${LOOPBACK}, this machine only)`,
      value: LOOPBACK,
      problem: (value) => hostProblem(value.replace(/^\[(.*)\]$/, "$1")),
    });
    return yield* requireHost(answer || LOOPBACK);
  });

  const descriptorAt = (baseUrl: string) =>
    http
      .get(`${baseUrl}/.well-known/t3/environment`)
      .pipe(
        Effect.flatMap(HttpClientResponse.filterStatusOk),
        Effect.flatMap(HttpClientResponse.schemaBodyJson(ExecutionEnvironmentDescriptor)),
        Effect.timeout(PROBE_TIMEOUT),
        Effect.option,
      );

  const cgroupOf = (pid: number | "self") =>
    fs.readFileString(`/proc/${pid}/cgroup`).pipe(Effect.orElseSucceed(() => ""));

  /** The port the unit's own server says it listens on, while the unit is active. */
  const reportedPort = Effect.fn("LokalService.reportedPort")(function* (
    baseDir: string,
    properties: ReadonlyMap<string, string>,
  ) {
    if (properties.get("ActiveState") !== "active") return undefined;
    const statePath = path.join(baseDir, "userdata/server-runtime.json");
    const state = yield* readPersistedServerRuntimeState(statePath).pipe(
      Effect.provideService(FileSystem.FileSystem, fs),
      Effect.orElseSucceed(() => Option.none()),
    );
    if (Option.isNone(state)) return undefined;
    const { pid, port } = state.value;
    const own =
      String(pid) === properties.get("MainPID") || isInServiceCgroup(yield* cgroupOf(pid));
    return own ? port : undefined;
  });

  /** The port the unit's own server answers on: not merely something on that port. */
  const healthyPort = Effect.fn("LokalService.healthyPort")(function* (expected: Expected) {
    const port = yield* reportedPort(expected.baseDir, yield* unitProperties());
    if (port === undefined || (expected.port !== undefined && port !== expected.port)) {
      return undefined;
    }
    const answer = yield* descriptorAt(localServiceUrl(expected.host, port));
    return Option.isSome(answer) ? port : undefined;
  });

  const waitUntilHealthy = (
    expected: Expected,
    timeout: typeof SET_HEALTH_TIMEOUT | typeof INSTALL_HEALTH_TIMEOUT,
  ) =>
    healthyPort(expected).pipe(
      Effect.repeat({
        until: (answered) => answered !== undefined,
        schedule: Schedule.spaced(POLL_INTERVAL),
      }),
      Effect.timeoutOption(timeout),
      Effect.map(Option.getOrUndefined),
    );

  const restart = Effect.fn("LokalService.restart")(function* (unit: string = SERVICE_UNIT) {
    yield* systemctl("daemon-reload");
    // A unit that failed repeatedly refuses to start until its failure count is cleared.
    yield* run("systemctl", ["--user", "reset-failed", unit]);
    yield* systemctl("restart", unit);
  });

  /**
   * Writes the unit and restarts into it. If that fails or is interrupted, the previous unit
   * and version come back. Returns the port the server answers on.
   */
  const apply = Effect.fn("LokalService.apply")(function* (input: {
    readonly previous: string | undefined;
    readonly next: string;
    readonly expected: Expected;
    readonly enable: boolean;
    readonly timeout: typeof SET_HEALTH_TIMEOUT | typeof INSTALL_HEALTH_TIMEOUT;
    readonly activation?: Activation | undefined;
  }) {
    const { previous, next, expected, activation } = input;
    const changed = next !== previous;
    const goBack = activation?.goBack;
    const putBack = Effect.gen(function* () {
      const unit = changed && previous !== undefined;
      if (unit) {
        yield* writeUnit(unitPath, previous);
        yield* fs.remove(backupPath, { force: true }).pipe(Effect.ignore);
      }
      if (goBack) yield* goBack.revert;
      if (!unit && !goBack) return;
      yield* restart();
      if (!goBack) {
        yield* Console.error("The previous unit is restored and the service restarted.");
        return;
      }
      // Last: this process runs from the version it removes.
      yield* goBack.discard;
      yield* Console.error(
        `The previous version is restored and the service restarted. The new one may already have updated the data in ${expected.baseDir}.`,
      );
    }).pipe(
      Effect.catch((error) =>
        Console.error(`Could not restore the previous setup: ${error.message}`),
      ),
    );

    return yield* Effect.gen(function* () {
      if (changed) {
        if (previous !== undefined) yield* writeUnit(backupPath, previous);
        yield* writeUnit(unitPath, next);
      }
      if (activation) yield* activation.switchTo;
      const port = yield* Effect.gen(function* () {
        yield* systemctl("daemon-reload");
        if (input.enable) yield* systemctl("enable", SERVICE_UNIT);
        yield* restart();
        return yield* waitUntilHealthy(expected, input.timeout);
      }).pipe(
        Effect.catchTags({
          ServiceCommandError: (error) => Console.error(error.message).pipe(Effect.as(undefined)),
        }),
      );
      if (port === undefined) {
        return yield* new ServiceNotHealthyError({
          address: localOrSet(expected.host, expected.port),
        });
      }
      yield* fs.remove(backupPath, { force: true }).pipe(Effect.ignore);
      if (activation) yield* activation.prune;
      return port;
    }).pipe(Effect.onError(() => putBack));
  });

  /**
   * Takes over from a legacy fcode.service: stops and disables it, optionally moves ~/.fcode to
   * ~/.lokal leaving a symlink behind, writes and starts lokal.service, and waits for health.
   * On any failure or interruption, reverses every completed step and restarts fcode.service.
   * Deletes the legacy unit file only after lokal.service is healthy.
   */
  const takeover = Effect.fn("LokalService.takeover")(function* (input: {
    readonly next: string;
    readonly expected: Expected;
    readonly legacyRunning: boolean;
    readonly moveData: MoveData | undefined;
    readonly activation?: Activation | undefined;
  }) {
    const { next, expected, legacyRunning, moveData, activation } = input;
    const goBack = activation?.goBack;
    const wasLegacyEnabled = yield* isUnitEnabled(LEGACY_SERVICE_UNIT);

    let stoppedLegacy = false;
    let disabledLegacy = false;
    let movedData = false;
    let createdSymlink = false;
    let wroteNewUnit = false;
    let enabledNewUnit = false;
    let startedNewUnit = false;
    let switchedActivation = false;

    const rollback = Effect.gen(function* () {
      const notes: Array<string> = [];
      const bestEffort = <A, E>(label: string, effect: Effect.Effect<A, E>) =>
        effect.pipe(
          Effect.catch((error) => {
            notes.push(`${label}: ${error instanceof Error ? error.message : String(error)}`);
            return Effect.void;
          }),
        );

      if (startedNewUnit) {
        yield* bestEffort(`stop ${SERVICE_UNIT}`, systemctl("stop", SERVICE_UNIT));
      }
      if (enabledNewUnit) {
        yield* bestEffort(
          `disable ${SERVICE_UNIT}`,
          run("systemctl", ["--user", "disable", SERVICE_UNIT]),
        );
      }
      if (wroteNewUnit) {
        yield* bestEffort(`remove ${unitPath}`, fs.remove(unitPath, { force: true }));
      }
      if (switchedActivation && goBack) {
        yield* bestEffort("restore previous binary links", goBack.revert);
      }
      if (createdSymlink && moveData !== undefined) {
        yield* bestEffort(
          `remove symlink ${moveData.from}`,
          fs.remove(moveData.from, { force: true }),
        );
      }
      if (movedData && moveData !== undefined) {
        yield* bestEffort(
          `move ${moveData.to} back to ${moveData.from}`,
          fs.rename(moveData.to, moveData.from),
        );
      }
      if (disabledLegacy && wasLegacyEnabled) {
        yield* bestEffort(
          `enable ${LEGACY_SERVICE_UNIT}`,
          systemctl("enable", LEGACY_SERVICE_UNIT),
        );
      }
      yield* bestEffort("daemon-reload", run("systemctl", ["--user", "daemon-reload"]));
      if (stoppedLegacy) {
        yield* bestEffort(
          `reset-failed ${LEGACY_SERVICE_UNIT}`,
          run("systemctl", ["--user", "reset-failed", LEGACY_SERVICE_UNIT]),
        );
        yield* bestEffort(`start ${LEGACY_SERVICE_UNIT}`, systemctl("start", LEGACY_SERVICE_UNIT));
      }
      // Last: this process may run from the version directory being removed.
      if (switchedActivation && goBack) {
        yield* goBack.discard;
      }
      if (notes.length > 0) {
        yield* Console.error(
          `Rollback of ${LEGACY_SERVICE_UNIT} -> ${SERVICE_UNIT} hit errors:\n  ${notes.join("\n  ")}`,
        );
      } else {
        yield* Console.error(
          `Migration failed; restored ${LEGACY_SERVICE_UNIT}${movedData ? ` and moved data back to ${moveData!.from}` : ""}.`,
        );
      }
    });

    // Marked before each step, since one that fails or is interrupted may still have taken effect.
    const answered = yield* Effect.gen(function* () {
      if (legacyRunning) {
        stoppedLegacy = true;
        yield* systemctl("stop", LEGACY_SERVICE_UNIT);
      }
      if (wasLegacyEnabled) {
        disabledLegacy = true;
        yield* systemctl("disable", LEGACY_SERVICE_UNIT);
      }
      if (moveData !== undefined) {
        // Uninterruptible: the rollback must know for certain where the data is.
        yield* Effect.gen(function* () {
          if (!moveData.moved) {
            yield* fs
              .rename(moveData.from, moveData.to)
              .pipe(Effect.mapError(fileError(moveData.to)));
          }
          movedData = true;
          yield* fs
            .symlink(moveData.to, moveData.from)
            .pipe(Effect.mapError(fileError(moveData.from)));
          createdSymlink = true;
        }).pipe(Effect.uninterruptible);
      }
      wroteNewUnit = true;
      yield* writeUnit(unitPath, next);
      if (activation) {
        switchedActivation = true;
        yield* activation.switchTo;
      }
      const port = yield* Effect.gen(function* () {
        yield* systemctl("daemon-reload");
        enabledNewUnit = true;
        yield* systemctl("enable", SERVICE_UNIT);
        yield* run("systemctl", ["--user", "reset-failed", SERVICE_UNIT]);
        startedNewUnit = true;
        yield* systemctl("restart", SERVICE_UNIT);
        return yield* waitUntilHealthy(expected, INSTALL_HEALTH_TIMEOUT);
      }).pipe(
        Effect.catchTags({
          ServiceCommandError: (error) => Console.error(error.message).pipe(Effect.as(undefined)),
        }),
      );
      if (port === undefined) {
        return yield* new ServiceNotHealthyError({
          address: localOrSet(expected.host, expected.port),
        });
      }
      return port;
    }).pipe(Effect.onError(() => rollback));

    // The new server answers, so a cleanup step that fails must not bring the old one back.
    yield* fs.remove(backupPath, { force: true }).pipe(Effect.ignore);
    yield* fs.remove(legacyUnitPath, { force: true }).pipe(
      Effect.andThen(systemctl("daemon-reload")),
      // The old server exits non-zero when stopped, which would leave a deleted unit listed as failed.
      Effect.andThen(run("systemctl", ["--user", "reset-failed", LEGACY_SERVICE_UNIT])),
      Effect.catch(() =>
        Console.error(
          `Lokal is running, but ${legacyUnitPath} was not cleaned up. It is disabled; you can delete it.`,
        ),
      ),
    );
    if (activation) yield* activation.prune;
    return answered;
  });

  /** What switches `current` and the `lokal` (plus temporary `fcode` alias) links to this executable. */
  const prepareActivation = Effect.fn("LokalService.prepareActivation")(function* (
    hasPreviousUnit: boolean,
  ) {
    const versionDir = path.dirname(executablePath);
    const versions = path.dirname(versionDir);
    if (!isExecutable || path.basename(versions) !== "versions") {
      return yield* new ServiceInvalidValueError({
        field: "path",
        value: executablePath,
        problem: "--activate is for a version the install script unpacked",
      });
    }
    const root = path.dirname(versions);
    const current = path.join(root, "current");
    const target = path.join(current, path.basename(executablePath));
    const link = path.join(home, ".local/bin/lokal");
    // Temporary alias so existing scripts/commands using `fcode` keep working.
    const legacyLink = path.join(home, ".local/bin/fcode");
    const readLink = (file: string) => fs.readLink(file).pipe(Effect.option);
    const previousVersion = yield* readLink(current);
    const previousLink = yield* readLink(link);
    const previousLegacyLink = yield* readLink(legacyLink);
    const ownFile =
      Option.isNone(previousLink) &&
      (yield* fs.exists(link).pipe(Effect.mapError(fileError(link))));
    const ownLegacyFile =
      Option.isNone(previousLegacyLink) &&
      (yield* fs.exists(legacyLink).pipe(Effect.mapError(fileError(legacyLink))));

    // Renamed into place, so there is no moment without the link.
    const point = Effect.fn("LokalService.point")(
      function* (file: string, to: Option.Option<string>) {
        if (Option.isNone(to)) return yield* fs.remove(file, { force: true });
        const staged = `${file}.new`;
        yield* fs.remove(staged, { force: true });
        yield* fs.symlink(to.value, staged);
        yield* fs.rename(staged, file);
      },
      (effect, file) => Effect.mapError(effect, fileError(file)),
    );

    const switchTo = Effect.gen(function* () {
      yield* point(current, Option.some(path.relative(root, versionDir)));
      yield* fs
        .makeDirectory(path.dirname(link), { recursive: true })
        .pipe(Effect.mapError(fileError(link)));
      if (ownFile) {
        yield* Console.log(
          `Note: ${link} is a file of its own, so it is left alone. Lokal is at ${target}.`,
        );
      } else {
        if (Option.isSome(previousLink) && (yield* realPath(link)) !== (yield* realPath(target))) {
          yield* Console.log(`Replacing the link ${link}, which pointed to ${previousLink.value}`);
        }
        yield* point(link, Option.some(target));
      }
      if (!ownLegacyFile) {
        yield* point(legacyLink, Option.some(target));
      }
    });

    const remove = (directory: string) =>
      fs.remove(directory, { recursive: true, force: true }).pipe(Effect.ignore);

    return {
      switchTo,
      goBack:
        Option.isNone(previousVersion) && !hasPreviousUnit
          ? undefined
          : {
              revert: Effect.gen(function* () {
                yield* point(current, previousVersion);
                if (!ownFile) yield* point(link, previousLink);
                if (!ownLegacyFile) yield* point(legacyLink, previousLegacyLink);
              }),
              discard: remove(versionDir),
            },
      prune: fs.readDirectory(versions).pipe(
        Effect.orElseSucceed((): Array<string> => []),
        Effect.flatMap((names) =>
          Effect.forEach(
            names.filter((name) => name !== path.basename(versionDir)),
            (name) => remove(path.join(versions, name)),
          ),
        ),
        Effect.asVoid,
      ),
    } satisfies Activation;
  });

  const selfProgram = Effect.fn("LokalService.selfProgram")(function* () {
    return isExecutable ? [executablePath] : [executablePath, yield* realPath(argv[1] ?? "")];
  });

  /** The paths a unit should run: they must survive an update. */
  const installProgram = Effect.fn("LokalService.installProgram")(function* (
    node: string | undefined,
    activate: boolean,
  ) {
    if (!isExecutable) return [node ?? executablePath, yield* realPath(argv[1] ?? "")];
    const versions = path.dirname(path.dirname(executablePath));
    if (path.basename(versions) !== "versions") return [executablePath];
    const current = path.join(path.dirname(versions), "current", path.basename(executablePath));
    return activate || (yield* realPath(current)) === executablePath ? [current] : [executablePath];
  });

  /** Keeps the unit's own spelling (`%h`, node flags) when it already runs this installation. */
  const programChange = Effect.fn("LokalService.programChange")(function* (
    existing: ReadonlyArray<string>,
    node: string | undefined,
    activate: boolean,
  ) {
    const wanted = yield* installProgram(node, activate);
    if (isExecutable) {
      return existing.length === 1 && existing[0] === wanted[0] ? undefined : wanted;
    }
    const sameEntry = existing.length >= 2 && (yield* realPath(existing.at(-1)!)) === wanted[1];
    const sameNode =
      node === undefined ||
      (existing.length >= 2 && (yield* realPath(existing[0]!)) === (yield* realPath(node)));
    return sameEntry && sameNode ? undefined : wanted;
  });

  /** Restarting from inside the service would kill this process before it could check the result. */
  const restartKillsCaller = cgroupOf("self").pipe(Effect.map(endsWithServiceRestart));

  const runOutsideService = Effect.fn("LokalService.runOutsideService")(function* (
    args: ReadonlyArray<string>,
  ) {
    const unit = `lokal-service-apply-${yield* Clock.currentTimeMillis}`;
    const passed = ["HOME", "PATH", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR"].flatMap((name) =>
      commandEnv[name] ? [`--setenv=${name}=${commandEnv[name]}`] : [],
    );
    yield* checked("systemd-run", [
      "--user",
      "--collect",
      "--quiet",
      `--unit=${unit}`,
      // Gives this command time to report back before the restart ends its caller.
      "--on-active=3s",
      "--timer-property=AccuracySec=100ms",
      ...passed,
      "--",
      ...(yield* selfProgram()),
      "service",
      ...args,
      "--yes",
    ]);
    yield* Console.log(
      [
        `This command runs inside the Lokal service, so ${unit} finishes the job in a few seconds.`,
        `See the result with: journalctl --user -u ${unit}`,
      ].join("\n"),
    );
  });

  const confirm = Effect.fn("LokalService.confirm")(function* (
    input: Interaction,
    message: string,
    initial: boolean,
  ) {
    if (input.yes || input.prompts === undefined) return;
    if (!(yield* input.prompts.confirm({ message, initial }))) {
      return yield* new ServiceDeclinedError();
    }
  });

  const announceRestart = Effect.fn("LokalService.announceRestart")(function* (
    previousUrl: string | undefined,
    nextUrl: string | undefined,
  ) {
    yield* Console.log("Restarting Lokal stops the agents that are running.");
    if (previousUrl === undefined || nextUrl === undefined || previousUrl === nextUrl) return;
    yield* Console.log(
      `Paired devices still use ${previousUrl}. On mobile, change the address in the environment's settings; elsewhere, run \`lokal pair\` and pair again.`,
    );
  });

  const enableLinger = Effect.fn("LokalService.enableLinger")(function* () {
    const user = NodeOS.userInfo().username;
    const shown = yield* run("loginctl", ["show-user", user, "--property=Linger", "--value"]).pipe(
      Effect.option,
    );
    if (Option.isSome(shown) && shown.value.stdout.trim() === "yes") return;
    yield* Console.log("Enabling linger so Lokal runs after logout and at boot.");
    yield* checked("loginctl", ["enable-linger", user]).pipe(
      Effect.catchTags({
        ServiceCommandError: () =>
          Console.log(
            `Warning: Lokal stops when you log out. Run: sudo loginctl enable-linger ${user}`,
          ),
      }),
    );
  });

  const decideLegacyDataMove = Effect.fn("LokalService.decideLegacyDataMove")(function* (
    configuredBaseDir: string | undefined,
    sourceBaseDir: string,
  ) {
    const { lokal: lokalHome, legacy: legacyHome } = defaultDataHomeCandidates(home, path);
    if (configuredBaseDir !== undefined) {
      return { moveData: undefined, nextBaseDir: configuredBaseDir };
    }
    if (path.resolve(sourceBaseDir) !== path.resolve(legacyHome)) {
      return { moveData: undefined, nextBaseDir: sourceBaseDir };
    }

    const exists = (file: string) => fs.exists(file).pipe(Effect.orElseSucceed(() => false));
    const [legacyExists, legacyIsLink, lokalExists, lokalIsLink] = yield* Effect.all([
      exists(legacyHome),
      isSymlink(legacyHome),
      exists(lokalHome),
      isSymlink(lokalHome),
    ]);

    if (legacyIsLink) {
      if ((yield* realPath(legacyHome)) === (yield* realPath(lokalHome))) {
        return { moveData: undefined, nextBaseDir: lokalHome };
      }
      if (lokalExists || lokalIsLink) {
        return yield* new ServiceLegacyDataConflictError({
          legacyDir: legacyHome,
          lokalDir: lokalHome,
        });
      }
      return { moveData: undefined, nextBaseDir: sourceBaseDir };
    }

    if (legacyExists) {
      if (lokalExists || lokalIsLink) {
        return yield* new ServiceLegacyDataConflictError({
          legacyDir: legacyHome,
          lokalDir: lokalHome,
        });
      }
      return {
        moveData: { from: legacyHome, to: lokalHome, moved: false },
        nextBaseDir: lokalHome,
      };
    }

    // An earlier takeover was killed after moving the data, before it left the link behind.
    if (lokalExists) {
      return { moveData: { from: legacyHome, to: lokalHome, moved: true }, nextBaseDir: lokalHome };
    }

    return { moveData: undefined, nextBaseDir: lokalHome };
  });

  const defaultDataHome = () =>
    resolveDefaultDataHome(home).pipe(
      Effect.provideService(FileSystem.FileSystem, fs),
      Effect.provideService(Path.Path, path),
    );

  const install = Effect.fn("LokalService.install")(function* (input: ServiceInstallInput) {
    yield* requireLinux;
    const previous = yield* readUnit();
    const legacy = previous === undefined ? yield* readLegacyUnit() : undefined;
    const takingOver = previous === undefined && legacy !== undefined;
    const managed = yield* hasUserManager;
    if (!managed && (previous !== undefined || legacy !== undefined)) {
      return yield* new ServiceNoUserManagerError();
    }

    const sourceUnit = previous ?? legacy;
    const sourceUnitName = takingOver ? LEGACY_SERVICE_UNIT : SERVICE_UNIT;
    const sourceUnitPath = takingOver ? legacyUnitPath : unitPath;
    const properties = managed ? yield* loadedUnit(sourceUnitName) : undefined;
    const fallbackBaseDir = takingOver
      ? defaultDataHomeCandidates(home, path).legacy
      : yield* defaultDataHome();
    const settings = sourceUnit === undefined ? undefined : readUnitSettings(sourceUnit, home);
    const current = settings && currentAddress(settings, properties, fallbackBaseDir);
    const host = yield* chooseHost(input.host, current?.host, input.prompts);
    const requestedPort = input.port === undefined ? undefined : yield* requirePort(input.port);
    // An existing unit that names no port keeps naming none.
    const port =
      requestedPort ?? (sourceUnit === undefined ? DEFAULT_PORT : (current?.port ?? undefined));
    const baseDir = input.baseDir === undefined ? undefined : path.resolve(input.baseDir);
    const activate = input.activate === true;
    const program = yield* installProgram(input.node, activate);
    for (const word of [...program, baseDir ?? ""]) {
      if (/[$\n]/.test(word)) {
        return yield* new ServiceInvalidValueError({
          field: "path",
          value: word,
          problem: "a systemd command line cannot hold $ or a newline",
        });
      }
    }
    yield* warnAboutHost(host);

    const migration = takingOver
      ? yield* decideLegacyDataMove(baseDir, current!.baseDir)
      : undefined;

    const activation = activate
      ? yield* prepareActivation(previous !== undefined || legacy !== undefined)
      : undefined;

    if (!managed) {
      if (activation) {
        yield* activation.switchTo;
        yield* activation.prune;
      }
      const serve = ["lokal", "serve", "--host", host, "--port", String(port)];
      if (baseDir !== undefined) serve.push("--base-dir", `'${baseDir}'`);
      yield* Console.log(
        [
          "There is no systemd user manager here, so no service was set up.",
          "Run the server by hand:",
          `  ${serve.join(" ")}`,
        ].join("\n"),
      );
      return;
    }

    const baseDirForUnit = takingOver
      ? migration!.nextBaseDir === settings!.baseDir
        ? undefined
        : migration!.nextBaseDir
      : baseDir === undefined || (settings !== undefined && baseDir === settings.baseDir)
        ? undefined
        : baseDir;

    const rewritten =
      sourceUnit === undefined
        ? rewriteUnit(UNIT_TEMPLATE, {
            program,
            host,
            port,
            // The template names ~/.lokal; data from a server run by hand may still be in ~/.fcode.
            baseDir:
              baseDir ??
              (fallbackBaseDir === defaultDataHomeCandidates(home, path).lokal
                ? undefined
                : fallbackBaseDir),
          })
        : rewriteUnit(sourceUnit, {
            program: yield* programChange(settings!.program, input.node, activate),
            host: host === settings!.host ? undefined : host,
            port: requestedPort === current?.port ? undefined : requestedPort,
            baseDir: baseDirForUnit,
          });
    if (rewritten === undefined) {
      return yield* new ServiceUnitRefusedError({
        path: sourceUnitPath,
        problem: "no-serve",
        unit: sourceUnitName,
      });
    }
    const next = takingOver
      ? rewritten.replace(/^Description=fcode server$/m, "Description=Lokal server")
      : rewritten;

    const expectedBaseDir = takingOver
      ? migration!.nextBaseDir
      : (baseDir ?? current?.baseDir ?? fallbackBaseDir);

    if (takingOver) {
      const legacyRunning = properties !== undefined && isRunning(properties);
      const before = current?.port ?? (yield* reportedPort(current!.baseDir, properties!));
      const after = port ?? before;
      yield* Console.log(
        [
          `Found legacy ${LEGACY_SERVICE_UNIT} (${legacyUnitPath}).`,
          `Migrating to ${SERVICE_UNIT}:`,
          `  - stop and disable ${LEGACY_SERVICE_UNIT}`,
          ...(migration!.moveData !== undefined
            ? [
                `  - move ${migration!.moveData.from} to ${migration!.moveData.to} and symlink ${migration!.moveData.from} -> ${migration!.moveData.to}`,
              ]
            : [`  - keep data directory at ${expectedBaseDir}`]),
          `  - write and start ${SERVICE_UNIT} (${localOrSet(host, after)})`,
          `  - remove ${LEGACY_SERVICE_UNIT} once ${SERVICE_UNIT} is healthy`,
        ].join("\n"),
      );
      if (legacyRunning) {
        yield* announceRestart(
          before === undefined ? undefined : localOrSet(current?.host, before),
          after === undefined ? undefined : localOrSet(host, after),
        );
      }
      yield* confirm(input, `Migrate ${LEGACY_SERVICE_UNIT} to ${SERVICE_UNIT} now?`, true);
      if (legacyRunning && (yield* restartKillsCaller)) {
        return yield* runOutsideService([
          "install",
          "--host",
          host,
          ...(requestedPort === undefined ? [] : ["--port", String(requestedPort)]),
          ...(activate ? ["--activate"] : []),
          ...(input.node === undefined ? [] : ["--node", input.node]),
          ...(baseDir === undefined ? [] : ["--base-dir", baseDir]),
        ]);
      }

      yield* enableLinger();
      yield* Console.log(`Starting Lokal (${unitPath}).`);
      const answered = yield* takeover({
        next,
        expected: { host, port, baseDir: expectedBaseDir },
        legacyRunning,
        moveData: migration!.moveData,
        activation,
      });
      yield* Console.log(
        [
          `Lokal is running at ${localOrSet(host, answered)}`,
          "Logs:          journalctl --user -u lokal -f",
          "Pair a client: lokal pair",
        ].join("\n"),
      );
      return;
    }

    const running = previous !== undefined && isRunning(properties!);
    if (running) {
      const before = current?.port ?? (yield* reportedPort(expectedBaseDir, properties!));
      const after = port ?? before;
      yield* announceRestart(
        before === undefined ? undefined : localOrSet(current?.host, before),
        after === undefined ? undefined : localOrSet(host, after),
      );
      yield* confirm(input, "Restart Lokal now?", true);
      if (yield* restartKillsCaller) {
        return yield* runOutsideService([
          "install",
          "--host",
          host,
          ...(requestedPort === undefined ? [] : ["--port", String(requestedPort)]),
          ...(activate ? ["--activate"] : []),
          ...(input.node === undefined ? [] : ["--node", input.node]),
          ...(baseDir === undefined ? [] : ["--base-dir", baseDir]),
        ]);
      }
    }

    yield* enableLinger();
    yield* Console.log(`Starting Lokal (${unitPath}).`);
    const answered = yield* apply({
      previous,
      next,
      expected: { host, port, baseDir: expectedBaseDir },
      enable: true,
      timeout: INSTALL_HEALTH_TIMEOUT,
      activation,
    });
    yield* Console.log(
      [
        `Lokal is running at ${localOrSet(host, answered)}`,
        "Logs:          journalctl --user -u lokal -f",
        "Pair a client: lokal pair",
      ].join("\n"),
    );
  });

  const set = Effect.fn("LokalService.set")(function* (input: ServiceAddressInput) {
    yield* requireLinux;
    const previous = yield* readUnit();
    if (previous === undefined) {
      const legacy = yield* readLegacyUnit();
      return yield* new ServiceNotInstalledError({
        unitPath,
        ...(legacy !== undefined ? { legacyUnitPath } : {}),
      });
    }
    if (!(yield* hasUserManager)) return yield* new ServiceNoUserManagerError();
    const properties = yield* loadedUnit();
    const fallbackBaseDir = yield* defaultDataHome();
    const current = currentAddress(readUnitSettings(previous, home), properties, fallbackBaseDir);
    const before = current.port ?? (yield* reportedPort(current.baseDir, properties));

    let requested = { host: input.host, port: input.port };
    if (requested.host === undefined && requested.port === undefined) {
      if (input.prompts === undefined) return yield* new ServiceNeedsValuesError();
      const host = yield* input.prompts.text({
        message: `Host to listen on (Enter keeps ${current.host ?? LOOPBACK})`,
        value: current.host ?? LOOPBACK,
        problem: (value) => hostProblem(value.replace(/^\[(.*)\]$/, "$1")),
      });
      const shown = String(before ?? DEFAULT_PORT);
      const port = yield* input.prompts.text({
        message: `Port (Enter keeps ${shown})`,
        value: shown,
        problem: (value) => (parsePort(value) === undefined ? "Enter 1 to 65535" : undefined),
      });
      // Keeping a port the unit does not name must not add one.
      requested = { host, port: current.port === undefined && port === shown ? undefined : port };
    }
    const host = requested.host === undefined ? current.host : yield* requireHost(requested.host);
    const port = requested.port === undefined ? current.port : yield* requirePort(requested.port);

    const next = rewriteUnit(previous, {
      host: host === current.host ? undefined : host,
      port: port === current.port ? undefined : port,
    });
    if (next === undefined) {
      return yield* new ServiceUnitRefusedError({ path: unitPath, problem: "no-serve" });
    }
    if (next === previous) {
      yield* Console.log("Nothing to change.");
      return;
    }
    if (host !== undefined && host !== current.host) yield* warnAboutHost(host);
    const after = port ?? before;
    yield* announceRestart(
      before === undefined ? undefined : localOrSet(current.host, before),
      after === undefined ? undefined : localOrSet(host, after),
    );
    yield* confirm(input, "Apply and restart Lokal now?", true);
    if (yield* restartKillsCaller) {
      return yield* runOutsideService([
        "set",
        ...(requested.host === undefined ? [] : ["--host", host!]),
        ...(requested.port === undefined ? [] : ["--port", String(port)]),
      ]);
    }
    const answered = yield* apply({
      previous,
      next,
      expected: { host, port, baseDir: current.baseDir },
      enable: false,
      timeout: SET_HEALTH_TIMEOUT,
    });
    yield* Console.log(`Lokal is running at ${localOrSet(host, answered)}`);
  });

  const status = Effect.gen(function* () {
    yield* requireLinux;
    const unit = yield* readUnit();
    const legacy = unit === undefined ? yield* readLegacyUnit() : undefined;
    const managed = yield* hasUserManager;
    const activeUnit = unit ?? legacy;
    const activeName = unit !== undefined ? SERVICE_UNIT : LEGACY_SERVICE_UNIT;
    const properties =
      managed && activeUnit !== undefined ? yield* unitProperties(activeName) : undefined;
    const fallbackBaseDir =
      unit !== undefined ? yield* defaultDataHome() : defaultDataHomeCandidates(home, path).legacy;
    const settings = activeUnit === undefined ? undefined : readUnitSettings(activeUnit, home);
    const address = settings && currentAddress(settings, properties, fallbackBaseDir);
    const port =
      address?.port ??
      (address && properties ? yield* reportedPort(address.baseDir, properties) : undefined);
    const url = port === undefined ? null : localOrSet(address?.host, port);
    const descriptor =
      port === undefined
        ? Option.none()
        : yield* descriptorAt(localServiceUrl(address?.host, port));
    const state =
      unit === undefined && legacy !== undefined
        ? `not installed (legacy ${LEGACY_SERVICE_UNIT} is present; run \`lokal service install\` to migrate)`
        : !managed
          ? "unknown (no systemd user manager)"
          : unit === undefined
            ? "not installed"
            : `${properties!.get("ActiveState")} (${properties!.get("SubState")})`;
    return {
      installed: unit !== undefined,
      unitPath: unit === undefined && legacy !== undefined ? legacyUnitPath : unitPath,
      state,
      host: address?.host ?? null,
      port: port ?? null,
      url,
      program: settings?.program.join(" ") || null,
      version: Option.getOrNull(Option.map(descriptor, (value) => value.serverVersion)),
    } satisfies ServiceStatus;
  }).pipe(Effect.withSpan("LokalService.status"));

  /** Whether the service runs, or would run, anything in `directory`. */
  const runsUnder = Effect.fn("LokalService.runsUnder")(function* (directory: string) {
    const properties = (yield* hasUserManager)
      ? yield* systemctl("daemon-reload").pipe(Effect.andThen(unitProperties()))
      : undefined;
    const files = [unitPath, ...(properties?.get("DropInPaths") ?? "").split(" ").filter(Boolean)];
    const texts = yield* Effect.forEach(files, (file) =>
      fs.readFileString(file).pipe(Effect.mapError(fileError(file))),
    );
    const words = [...readUnitSettings(texts.join("\n"), home).command];
    // A wrapper script names no file here, but the process it started does.
    const pid = properties?.get("MainPID");
    if (pid !== undefined && pid !== "0") words.push(`/proc/${pid}/exe`);
    const inside = `${yield* realPath(path.resolve(directory))}/`;
    for (const word of words) {
      if (path.isAbsolute(word) && (yield* realPath(word)).startsWith(inside)) return true;
    }
    return false;
  });

  const uninstall = Effect.fn("LokalService.uninstall")(function* (input: ServiceUninstallInput) {
    yield* requireLinux;
    if (!(yield* fs.exists(unitPath).pipe(Effect.mapError(fileError(unitPath))))) {
      if (yield* fs.exists(legacyUnitPath).pipe(Effect.mapError(fileError(legacyUnitPath)))) {
        yield* Console.log(
          `The Lokal service is not installed (${unitPath}), but the legacy ${LEGACY_SERVICE_UNIT} is still present (${legacyUnitPath}). Run \`lokal service install\` to migrate it, or remove it directly with \`systemctl --user disable --now ${LEGACY_SERVICE_UNIT}\`.`,
        );
        return;
      }
      yield* Console.log(`The Lokal service is not installed (${unitPath}).`);
      return;
    }
    if (input.onlyUnder !== undefined && !(yield* runsUnder(input.onlyUnder))) {
      yield* Console.log(`The Lokal service runs another build, so it stays (${unitPath}).`);
      return;
    }
    if (!(yield* hasUserManager)) return yield* new ServiceNoUserManagerError();
    yield* confirm(input, "Stop Lokal and remove its service? Data in ~/.lokal stays.", false);
    if (isRunning(yield* unitProperties()) && (yield* restartKillsCaller)) {
      return yield* runOutsideService([
        "uninstall",
        ...(input.onlyUnder === undefined ? [] : ["--only-under", input.onlyUnder]),
      ]);
    }
    yield* systemctl("disable", "--now", SERVICE_UNIT);
    for (const file of [unitPath, backupPath]) {
      yield* fs.remove(file, { force: true }).pipe(Effect.mapError(fileError(file)));
    }
    yield* systemctl("daemon-reload");
    yield* Console.log("Removed the Lokal service. Its data in ~/.lokal is still there.");
  });

  return LokalService.of({ install, set, status, uninstall });
});

/** The URL to show: the listening address, or this machine's when the unit names none. */
const localOrSet = (host: string | undefined, port: number | undefined) => {
  if (port === undefined) return host ?? "its address";
  return host === undefined ? localServiceUrl(host, port) : serviceUrl(host, port);
};

export const layer = Layer.effect(LokalService, make);
