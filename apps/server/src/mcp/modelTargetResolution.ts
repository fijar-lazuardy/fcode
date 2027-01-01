import {
  isProviderAvailable,
  type ModelSelection,
  type OrchestrationV2ModelAttempt,
  type OrchestrationV2ThreadProjection,
  OrchestratorMcpFailure,
  type OrchestratorMcpTarget,
  type ProviderDriverKind,
  type ProviderInstanceId,
  type ProviderOptionDescriptor,
  type ProviderOptionSelection,
  type RuntimeMode,
  type ServerProvider,
  type ServerProviderModel,
} from "@t3tools/contracts";
import { withLegacyUltracodeEffort } from "@t3tools/shared/model";
import { exhaustedUsageWindow } from "@t3tools/shared/usageLimits";
import * as Clock from "effect/Clock";
import * as Effect from "effect/Effect";
import * as Option from "effect/Option";
import * as Schema from "effect/Schema";

import type * as ProviderRegistry from "../provider/ProviderRegistry.ts";

export const LISTED_MODEL_LIMIT = 8;

const failure = (code: OrchestratorMcpFailure["code"], message: string) =>
  new OrchestratorMcpFailure({ code, message });
const isMcpFailure = Schema.is(OrchestratorMcpFailure);

export interface ResolvedTarget {
  readonly modelSelection: ModelSelection;
  readonly supportedRuntimeModes: ReadonlyArray<RuntimeMode> | undefined;
  readonly driver: ProviderDriverKind;
}

function advertisedModelsHint(models: ReadonlyArray<ServerProviderModel>, requested: string) {
  const lastSegment = (slug: string) => slug.slice(slug.lastIndexOf("/") + 1).toLowerCase();
  const wanted = lastSegment(requested);
  const close = models.filter((model) => lastSegment(model.slug) === wanted);
  if (close.length > 0) {
    return `Did you mean ${close
      .slice(0, LISTED_MODEL_LIMIT)
      .map((model) => model.slug)
      .join(", ")}?`;
  }
  const listed = models
    .toSorted((a, b) => Number(a.isLegacy ?? false) - Number(b.isLegacy ?? false))
    .slice(0, LISTED_MODEL_LIMIT);
  const omitted = models.length - listed.length;
  return `Advertised models: ${listed.map((model) => model.slug).join(", ")}${
    omitted > 0 ? ` and ${omitted} more; orchestrator_capabilities with search finds them` : ""
  }.`;
}

const advertisedModel = (provider: ServerProvider, model: string) =>
  provider.models.find((candidate) => candidate.slug === model) ??
  provider.models.find((candidate) =>
    candidate.aliases?.some((alias) => alias.toLowerCase() === model.toLowerCase()),
  );

/** Antigravity 1.3 IDs append the thinking level (`gemini-3.8-flash-high`); the agent still accepts them. */
function antigravitySuffixedModel(provider: ServerProvider, model: string) {
  if (provider.driver !== "antigravity" || advertisedModel(provider, model)) return;
  const separator = model.lastIndexOf("-");
  if (separator === -1) return;
  const family = model.slice(0, separator);
  const value = model.slice(separator + 1);
  const thinking = provider.models
    .find((candidate) => candidate.slug === family)
    ?.capabilities?.optionDescriptors?.find(
      (descriptor) => descriptor.type === "select" && descriptor.role === "reasoning",
    );
  if (thinking?.type === "select" && thinking.options.some((choice) => choice.id === value)) {
    return { model: family, thinking: { id: thinking.id, value } };
  }
}

/** A folder's own provider config can add models that only its workspace snapshot lists. */
export const withWorkspaceModels = (
  providers: ReadonlyArray<ServerProvider>,
  cwd: string | undefined,
): ReadonlyArray<ServerProvider> =>
  cwd === undefined
    ? providers
    : providers.map((provider) => {
        const models = provider.workspaceSnapshots?.find(
          (snapshot) => snapshot.cwd === cwd,
        )?.models;
        return models === undefined ? provider : { ...provider, models };
      });

const withV = (version: string) => (version.startsWith("v") ? version : `v${version}`);

/** A provider that lists no models accepts any slug. */
export const requireAdvertisedModel = (provider: ServerProvider, model: string) => {
  if (provider.models.length === 0 || advertisedModel(provider, model) !== undefined) {
    return Effect.void;
  }
  const updateRequired = provider.updateRequiredModels?.find(
    (candidate) => candidate.slug === model,
  );
  const detectedVersion = provider.installedVersion ?? provider.version;
  return Effect.fail(
    failure(
      "model_unavailable",
      updateRequired === undefined
        ? `Model ${model} is not advertised by provider ${provider.instanceId}. ${advertisedModelsHint(provider.models, model)}`
        : `Model ${model} needs provider ${provider.instanceId} at ${withV(updateRequired.minVersion)} or newer, but the detected CLI is ${detectedVersion === null ? "an unknown version" : withV(detectedVersion)}. Ask the user to update it or point the provider's binary path at a newer install.`,
    ),
  );
};

export function providerConstraints(
  provider: ServerProvider | undefined,
  supportsOrchestrationV2: boolean,
): ReadonlyArray<string> {
  const constraints: Array<string> = [];
  if (!supportsOrchestrationV2) {
    constraints.push("No V2 provider adapter is registered.");
  }
  if (provider === undefined) return constraints;
  if (!isProviderAvailable(provider)) {
    constraints.push(provider.unavailableReason ?? "Provider driver is unavailable.");
  }
  if (!provider.enabled) {
    constraints.push("Provider instance is disabled.");
    // Disabled snapshots contain placeholders for installation, health, and auth.
    return constraints;
  }
  if (!provider.installed) constraints.push("Provider executable is not installed.");
  if (provider.status === "error" || provider.status === "disabled") {
    constraints.push(provider.message ?? `Provider status is ${provider.status}.`);
  }
  if (provider.auth.status === "unauthenticated") {
    constraints.push("Provider is not authenticated.");
  }
  return constraints;
}

/** Older persisted selections or providers without descriptors can still hold options a model does not declare. */
export function knownOptions(
  options: ReadonlyArray<ProviderOptionSelection> | undefined,
  descriptors: ReadonlyArray<ProviderOptionDescriptor> | undefined,
): ReadonlyArray<ProviderOptionSelection> | undefined {
  if (options === undefined || descriptors === undefined) return options;
  return options.filter((option) => descriptors.some((descriptor) => descriptor.id === option.id));
}

/** Skip checks without descriptors; reject duplicate IDs because consumers disagree on precedence. */
function invalidOptionSelections(
  selections: ReadonlyArray<ProviderOptionSelection>,
  descriptors: ReadonlyArray<ProviderOptionDescriptor> | undefined,
): ReadonlyArray<string> {
  const problems: Array<string> = [];
  const seen = new Set<string>();
  for (const selection of selections) {
    if (seen.has(selection.id)) {
      problems.push(`Option ${selection.id} was specified more than once.`);
      continue;
    }
    seen.add(selection.id);
    if (descriptors === undefined) continue;
    const descriptor = descriptors.find((candidate) => candidate.id === selection.id);
    if (descriptor === undefined) {
      const known = descriptors.map((candidate) => candidate.id).join(", ");
      problems.push(`Unknown option ${selection.id}; supported options: ${known || "none"}.`);
      continue;
    }
    if (descriptor.type === "boolean" && typeof selection.value !== "boolean") {
      problems.push(`Option ${selection.id} expects a boolean value.`);
      continue;
    }
    if (
      descriptor.type === "select" &&
      !descriptor.options.some((choice) => choice.id === selection.value)
    ) {
      const choices = descriptor.options.map((choice) => choice.id).join(", ");
      problems.push(`Option ${selection.id} must be one of: ${choices}.`);
    }
  }
  return problems;
}

/** Validate and normalize requested options against the model's advertised option descriptors. */
export const validateModelOptions = (
  provider: ServerProvider,
  model: string,
  options: ReadonlyArray<ProviderOptionSelection> | undefined,
): Effect.Effect<ReadonlyArray<ProviderOptionSelection> | undefined, OrchestratorMcpFailure> => {
  const descriptors = advertisedModel(provider, model)?.capabilities?.optionDescriptors;
  const normalized = withLegacyUltracodeEffort(descriptors, options);
  if (normalized === undefined) return Effect.undefined;
  const invalid = invalidOptionSelections(normalized, descriptors);
  return invalid.length > 0
    ? Effect.fail(
        failure(
          "invalid_request",
          `Model ${model} on provider ${provider.instanceId} rejected options: ${invalid.join(" ")}`,
        ),
      )
    : Effect.succeed(normalized);
};

export const resolveTarget = Effect.fn("modelTargetResolution.resolveTarget")(function* <E>(input: {
  readonly parent: Pick<OrchestrationV2ThreadProjection, "thread">;
  readonly target: OrchestratorMcpTarget | undefined;
  readonly providers: ReadonlyArray<ServerProvider>;
  /** Receipt replays bypass current settings because they start no work. Dispatch must reuse the checked command ID. */
  readonly skipProjectEnablementFilter?: boolean;
  readonly capableInstanceIds: ReadonlyArray<ProviderInstanceId>;
  readonly isEnabledForProject: (instanceId: ProviderInstanceId) => Effect.Effect<boolean, E>;
}): Effect.fn.Return<ResolvedTarget, E | OrchestratorMcpFailure> {
  const requestedInstanceId = input.target?.providerInstanceId;
  const requestedDriver = input.target?.driverKind;
  const orchestrationCapableInstanceIds = new Set(input.capableInstanceIds);
  let instanceId = requestedInstanceId;

  if (instanceId === undefined && requestedDriver !== undefined) {
    const candidates = input.providers.filter(
      (provider) =>
        provider.driver === requestedDriver &&
        orchestrationCapableInstanceIds.has(provider.instanceId),
    );
    if (candidates.length === 0) {
      return yield* failure(
        "provider_unavailable",
        `No V2 provider adapter is registered for driver ${requestedDriver}.`,
      );
    }
    const healthyCandidates = candidates.filter(
      (candidate) => providerConstraints(candidate, true).length === 0,
    );
    const inheritedCandidate = healthyCandidates.find(
      (candidate) => candidate.instanceId === input.parent.thread.modelSelection.instanceId,
    );
    const orderedCandidates = [
      ...(inheritedCandidate === undefined ? [] : [inheritedCandidate]),
      ...healthyCandidates.filter((candidate) => candidate !== inheritedCandidate),
    ];
    for (const candidate of orderedCandidates) {
      const enabledForProject =
        input.skipProjectEnablementFilter === true ||
        (yield* input.isEnabledForProject(candidate.instanceId));
      if (enabledForProject) {
        instanceId = candidate.instanceId;
        break;
      }
    }
    if (instanceId === undefined) {
      return yield* failure(
        "provider_unavailable",
        healthyCandidates.length === 0
          ? `No available V2 provider instance for driver ${requestedDriver}.`
          : `No instance of driver ${requestedDriver} is enabled for this project.`,
      );
    }
  }
  instanceId ??= input.parent.thread.modelSelection.instanceId;

  const provider = input.providers.find((candidate) => candidate.instanceId === instanceId);
  if (provider === undefined) {
    return yield* failure(
      "provider_unavailable",
      `Provider instance ${instanceId} is not registered.`,
    );
  }
  if (requestedDriver !== undefined && provider.driver !== requestedDriver) {
    return yield* failure(
      "invalid_request",
      `Provider instance ${instanceId} uses driver ${provider.driver}, not ${requestedDriver}.`,
    );
  }
  const constraints = providerConstraints(
    provider,
    orchestrationCapableInstanceIds.has(provider.instanceId),
  );
  if (constraints.length > 0) {
    return yield* failure(
      "provider_unavailable",
      `Provider ${instanceId} cannot run a child task: ${constraints.join(" ")}`,
    );
  }

  const inheritedSelection = input.parent.thread.modelSelection;
  const requestedModel = input.target?.model;
  const antigravityTarget =
    requestedModel === undefined ? undefined : antigravitySuffixedModel(provider, requestedModel);
  const model =
    antigravityTarget?.model ??
    requestedModel ??
    (instanceId === inheritedSelection.instanceId
      ? inheritedSelection.model
      : provider.models[0]?.slug);
  if (model === undefined) {
    return yield* failure(
      "model_unavailable",
      `Provider ${instanceId} has no model available for inheritance.`,
    );
  }
  if (requestedModel !== undefined) yield* requireAdvertisedModel(provider, model);
  const advertised = advertisedModel(provider, model);
  const descriptors = advertised?.capabilities?.optionDescriptors;
  const requestedOptions = yield* validateModelOptions(provider, model, input.target?.options);

  const inheritsOptions =
    instanceId === inheritedSelection.instanceId &&
    (advertised?.slug ?? model) ===
      (advertisedModel(provider, inheritedSelection.model)?.slug ?? inheritedSelection.model);
  let options = inheritsOptions
    ? knownOptions(withLegacyUltracodeEffort(descriptors, inheritedSelection.options), descriptors)
    : undefined;
  if (requestedOptions !== undefined || antigravityTarget !== undefined) {
    const selections = new Map(
      (requestedOptions?.length === 0 ? [] : (options ?? [])).map((selection) => [
        selection.id,
        selection,
      ]),
    );
    if (antigravityTarget !== undefined && requestedOptions?.length !== 0) {
      selections.set(antigravityTarget.thinking.id, antigravityTarget.thinking);
    }
    for (const selection of requestedOptions ?? []) {
      selections.set(selection.id, selection);
    }
    options = [...selections.values()];
  }
  return {
    modelSelection: { instanceId, model, ...(options === undefined ? {} : { options }) },
    supportedRuntimeModes: provider.supportedRuntimeModes,
    driver: provider.driver,
  };
});

/** Re-probes a provider, and scans the folder whose own config may list more models. */
export const reprobeProvider =
  (providerRegistry: ProviderRegistry.ProviderRegistry["Service"], cwd: string | undefined) =>
  (instanceId: ProviderInstanceId, scanWorkspaceDirectory?: Effect.Effect<string>) =>
    cwd === undefined
      ? providerRegistry.refreshInstance(instanceId)
      : providerRegistry.refreshInstance(instanceId).pipe(
          Effect.andThen(scanWorkspaceDirectory ?? Effect.succeed(cwd)),
          Effect.flatMap((scanCwd) =>
            providerRegistry.refreshWorkspaceSnapshot({ instanceId, cwd, scanCwd }),
          ),
        );

/** Background agents miss foreground-only health probes; re-probe once before refusing. */
export const resolveTargetRechecking = <E, E2, R2>(
  input: Parameters<typeof resolveTarget<E>>[0] & {
    readonly cwd: string | undefined;
    readonly reprobe: (
      instanceId: ProviderInstanceId,
    ) => Effect.Effect<ReadonlyArray<ServerProvider>, E2, R2>;
  },
) => {
  const instanceId =
    input.target?.providerInstanceId ??
    (input.target?.driverKind === undefined
      ? input.parent.thread.modelSelection.instanceId
      : undefined);
  const resolved = resolveTarget({
    ...input,
    providers: withWorkspaceModels(input.providers, input.cwd),
  });
  if (instanceId === undefined) return resolved;
  return resolved.pipe(
    Effect.catchIf(
      (error) =>
        isMcpFailure(error) &&
        (error.code === "provider_unavailable" || error.code === "model_unavailable"),
      () =>
        input
          .reprobe(instanceId)
          .pipe(
            Effect.flatMap((providers) =>
              resolveTarget({ ...input, providers: withWorkspaceModels(providers, input.cwd) }),
            ),
          ),
    ),
  );
};

/**
 * The first of a role's models that can start now, the ones left after it, and why the earlier ones
 * were passed over. Delegation and the switch after a failure pick the same way.
 */
export const pickRoleModel = Effect.fn("modelTargetResolution.pickRoleModel")(function* <E, E2, R2>(
  input: Omit<Parameters<typeof resolveTargetRechecking<E, E2, R2>>[0], "target"> & {
    readonly targets: ReadonlyArray<OrchestratorMcpTarget | undefined>;
    readonly callerNamedOptions: boolean;
    /** A mode every candidate must offer: the one asked for, or the child's own. */
    readonly runtimeMode?: RuntimeMode;
  },
) {
  const now = yield* Clock.currentTimeMillis;
  const attempts: Array<OrchestrationV2ModelAttempt> = [];
  for (const [index, candidate] of input.targets.entries()) {
    const providerInstanceId = candidate!.providerInstanceId!;
    const model = candidate!.model!;
    const skip = (reason: string) => {
      attempts.push({ providerInstanceId, model, outcome: "skipped", reason });
    };
    const resolved = yield* resolveTargetRechecking({ ...input, target: candidate }).pipe(
      Effect.asSome,
      Effect.catchIf(
        (error) =>
          isMcpFailure(error) &&
          (error.code === "provider_unavailable" ||
            error.code === "model_unavailable" ||
            // Options saved with the team that the model no longer takes.
            // The caller's own options go to the first model only.
            (error.code === "invalid_request" && !(input.callerNamedOptions && index === 0))),
        (error) =>
          Effect.sync(() => skip((error as OrchestratorMcpFailure).message)).pipe(
            Effect.as(Option.none()),
          ),
      ),
    );
    if (Option.isNone(resolved)) continue;
    // A retry replays the accepted task, so today's settings and usage must not refuse it.
    if (input.skipProjectEnablementFilter !== true) {
      if (!(yield* input.isEnabledForProject(providerInstanceId))) {
        skip("Provider instance is disabled for this project.");
        continue;
      }
      const exhausted = exhaustedUsageWindow(
        input.providers.find((provider) => provider.instanceId === providerInstanceId),
        now,
        resolved.value.modelSelection.model,
      );
      if (exhausted !== undefined) {
        skip(`Usage limit reached${exhausted.resetsAt ? ` until ${exhausted.resetsAt}` : ""}.`);
        continue;
      }
    }
    const modes = resolved.value.supportedRuntimeModes;
    if (input.runtimeMode !== undefined && modes?.length && !modes.includes(input.runtimeMode)) {
      skip(`Provider does not offer runtime mode ${input.runtimeMode}.`);
      continue;
    }
    const rest: Array<ModelSelection> = input.targets.slice(index + 1).map((next) => ({
      instanceId: next!.providerInstanceId!,
      model: next!.model!,
      ...(next!.options?.length ? { options: next!.options } : {}),
    }));
    return { target: resolved.value as ResolvedTarget | undefined, rest, attempts };
  }
  const rest: Array<ModelSelection> = [];
  return { target: undefined, rest, attempts };
});
