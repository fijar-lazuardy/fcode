function trimNonEmpty(value: unknown): string | null {
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

function normalizeSecureUrl(value: unknown): string | null {
  const raw = trimNonEmpty(value);
  if (raw === null) {
    return null;
  }
  try {
    const url = new URL(raw);
    return url.protocol === "https:" ? url.toString() : null;
  } catch {
    return null;
  }
}

/** The build's trace export target, or null unless all of it is set. */
export function resolveTracingPublicConfig(extra: {
  readonly tracesUrl?: unknown;
  readonly tracesDataset?: unknown;
  readonly tracesToken?: unknown;
}) {
  const tracesUrl = normalizeSecureUrl(extra.tracesUrl);
  const tracesDataset = trimNonEmpty(extra.tracesDataset);
  const tracesToken = trimNonEmpty(extra.tracesToken);
  return tracesUrl && tracesDataset && tracesToken
    ? { tracesUrl, tracesDataset, tracesToken }
    : null;
}
