import { WS_METHODS } from "@t3tools/contracts";
import type { Atom } from "effect/reactivity";

import type { EnvironmentRegistry } from "../connection/registry.ts";
import { createEnvironmentRpcCommand } from "./runtime.ts";

export function createPhoneNotificationEnvironmentAtoms<R, E>(
  runtime: Atom.AtomRuntime<EnvironmentRegistry | R, E>,
) {
  return {
    // Guarded like the writes, so it is asked for rather than subscribed to.
    getStatus: createEnvironmentRpcCommand(runtime, {
      label: "environment-data:phone-notifications:get-status",
      tag: WS_METHODS.phoneNotificationsGetStatus,
    }),
    register: createEnvironmentRpcCommand(runtime, {
      label: "environment-data:phone-notifications:register",
      tag: WS_METHODS.phoneNotificationsRegister,
    }),
    unregister: createEnvironmentRpcCommand(runtime, {
      label: "environment-data:phone-notifications:unregister",
      tag: WS_METHODS.phoneNotificationsUnregister,
    }),
    sendTest: createEnvironmentRpcCommand(runtime, {
      label: "environment-data:phone-notifications:send-test",
      tag: WS_METHODS.phoneNotificationsSendTest,
    }),
  };
}
