import { DpopProof } from "@t3tools/client-runtime/authorization";

import { loadOrCreateProofKey } from "./dpop";

export const layer = DpopProof.layerSigner({
  keyStore: "expo-secure-store",
  loadOrCreateKey: loadOrCreateProofKey(),
});
