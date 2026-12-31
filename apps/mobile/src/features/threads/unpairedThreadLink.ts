import { parseThreadLinkHref } from "@t3tools/shared/threadLinks";
import type { EnvironmentId } from "@t3tools/contracts";
import { msg } from "gt-react-native";

import * as Dialog from "../../components/ui/Dialog";
import { environmentCatalog } from "../../connection/catalog";
import { m } from "../../i18n/messages";
import { appAtomRegistry } from "../../state/atom-registry";

export function alertUnpairedThread(): void {
  Dialog.alert(m(msg("That thread is on a server this phone is not paired with.")));
}

/** The server a thread link names, under any of the app's schemes and with any query. */
function linkedEnvironmentId(url: string): EnvironmentId | null {
  const href = url.split(/[?#]/)[0]!.replace(/^(?:lokal|fcode)(?:-dev|-preview)?:\/+/, "lokal://");
  return parseThreadLinkHref(href)?.environmentId ?? null;
}

/** True after saying so, for a thread link to a server this phone is not paired with. */
export function refuseUnpairedThreadLink(url: string): boolean {
  const environmentId = linkedEnvironmentId(url);
  if (environmentId === null) return false;
  const catalog = appAtomRegistry.get(environmentCatalog.catalogValueAtom);
  if (!catalog.isReady || catalog.entries.has(environmentId)) return false;
  alertUnpairedThread();
  return true;
}

/** `refuseUnpairedThreadLink` for the link that launched the app, before the servers are read. */
export async function refuseUnpairedLaunchLink(url: string): Promise<boolean> {
  if (linkedEnvironmentId(url) === null) return false;
  await new Promise<void>((resolve) => {
    let unsubscribe = () => {};
    let ready = false;
    unsubscribe = appAtomRegistry.subscribe(
      environmentCatalog.catalogValueAtom,
      (catalog) => {
        if (ready || !catalog.isReady) return;
        ready = true;
        resolve();
        queueMicrotask(() => unsubscribe());
      },
      { immediate: true },
    );
  });
  return refuseUnpairedThreadLink(url);
}
