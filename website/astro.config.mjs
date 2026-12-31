import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";
import { starlightSidebar } from "./src/sidebar.mjs";
import { createDocsLinkRewriter } from "./src/link-rewriter.mjs";
import { lokalHeadersIntegration } from "./src/headers-plugin.mjs";

const linkRewriter = createDocsLinkRewriter();

// The dev server does not serve public/index.html at `/`, as the built site does.
const landingPageInDev = {
  name: "lokal-landing-page-in-dev",
  hooks: {
    "astro:server:setup": ({ server }) => {
      server.middlewares.use((request, _response, next) => {
        if (request.url === "/") request.url = "/index.html";
        next();
      });
    },
  },
};

export default defineConfig({
  site: "https://lokal.lazu.dev",
  trailingSlash: "always",
  integrations: [
    starlight({
      title: "Lokal Docs",
      description: "User guides for Lokal, a minimal GUI for coding agents.",
      disable404Route: true,
      lastUpdated: false,
      credits: false,
      pagination: true,
      markdown: {
        processedDirs: ["../docs/user"],
      },
      editLink: {
        baseUrl: "https://github.com/fijar-lazuardy/lokal/edit/main/",
      },
      social: [
        {
          icon: "github",
          label: "GitHub",
          href: "https://github.com/fijar-lazuardy/lokal",
        },
      ],
      head: [
        {
          tag: "link",
          attrs: { rel: "icon", href: "/favicon.ico", sizes: "32x32" },
        },
        {
          tag: "link",
          attrs: { rel: "icon", href: "/favicon.svg", type: "image/svg+xml" },
        },
        {
          tag: "link",
          attrs: { rel: "apple-touch-icon", href: "/apple-touch-icon.png" },
        },
        {
          tag: "link",
          attrs: { rel: "manifest", href: "/site.webmanifest" },
        },
      ],
      expressiveCode: {
        themes: ["github-dark-default", "github-light-default"],
        styleOverrides: {
          borderRadius: "0.7rem",
          borderColor: "var(--sl-color-hairline)",
          codeFontFamily: "var(--sl-font-mono)",
          codeBackground: "var(--sl-color-black)",
          frames: {
            frameBoxShadowCssValue: "none",
            editorTabBarBackground: "var(--sl-color-gray-6)",
            editorTabBarBorderBottomColor: "var(--sl-color-hairline)",
            editorActiveTabBackground: "var(--sl-color-black)",
            editorActiveTabIndicatorTopColor: "transparent",
            terminalTitlebarBackground: "var(--sl-color-gray-6)",
            terminalTitlebarBorderBottomColor: "var(--sl-color-hairline)",
            terminalBackground: "var(--sl-color-black)",
          },
        },
      },
      components: {
        SiteTitle: "./src/components/SiteTitle.astro",
        Footer: "./src/components/Footer.astro",
      },
      customCss: ["./src/styles/custom.css"],
      sidebar: starlightSidebar,
    }),
    linkRewriter.integration(),
    lokalHeadersIntegration(),
    landingPageInDev,
  ],
});
