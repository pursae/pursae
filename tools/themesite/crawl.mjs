#!/usr/bin/env node
// Renders a library theme's pages as a site for Pursae Web Builder (theme.json "web_builder_site",
// internal/server/webbuilder_themesite.go). Run by build.sh against a fresh site that has the theme
// active: logs in, imports the theme's demo content, then saves every page, post, the posts page and
// the 404 page as <out>/<path>/index.html.
//
// The pages keep the theme's markup; only addresses change: the site's own URL is dropped, the
// theme's files become /_theme/<path in the package>, the demo images /_theme/<demo file> (their
// sizes /_theme/<demo file>-WxH, made by the import from the original), core's and the built-in plugins' files /_core/<URL
// path> (/_core/wp-includes/…, /_core/wp-content/plugins/goocommerce/assets/…); the
// "current page" menu classes are removed so every page shares one header. Anything else the pages
// load from the site is reported and fails the run.
//
// usage: node crawl.mjs demo <base URL> <user> <password file>
//        node crawl.mjs save <base URL> <slug> <package dir> <out dir>
import fs from 'node:fs'
import path from 'node:path'

const [mode, base, ...rest] = process.argv.slice(2)
if (mode !== 'demo' && mode !== 'save') {
  console.error('usage: node crawl.mjs demo <base URL> <user> <password file> | save <base URL> <slug> <package dir> <out dir>')
  process.exit(2)
}
const host = new URL(base).host
let cookies = {}
const cookieHeader = () => Object.entries(cookies).map(([k, v]) => `${k}=${v}`).join('; ')
async function req(url, opts = {}) {
  const r = await fetch(new URL(url, base), { redirect: 'manual', ...opts, headers: { cookie: cookieHeader(), ...(opts.headers || {}) } })
  for (const c of r.headers.getSetCookie?.() ?? []) {
    const [kv] = c.split(';')
    const i = kv.indexOf('=')
    cookies[kv.slice(0, i)] = kv.slice(i + 1)
  }
  return r
}

// Log in and import the demo content.
if (mode === 'demo') {
  const [user, pwFile] = rest
  const pw = fs.readFileSync(pwFile, 'utf8').trim()
  await req('/wp-login')
  const r = await req('/wp-login', { method: 'POST', body: new URLSearchParams({ log: user, pwd: pw, rememberme: 'forever', redirect_to: '/wp-admin/', testcookie: '1' }), headers: { 'content-type': 'application/x-www-form-urlencoded' } })
  if (r.status !== 302) throw new Error('login failed: ' + r.status)
  const page = await (await req('/wp-admin/themes')).text()
  const m = page.match(/[^"'\s]*action=import-demo[^"'\s]*/)
  if (!m) throw new Error('no demo import link on the Themes screen')
  const u = m[0].replace(/\\u0026/g, '&').replace(/&amp;/g, '&')
  const d = await req(u)
  const loc = d.headers.get('location') || ''
  if (!/demo=imported/.test(loc)) throw new Error('demo import failed: ' + d.status + ' ' + loc)
  console.error('demo:', decodeURIComponent(loc.split('?')[1] || ''))
  process.exit(0)
}
const [slug, pkg, out] = rest

// The package's files by name, for the demo images.
const pkgFiles = []
;(function walk(dir) {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name)
    if (e.isDirectory()) walk(p)
    else pkgFiles.push(path.relative(pkg, p).split(path.sep).join('/'))
  }
})(pkg)
const inPkg = (rel) => pkgFiles.includes(rel)

const problems = new Set()
function themeFile(rest) {
  // A package theme serves assets/ as its root (/wp-content/themes/<slug>/style.css is assets/style.css).
  const clean = decodeURIComponent(rest.split(/[?#]/)[0])
  for (const cand of ['assets/' + clean, clean]) if (inPkg(cand)) return '/_theme/' + cand + rest.slice(rest.split(/[?#]/)[0].length)
  problems.add('theme file not in the package: ' + rest)
  return null
}
function uploadFile(rest) {
  // <year>/<month>/<slug>-<name>[-WxH].<ext> → the demo file <name>.<ext>, or its size
  // <name>-WxH.<ext> beside it, which the import makes from the original (webbuilder_themesite.go).
  const file = decodeURIComponent(rest.split(/[?#]/)[0]).split('/').pop()
  const m = file.match(/^(.*?)(-\d+x\d+)?(\.\w+)$/)
  if (m) {
    const stems = [m[1], m[1].startsWith(slug + '-') ? m[1].slice(slug.length + 1) : null].filter(Boolean)
    for (const stem of stems) {
      const hit = pkgFiles.find((p) => p.startsWith('demo/') && p.split('/').pop() === stem + m[3])
      if (hit) return '/_theme/' + hit.slice(0, hit.length - m[3].length) + (m[2] || '') + m[3]
    }
  }
  problems.add('upload not among the demo files: ' + rest)
  return null
}

const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const origin = new RegExp('(?:https?:)?//' + esc(host), 'g')
function rewrite(html) {
  let h = html.replace(origin, '')
  h = h.replace(/<link\b[^>]*\boembed\b[^>]*>\s*/g, '') // discovery links of the page on the site it was made on
  h = h.replace(/\/wp-content\/themes\/([a-z0-9-]+)\/([^"'\s)<>]+)/g, (all, s, rest) => (s === slug ? themeFile(rest) ?? all : (problems.add('other theme: ' + all), all)))
  h = h.replace(/\/wp-content\/uploads\/([^"'\s)<>]+)/g, (all, rest) => uploadFile(rest) ?? all)
  // Core's and the built-in plugins' files: the server serves them from its own copy (staticRoots).
  h = h.replace(/\/(wp-includes|wp-admin\/assets|wp-content\/plugins)\/([^"'\s)<>]+)/g, '/_core/$1/$2')
  if (process.env.STRIP_CURRENT) {
    h = h.replace(/\s(current-menu-item|current_page_item|current-menu-ancestor|current-menu-parent|current_page_parent|current_page_ancestor)\b/g, '')
    h = h.replace(/\saria-current="page"/g, '')
  }
  for (const m of h.matchAll(/["'(](\/wp-(?:content|admin)\/[^"'\s)<>]+)/g)) problems.add('site file: ' + m[1])
  return h
}

// What to save: the front page, every page and post, the 404 page.
async function list(type) {
  const out = []
  for (let p = 1; ; p++) {
    const r = await req(`/wp-json/wp/v2/${type}?per_page=100&page=${p}&_fields=link`)
    if (r.status !== 200) break
    const items = await r.json()
    out.push(...items.map((i) => new URL(i.link, base).pathname))
    if (items.length < 100) break
  }
  return out
}
const paths = ['/', ...(await list('pages')), ...(await list('posts'))]
const seen = new Set()
fs.rmSync(out, { recursive: true, force: true })
for (const p of [...paths, '/404/']) {
  if (seen.has(p)) continue
  seen.add(p)
  const is404 = p === '/404/'
  const r = await req(is404 ? '/wpgo-themesite-missing-page/' : p)
  if (r.status !== (is404 ? 404 : 200)) {
    if (r.status >= 300 && r.status < 400) continue // the front page's own address, redirects
    throw new Error(p + ': HTTP ' + r.status)
  }
  const file = is404 ? '404.html' : p === '/' ? 'index.html' : p.replace(/^\/|\/$/g, '') + '/index.html'
  fs.mkdirSync(path.dirname(path.join(out, file)), { recursive: true })
  fs.writeFileSync(path.join(out, file), rewrite(await r.text()))
  console.error(r.status, p, '→', file)
}
if (problems.size) {
  console.error('\nproblems:\n  ' + [...problems].join('\n  '))
  process.exit(1)
}
