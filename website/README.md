# Lokal website

Landing page and user guides served by Cloudflare Workers static assets from `dist/`. No Worker
script runs.

- `/` and `/404.html` come straight from `public/` (copied untouched into `dist/`).
- `/docs/` is built with [Astro](https://astro.build) and [Starlight](https://starlight.astro.build)
  directly from `../docs/user/*.md` (no copies in `website/`), plus `src/docs-index.md` for the
  `/docs/` start page.

This folder uses [Bun](https://bun.sh) and has its own lockfile. It is not part of the pnpm
workspace, so run these commands from `website/`. It needs Node 22.23.4 or newer.

```sh
bun install --frozen-lockfile
bun run dev      # Astro dev server (search requires a built site)
bun run build    # builds dist/ (landing page, /docs/, Pagefind index, and dist/_headers)
bun run preview  # builds dist/ and serves it with Wrangler, including dist/_headers
bun run deploy   # deploys by hand (needs `bunx wrangler login` once)
```

The build reads `../docs/user/`, so it needs the whole repository.

## Deploying

Cloudflare (Workers Builds) builds and deploys https://lokal.lazu.dev when `main` changes. The Worker is
`lokal-website`, connected to this repository with these build settings:

| Setting           | Value                      |
| ----------------- | -------------------------- |
| Production branch | `main`                     |
| Root directory    | `website`                  |
| Build command     | `bun run build`            |
| Deploy command    | `npx wrangler deploy`      |
| Build watch paths | `website/*`, `docs/user/*` |

## Adding or editing a guide

Edit or add Markdown files in `../docs/user/` (with a leading `# Title` heading). Do not add
frontmatter or copy guides into `website/`.

When you add a new guide in `../docs/user/`, add it to a section in `src/sidebar.mjs`. The build
fails if a guide in `../docs/user/` is missing from `src/sidebar.mjs` or if the sidebar references
a file that does not exist.

Relative links between guides (for example `./remote-access.md#tailscale-https`) are rewritten to
`/docs/remote-access/#tailscale-https`. Links to other repo files are rewritten to GitHub
(`https://github.com/fijar-lazuardy/lokal/blob/main/...`). Links to missing guides print a warning
at build time without failing the build.

## Security headers and fonts

`public/_headers` holds the strict policy for the landing page and 404 page. At the end of
`bun run build`, `src/headers-plugin.mjs` copies `public/_headers` to `dist/_headers` and appends:

- long-lived immutable caching for `/_astro/*`
- a `/pagefind/*` `Content-Security-Policy` allowing `'wasm-unsafe-eval'`, `connect-src 'self'`, and
  `worker-src 'self'` for the Pagefind search worker
- a `/docs/*` `Content-Security-Policy` that hashes Starlight's inline scripts and allows
  `'wasm-unsafe-eval'` for Pagefind search

Font files live in `public/fonts/` and are shared by both `/` and `/docs/`. Their licenses are in
`public/licenses/`.
