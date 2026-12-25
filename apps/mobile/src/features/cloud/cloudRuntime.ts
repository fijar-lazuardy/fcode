import * as Layer from "effect/Layer";
import * as ManagedRuntime from "effect/ManagedRuntime";

import * as Runtime from "../../lib/runtime";
import * as ManagedRelayLayer from "./managedRelayLayer";
import { resolveCloudPublicConfig } from "./publicConfig";

// The relay client exists only for the sign-in and push code; connections never use it.
export const layer = ManagedRelayLayer.layer(
  resolveCloudPublicConfig().relay.url ?? "http://relay.invalid",
).pipe(Layer.provideMerge(Runtime.layer));

export const runtime = ManagedRuntime.make(layer);
