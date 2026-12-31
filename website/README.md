# fcode website

The static landing page, built with [Astro](https://astro.build) and served by Cloudflare Workers
as static assets. No Worker script and no client framework.

This folder uses [Bun](https://bun.sh) and has its own lockfile. It is not part of the pnpm
workspace, so run these from `website/`. It needs Node 22.23.4 or newer.

```sh
bun install --frozen-lockfile
bun run dev      # local dev server
bun run build    # writes dist/
bun run preview  # serves dist/ with Wrangler, including public/_headers; build first
bun run deploy   # builds, then deploys (needs `bunx wrangler login` once)
```

The install commands and download links point at the latest GitHub release, so publish a release
(see [docs/operations/06_fcode-release.md](../docs/operations/06_fcode-release.md)) before deploying. Until then they
return 404.

Font licenses are in `public/licenses/`.
