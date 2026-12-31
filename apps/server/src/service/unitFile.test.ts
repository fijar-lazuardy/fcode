// @effect-diagnostics nodeBuiltinImport:off -- reads the unit shipped in packaging/.
import * as NodeFS from "node:fs";
import * as NodeURL from "node:url";

import { assert, describe, it } from "@effect/vitest";

import {
  endsWithServiceRestart,
  hostProblem,
  parsePort,
  readUnitSettings,
  rewriteUnit,
  setsExecStart,
  UNIT_TEMPLATE,
} from "./unitFile.ts";

const unit = (execStart: string) => `[Unit]
# ExecStart=/not/this --host 1.1.1.1
Description=Theo's "server"

[Service]
ExecStart=${execStart}
Restart=always
`;

describe("unit file", () => {
  it("is the unit shipped in packaging/", () => {
    const shipped = NodeURL.fileURLToPath(
      new URL("../../../../packaging/lokal.service", import.meta.url),
    );
    assert.equal(UNIT_TEMPLATE, NodeFS.readFileSync(shipped, "utf8"));
  });

  it("rewrites only the address, whatever surrounds it", () => {
    const cases: ReadonlyArray<readonly [string, string]> = [
      [
        "/n /b.mjs serve --host 1.2.3.4 --port 1 --log-level debug",
        "/n /b.mjs serve --host :: --port 9 --log-level debug",
      ],
      ["/n /b.mjs serve --port=1 --host=a.b", "/n /b.mjs serve --port=9 --host=::"],
      ['"/opt/my apps/n" serve --host "1.2.3.4"', '"/opt/my apps/n" serve --host :: --port 9'],
      [
        "/n /b.mjs serve \\\n  # why\n  --host 1.2.3.4 \\\n  --port 1",
        "/n /b.mjs serve \\\n  # why\n  --host :: \\\n  --port 9",
      ],
      ["/n /b.mjs serve", "/n /b.mjs serve --host :: --port 9"],
      [
        "/n serve --port 1\nExecStart=\nExecStart=/m serve",
        "/n serve --port 1\nExecStart=\nExecStart=/m serve --host :: --port 9",
      ],
    ];
    for (const [before, after] of cases) {
      assert.equal(rewriteUnit(unit(before), { host: "::", port: 9 }), unit(after), before);
    }
  });

  it("skips comments after a continuation, and leaves them as they are", () => {
    const comments = [
      "# the server's \"address",
      '; --host 9.9.9.9 --port 9 "quoted"',
      "# don't \\",
    ].join("\n");
    const before = unit(
      `/n \\\n${comments}\n  /b.mjs serve \\\n${comments}\n  --host 1.2.3.4 \\\n${comments}\n  --port 1`,
    );
    const settings = readUnitSettings(before, "/h");
    assert.deepEqual(settings.command, [
      "/n",
      "/b.mjs",
      "serve",
      "--host",
      "1.2.3.4",
      "--port",
      "1",
    ]);
    assert.equal(
      rewriteUnit(before, { host: "::", port: 9 }),
      before.replace("--host 1.2.3.4", "--host ::").replace("--port 1", "--port 9"),
    );
    // One program word for two: the comments stay between the line breaks.
    const replaced = rewriteUnit(before, { program: ["/lokal"] })!;
    assert.equal(
      replaced,
      before.replace("/n \\", "/lokal \\").replace("  /b.mjs serve", " serve"),
    );
    assert.deepEqual(readUnitSettings(replaced, "/h").program, ["/lokal"]);
  });

  it("replaces the program prefix, quoting what systemd would split or expand", () => {
    const before = unit("-%h/old/node --max-old-space-size=1 /old/bin.mjs serve --base-dir %h/x");
    const after = rewriteUnit(before, { program: ["/a b/100%/lokal"] })!;
    assert.equal(after, unit('-"/a b/100%%/lokal" serve --base-dir %h/x'));
    assert.deepEqual(readUnitSettings(after, "/home/u").program, ["/a b/100%/lokal"]);
    assert.equal(readUnitSettings(after, "/home/u").baseDir, "/home/u/x");
    assert.isUndefined(rewriteUnit(unit("/wrapper.sh"), { program: ["/lokal"] }));
  });

  it("reads the address from flags and Environment=", () => {
    const settings = readUnitSettings(
      `[Service]\nEnvironment="T3CODE_HOST=10.0.0.1" T3CODE_PORT=5\nExecStart=/n serve --port 1 --port 2\n`,
      "/h",
    );
    assert.equal(settings.host, undefined);
    assert.equal(settings.port, "2");
    assert.equal(settings.environment.get("T3CODE_HOST"), "10.0.0.1");
    assert.isTrue(setsExecStart("[Service]\nExecStart=\n"));
    assert.isFalse(setsExecStart("[Service]\n# ExecStart=x\nEnvironment=A=1\n"));
  });

  it("accepts addresses and names, and nothing that would change the command", () => {
    for (const host of [
      "127.0.0.1",
      "0.0.0.0",
      "::",
      "fd7a:115c:a1e0::1",
      "localhost",
      "pc.ts.net",
    ]) {
      assert.isUndefined(hostProblem(host), host);
    }
    for (const host of [
      "",
      "a b",
      "%h",
      "fe80::1%eth0",
      "$X",
      "a;b",
      "999.1.1.1",
      "-x",
      "a/b",
      '"x"',
    ]) {
      assert.isString(hostProblem(host), host);
    }
    assert.deepEqual(["1", "65535"].map(parsePort), [1, 65_535]);
    assert.deepEqual(
      ["0", "65536", "-1", "1.5", "0x10", ""].map(parsePort),
      Array(6).fill(undefined),
    );
  });

  it("knows which processes a restart would end", () => {
    const at = (path: string) => `0::/user.slice/user-1000.slice/user@1000.service/${path}\n`;
    assert.isTrue(endsWithServiceRestart(at("app.slice/lokal.service")));
    assert.isTrue(endsWithServiceRestart(at("app.slice/fcode.service")));
    assert.isTrue(
      endsWithServiceRestart(
        at("app.slice/app-t3code.slice/app-t3code-agents.slice/app-t3code-agents-ab.slice/a.scope"),
      ),
    );
    assert.isFalse(endsWithServiceRestart(at("app.slice/lokal-service-apply-1.service")));
    assert.isFalse(endsWithServiceRestart(at("app.slice/fcode-service-apply-1.service")));
    assert.isFalse(endsWithServiceRestart(at("session.slice/konsole.scope")));
  });
});
