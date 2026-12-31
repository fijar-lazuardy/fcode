import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

const mocks = vi.hoisted(() => ({
  alert: vi.fn(),
  set: (_catalog: { isReady: boolean; entries: Map<string, unknown> }) => {},
}));

vi.mock("../../components/ui/Dialog", () => ({ alert: mocks.alert }));
vi.mock("../../connection/catalog", async () => {
  const { Atom } = await import("effect/reactivity");
  const { AtomRegistry } = await import("effect/reactivity");
  const registry = AtomRegistry.make();
  const catalogValueAtom = Atom.make({ isReady: false, entries: new Map<string, unknown>() }).pipe(
    Atom.keepAlive,
  );
  mocks.set = (catalog) => registry.set(catalogValueAtom, catalog);
  return { environmentCatalog: { catalogValueAtom }, registry };
});
vi.mock("../../state/atom-registry", async () => {
  const catalog = await import("../../connection/catalog");
  return { appAtomRegistry: (catalog as unknown as { registry: unknown }).registry };
});

import { refuseUnpairedLaunchLink, refuseUnpairedThreadLink } from "./unpairedThreadLink";

const paired = { isReady: true, entries: new Map([["paired", {}]]) };
const message = "That thread is on a server this phone is not paired with.";

beforeEach(() => {
  mocks.alert.mockClear();
  mocks.set(paired);
});

describe("thread links", () => {
  it.each([
    "lokal://threads/other/thread",
    "lokal-dev:///threads/other/thread?prompt=Hi",
    "lokal-preview://threads/other/thread",
    "fcode://threads/other/thread",
    "fcode-dev:///threads/other/thread?prompt=Hi",
    "fcode-preview://threads/other/thread",
  ])("says an unpaired server's link can't open: %s", (url) => {
    expect(refuseUnpairedThreadLink(url)).toBe(true);
    expect(mocks.alert).toHaveBeenCalledExactlyOnceWith(message);
  });

  it.each([
    "lokal://threads/paired/thread",
    "lokal://pair?pairingUrl=x",
    "lokal://settings/teams",
    "fcode://threads/paired/thread",
    "fcode://pair?pairingUrl=x",
    "fcode://settings/teams",
  ])("leaves other links alone: %s", (url) => {
    expect(refuseUnpairedThreadLink(url)).toBe(false);
    expect(mocks.alert).not.toHaveBeenCalled();
  });

  it("waits for the saved servers before judging the launch link", async () => {
    mocks.set({ isReady: false, entries: new Map() });
    const refused = refuseUnpairedLaunchLink("lokal://threads/paired/thread");
    mocks.set(paired);
    expect(await refused).toBe(false);
    expect(await refuseUnpairedLaunchLink("lokal://threads/other/thread")).toBe(true);
    expect(mocks.alert).toHaveBeenCalledExactlyOnceWith(message);
  });
});
