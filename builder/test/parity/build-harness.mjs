/**
 * Builds the parity harness (harness/live.tsx) with the editor's own Vite config (same plugins: AI
 * stubs, local fonts, React, Tailwind) into builder/.work/parity/live/, and returns its entry files.
 * Fails when web/web-builder/BUILD.json does not match the editor sources (the dist and fixtures are
 * stale: run `make builder`).
 */
import { spawnSync } from 'node:child_process'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const PARITY = path.dirname(fileURLToPath(import.meta.url))
export const BUILDER = path.resolve(PARITY, '..', '..')
export const REPO = path.resolve(BUILDER, '..')
export const WORK = path.join(BUILDER, '.work')
export const OUT = path.join(WORK, 'parity', 'live')

/** Throws with a hint when the dist is missing or older than the editor sources. */
export function checkPrepared() {
  const file = path.join(REPO, 'web', 'web-builder', 'BUILD.json')
  if (!fs.existsSync(file)) throw new Error('web/web-builder/BUILD.json is missing; run `make builder` first.')
  const info = JSON.parse(fs.readFileSync(file, 'utf8'))
  const r = spawnSync('go', ['test', './web', '-run', 'TestWebBuilderDistIsCurrent', '-count=1'], { cwd: REPO, encoding: 'utf8' })
  if (r.status !== 0) throw new Error(`web/web-builder is stale (BUILD.json sourceSha256 ${String(info.sourceSha256).slice(0, 12)}); run \`make builder\` first.\n${r.stdout}${r.stderr}`)
}

/** Vite build of the harness; returns { js, css[] } relative to OUT. */
export async function buildHarness() {
  checkPrepared()
  const { build } = await import('vite')
  await build({
    configFile: path.join(BUILDER, 'vite.config.ts'),
    mode: 'production',
    logLevel: 'warn',
    build: {
      outDir: OUT,
      emptyOutDir: true,
      manifest: true,
      minify: false,
      // A string replaces the editor config's input object (mergeConfig merges objects).
      rolldownOptions: { input: path.join(PARITY, 'harness', 'live.tsx') },
    },
  })
  const m = JSON.parse(fs.readFileSync(path.join(OUT, '.vite', 'manifest.json'), 'utf8'))
  const entries = Object.entries(m).filter(([, c]) => c.isEntry)
  if (entries.length !== 1 || !/harness\/live\.tsx$/.test(entries[0][1].src ?? '')) throw new Error(`parity harness: expected the one live.tsx entry, got ${entries.map(([k]) => k).join(', ')}`)
  // CSS of the entry and every statically imported chunk, in order (as scripts/build.mjs does).
  const css = []
  const seen = new Set()
  const walk = (key) => {
    if (seen.has(key)) return
    seen.add(key)
    for (const imp of m[key].imports ?? []) walk(imp)
    for (const f of m[key].css ?? []) if (!css.includes(f)) css.push(f)
  }
  walk(entries[0][0])
  const entry = { js: entries[0][1].file, css }
  fs.writeFileSync(path.join(OUT, 'entry.json'), JSON.stringify(entry, null, 2))
  return entry
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const e = await buildHarness()
  console.log(`[parity] harness built: ${JSON.stringify(e)}`)
}
