// fcode has no T3 Connect. Clients still call this group, so it answers "not linked" and refuses the rest.
import {
  AuthRelayReadScope,
  EnvironmentHttpApi,
  EnvironmentHttpForbiddenError,
} from "@t3tools/contracts";
import * as DateTime from "effect/DateTime";
import * as Effect from "effect/Effect";
import * as HttpApiBuilder from "effect/http-api/HttpApiBuilder";

import { requireEnvironmentScope } from "../auth/http.ts";

const CONNECT_UNAVAILABLE = "T3 Connect is not available in this build.";

const unavailable = () =>
  Effect.fail(new EnvironmentHttpForbiddenError({ message: CONNECT_UNAVAILABLE }));

const notLinked = {
  linked: false,
  cloudUserId: null,
  relayUrl: null,
  relayIssuer: null,
  publishAgentActivity: false,
  linkableHere: false,
};

export const layer = HttpApiBuilder.group(EnvironmentHttpApi, "connect", (handlers) =>
  Effect.succeed(
    handlers
      .handle("linkProof", unavailable)
      .handle("relayConfig", unavailable)
      .handle("linkState", () =>
        requireEnvironmentScope(AuthRelayReadScope).pipe(Effect.as(notLinked)),
      )
      .handle("checkReachability", () =>
        requireEnvironmentScope(AuthRelayReadScope).pipe(
          Effect.andThen(DateTime.now),
          Effect.map((now) => ({
            status: "unreachable" as const,
            checkedAt: DateTime.formatIso(now),
            cause: "not_linked" as const,
            reason: CONNECT_UNAVAILABLE,
            hint: null,
            fix: "Connect over your local network or tailnet instead.",
          })),
        ),
      )
      .handle("unlink", unavailable)
      .handle("preferences", unavailable)
      .handle("liveActivityPreference", unavailable)
      .handle("health", unavailable)
      .handle("t3MintCredential", unavailable),
  ),
);
