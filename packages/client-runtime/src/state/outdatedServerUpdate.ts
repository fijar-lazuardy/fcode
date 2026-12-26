import type { EnvironmentId } from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import type { Atom } from "effect/reactivity";

import { describeOutdatedHost } from "../connection/outdatedHostUpdate.ts";
import type * as ConnectionResolver from "../connection/resolver.ts";
import type * as EnvironmentRegistry from "../connection/registry.ts";
import { createRuntimeCommand } from "./runtime.ts";

export function createOutdatedServerDescriptionCommand<E>(
  runtime: Atom.AtomRuntime<
    EnvironmentRegistry.EnvironmentRegistry | ConnectionResolver.ConnectionResolver,
    E
  >,
) {
  return createRuntimeCommand(runtime, {
    label: "environment-data:server:describe-outdated-server",
    execute: (environmentId: EnvironmentId) =>
      describeOutdatedHost(environmentId).pipe(Effect.timeout("20 seconds")),
  });
}
