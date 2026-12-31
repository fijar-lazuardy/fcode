import { defineConfig } from "astro/config";

export default defineConfig({
  // The default, "jsx", drops the spaces between inline elements.
  compressHTML: true,
  // Keeps scripts and fonts as files, so the CSP in public/_headers can stay at 'self'.
  vite: { build: { assetsInlineLimit: 0 } },
});
