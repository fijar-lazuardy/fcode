# Lokal website

Static landing page served from `public/` by Cloudflare Workers static assets. No build step, no
Worker script, and no client framework.

This folder uses [Bun](https://bun.sh) and has its own lockfile. It is not part of the pnpm
workspace, so run these commands from `website/`. It needs Node 22.23.4 or newer.

```sh
bun install --frozen-lockfile
bun run dev      # serves public/ with Wrangler, including public/_headers
bun run deploy   # deploys public/ (needs `bunx wrangler login` once)
```

Font licenses are in `public/licenses/`. Security headers and cache rules are in
`public/_headers`.
