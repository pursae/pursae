/**
 * Unit tests of the CMS host (builder/host) — `npm test` / `make builder-test`.
 * `@/` is the editor source in builder/editor/src (the host tests import its types, and inject the live renderer).
 */
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'

const here = path.dirname(fileURLToPath(import.meta.url))
const src = path.join(here, 'editor', 'src')

export default defineConfig({
  root: here,
  resolve: { alias: [{ find: /^@\//, replacement: src + '/' }] },
  test: {
    include: ['test/host/**/*.test.{ts,tsx}'],
    environment: 'node',
  },
})
