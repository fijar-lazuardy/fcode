import { type RunId, type ThreadId } from "@t3tools/contracts";
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";

import { pickRoleModel, reprobeProvider } from "../mcp/modelTargetResolution.ts";
import * as ProviderRegistry from "../provider/ProviderRegistry.ts";
import * as ProjectStore from "./ProjectStore.ts";
import * as ProviderAdapterRegistry from "./ProviderAdapterRegistry.ts";
import * as ThreadManagementService from "./ThreadManagementService.ts";

/**
 * Hands a role task to its next usable model. A paused run is only stopped here, and only when a
 * model can take over; the stopped run then comes back through as any ended run does.
 */
export const runDelegatedTaskFallback = Effect.fn("DelegatedTaskFallback.run")(function* (input: {
  readonly childThreadId: ThreadId;
  readonly runId: RunId;
  readonly pause: boolean;
}) {
  const threads = yield* ThreadManagementService.ThreadManagementService;
  const providerRegistry = yield* ProviderRegistry.ProviderRegistry;
  const adapters = yield* ProviderAdapterRegistry.ProviderAdapterRegistryV2;
  const projects = yield* ProjectStore.ProjectStoreV2;
  const { childThreadId, runId, pause } = input;
  const source = yield* threads.readDelegatedTaskFallback(childThreadId, runId);
  if (source === undefined || source.paused !== pause) {
    // Stop or cancel got there first, and may have left nothing else to settle the task.
    if (!pause) yield* threads.applyDelegatedTaskFallback({ childThreadId, runId });
    return;
  }
  const { thread: parentThread } = yield* threads.getThreadRecords(source.parentThreadId, []);
  const cwd =
    source.childThread.worktreePath ??
    parentThread.worktreePath ??
    Option.getOrUndefined(yield* projects.get(parentThread.projectId))?.workspaceRoot;
  const picked = yield* pickRoleModel({
    parent: { thread: parentThread },
    targets: (source.task.fallbackModels ?? []).map((selection) => ({
      providerInstanceId: selection.instanceId,
      model: selection.model,
      options: selection.options ?? [],
    })),
    callerNamedOptions: false,
    runtimeMode: source.childThread.runtimeMode,
    cwd,
    providers: yield* providerRegistry.getProviders,
    capableInstanceIds: yield* adapters.list(),
    isEnabledForProject: (instanceId) =>
      threads.isProviderInstanceEnabledForProject({
        projectId: parentThread.projectId,
        instanceId,
      }),
    reprobe: reprobeProvider(providerRegistry, cwd),
  });
  if (pause) {
    // With nowhere to go the run keeps waiting for its limit to reset.
    if (picked.target !== undefined) {
      yield* threads.interruptForModelFallback(childThreadId, runId);
    }
    return;
  }
  yield* threads.applyDelegatedTaskFallback({
    childThreadId,
    runId,
    decision: {
      skipped: picked.attempts,
      ...(picked.target === undefined
        ? {}
        : {
            next: {
              modelSelection: picked.target.modelSelection,
              fallbackModels: picked.rest,
            },
          }),
    },
  });
});
