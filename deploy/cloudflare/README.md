# Pursae on Cloudflare Containers (experimental)

A Worker (`src/index.ts`) runs one Pursae container. The site's SQLite database is replicated to an R2
bucket with Litestream (`litestream.yml`, `entrypoint.sh`), and uploads go to the same bucket through
Pursae CDN. Needs the Workers Paid plan and Docker on the machine you deploy from.

```sh
npm install
cp .dev.vars.example .secrets.env   # fill in the values
npx wrangler deploy --secrets-file .secrets.env
```

Guide, settings and limits: [docs/developer/getting-started/deploy.md#cloudflare-experimental](../../docs/developer/getting-started/deploy.md#cloudflare-experimental).
