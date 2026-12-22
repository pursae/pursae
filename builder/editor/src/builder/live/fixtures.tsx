/*
 * Node-only fixture export and checks for the static renderer (not part of any bundle).
 *   node fixtures.mjs <out-dir> <site.css>
 * Writes <name>.doc.json (the DocState) and <name>.render.json (its RenderResult) for every case, and fails
 * on any exception or contract violation: editor attributes, inline opacity:0, <style>/<script> in the
 * markup, width-range classes missing from the site stylesheet.
 */
import './seed'
import fs from 'node:fs'
import path from 'node:path'
import { KINDS, createLayout, createSection, defaultBox, initialDoc, uid } from '../data'
import { historyReducer, initHistory } from '../store'
import type { DocAction } from '../store'
import type { DocState, Section, SectionKind } from '../types'
import { LIBRARY, createVariantSection } from '../variants'
import { renderStatic, type RenderResult } from './renderStatic'
import { nativeLocalKeys } from '../localStyles'
import { DYN_WIDGETS } from '../dynamic/model'
import { SAMPLE_DYNAMIC } from '../dynamic/sample'
import { starterSections } from '../dynamic/starters'
import type { DynSettings, DynWidget } from '../types'

const POST = 42
const SITE = 'https://example.com'
const opts = { postId: POST, siteUrl: SITE, formAction: (id: string) => `${SITE}/wp-json/web-builder/v2/forms/${POST}/${encodeURIComponent(id)}` }

const site = initialDoc.site
const cases: [string, DocState][] = []

cases.push(['initial', initialDoc])
// The Theme Builder loop has its own fixtures (dynamic-*).
cases.push(['kinds', { site, sections: (Object.keys(KINDS) as SectionKind[]).filter((k) => k !== 'loop' && k !== 'code' && k !== 'slot').map((k) => createSection(k)) }])
for (const kv of LIBRARY) {
  const sections = kv.variants.filter((v) => v.C).map((v) => createVariantSection(kv.kind, v.id))
  if (sections.length) cases.push([`variants-${kv.kind}`, { site, sections }])
}

/** Flexbox + grid layouts with every cell type, a nested container (hidden on mobile, own CSS). */
function layoutDoc(): DocState {
  let h = initHistory({ site, sections: [createLayout('flex', '33-33-33'), createLayout('grid', 'g-2x2')] })
  const act = (a: unknown) => (h = historyReducer(h, a as DocAction))
  const [a, g] = h.entries[0].doc.sections
  const types = ['heading', 'text', 'button', 'image'] as const
  a.items.forEach((it, i) => act({ type: 'cell', id: a.id, itemId: it.id, cell: i === 2 ? 'layout' : types[i] }))
  g.items.forEach((it, i) => act({ type: 'cell', id: g.id, itemId: it.id, cell: types[i % 4] }))
  const doc = h.entries[h.cursor].doc
  const nested = doc.sections[0].items.find((i) => i.sub)?.sub
  if (nested) nested.style = { ...nested.style, hideOn: ['mobile'], css: 'selector { outline: 1px solid var(--line); }' }
  return doc
}
cases.push(['layout', layoutDoc()])

/** Every runtime behaviour, per-device and per-element visibility, motion, links and custom CSS. */
function behavioursDoc(): DocState {
  const variant = (kind: SectionKind, id: string) => createVariantSection(kind, id)
  const nav = createSection('nav')
  const hero = createSection('hero')
  const features = createSection('features')
  const faq = createSection('faq')
  const steps = createSection('steps')
  const html = createSection('html')
  const form = createSection('form')
  const cta = createSection('cta')
  nav.items = nav.items.map((it, i) => ({ ...it, href: ['#' + features.id, 'https://example.org/docs', 'mailto:hello@example.com', '/pricing'][i % 4] }))
  nav.style = { ...nav.style, motion: { sticky: true } }
  hero.content = { ...hero.content, primaryHref: '#' + form.id, secondaryHref: 'https://example.org/' }
  hero.style = { ...hero.style, motion: { entrance: 'fade-up', stagger: true, staggerDelay: 120, parallax: 30, parallaxTarget: 'bg' } }
  hero.bg = { ...hero.bg, decor: 'rings', decorAnim: 'spin' }
  const [f0, f1] = features.items
  features.style = { ...features.style, motion: { entrance: 'zoom-in', duration: 900, easing: 'spring', repeat: true, hover: 'lift', hoverTarget: 'items' } }
  features.els = {
    [`items.${f0.id}.title`]: { motion: { entrance: 'blur', delay: 200 } },
    [`items.${f1.id}.text`]: { hide: true },
    body: { removed: true },
  }
  steps.style = { ...steps.style, hideOn: ['mobile', 'tablet'], cssId: 'how-it-works', css: 'selector h3 { letter-spacing: -0.01em; }', motion: { scrollFade: true, scrollScale: true } }
  cta.style = { ...cta.style, hideOn: ['desktop'], palette: 'dark' }
  return {
    site,
    sections: [variant('banner', 'dismiss'), nav, hero, features, steps, faq, variant('nav', 'mega'), html, form, variant('form', 'booking'), variant('form', 'newsletter'), cta],
  }
}
cases.push(['behaviours', behavioursDoc()])

/* ---------- Theme Builder (patch 0008): placeholders, plus a <name>.sample.json filled with SAMPLE_DYNAMIC ---------- */

/** Every dynamic widget in a grid, each also with its other settings (links, tags, empty texts, menu layouts). */
function widgetsDoc(): DocState {
  const cell = (w: DynWidget, dyn?: DynSettings) => ({ id: uid('c'), title: w, text: '', dyn: { ...dyn } })
  const grid = (name: string, items: ReturnType<typeof cell>[]) => {
    const g = createLayout('grid', 'g2x2')
    g.name = name
    g.items = items
    g.box = { ...defaultBox(g), gridCols: 2, gridRows: Math.ceil(items.length / 2) }
    return g
  }
  const all = grid('Widgets', DYN_WIDGETS.map((w) => cell(w)))
  const variants = grid('Widget settings', [
    cell('site-title', { tag: 'h2', link: false }),
    cell('site-logo', { link: false }),
    cell('post-title', { tag: 'h2', link: true }),
    cell('post-image', { size: 'thumbnail', ratio: 1, link: true }),
    cell('post-excerpt', { words: 8, empty: 'No excerpt.' }),
    cell('post-meta', { fields: ['modified', 'terms', 'author'], sep: '/', tax: 'post_tag', format: 'j M Y' }),
    cell('post-date', { format: 'l, F jS', prefix: 'Posted on' }),
    cell('post-terms', { tax: 'post_tag', sep: ' · ', prefix: 'Tags:', empty: 'Untagged' }),
    cell('post-author', { link: false, prefix: 'By' }),
    cell('archive-desc', { empty: 'No description.' }),
    cell('custom-field', { field: 'price', as: 'text', tag: 'h3', prefix: 'From', suffix: 'EUR', empty: 'Ask us' }),
    cell('custom-field', { field: 'photo', as: 'image', ratio: 1.5 }),
    cell('custom-field', { field: 'site', as: 'button', button: 'Visit' }),
    cell('custom-field', { field: 'body', as: 'html' }),
    cell('dual-heading', { text: 'Design that', accent: 'works', sub: 'A short line.', tag: 'h2' }),
    cell('dual-button', { rows: [{ title: 'Start', href: '/start/' }, { title: 'More', href: '#more' }] }),
    cell('team', { rows: [{ title: 'Ada', text: 'Engineer', href: '/ada/' }, { title: 'Grace', text: 'Researcher' }] }),
    cell('counter', { value: 1234567, sep: ',', accent: '+', text: 'Visitors' }),
    cell('circle-progress', { value: 75, max: 100, accent: '%', text: 'Done' }),
    cell('star-rating', { value: 4.5, max: 5, text: 'Reviews' }),
    cell('social-share', { text: 'Share', networks: ['facebook', 'x', 'linkedin', 'whatsapp', 'telegram', 'pinterest', 'reddit', 'email'] }),
    cell('before-after', { rows: [{ title: 'Before' }, { title: 'After' }], ratio: 1.5 }),
    cell('toc', { text: 'On this page', max: 3 }),
    cell('flip-box', { rows: [{ title: 'Front', text: 'Turn me' }, { title: 'Back', text: 'Details', href: '/more/' }] }),
    cell('data-table', { text: 'Plans', table: 'Plan | Users\nStarter | 1\nTeam | 10' }),
    cell('icon-box', { icon: 'star', hover: 'fill', rows: [{ title: 'Box', text: 'Text', href: '/box/' }] }),
    cell('toggle', { rows: [{ title: 'Question', text: 'Answer' }] }),
    cell('logo-carousel', { columns: 4, autoplay: 4, rows: [{ title: 'One' }, { title: 'Two', href: '/two/' }] }),
    cell('content-carousel', { columns: 3, rows: [{ title: 'Slide', text: 'Text', href: '/s/' }] }),
    cell('breadcrumbs', { sep: '›' }),
    cell('plugin-widget', { plugin: 'ui-demo/badge', settings: { text: 'Hi', loud: true } }),
    cell('nav-menu', { location: 'footer', menuLayout: 'column' }),
    cell('nav-menu', { location: 'primary', menuLayout: 'burger' }),
    cell('nav-menu', { location: 'primary', menuLayout: 'row', burgerAt: 1024 }),
    cell('search-form', { placeholder: 'Find a post', button: '' }),
  ])
  return { site, sections: [all, variants] }
}

/** Every nav and footer design bound to a menu location and the site logo. */
function boundDoc(kind: 'nav' | 'footer'): DocState {
  const kv = LIBRARY.find((k) => k.kind === kind)!
  const sections = kv.variants
    .filter((v) => v.C)
    .map((v) => {
      const sec = createVariantSection(kind, v.id)
      return { ...sec, content: { ...sec.content, menu: kind === 'nav' ? 'primary' : 'footer', logoSource: 'site' } }
    })
  return { site, sections }
}

/** A loop of each source and pagination, with the default card. */
function loopsDoc(): DocState {
  const loop = (content: Record<string, string>) => createSection('loop', content)
  const custom = loop({ source: 'query', perPage: '4', orderBy: 'title', order: 'asc', terms: 'category:3', exclude: 'current', empty: 'Nothing here yet.' })
  custom.grid = { cols: 4, colsT: 2, colsM: 1, gapX: 16, gapY: 24 }
  return { site, sections: [loop({ source: 'main', pagination: 'numbers', empty: 'No posts.' }), loop({ source: 'main', pagination: 'prev-next', view: 'list' }), loop({ source: 'query', view: 'carousel' }), loop({ source: 'query', view: 'timeline' }), custom, loop({ source: 'related', perPage: '3', pagination: 'none' })] }
}

/** Local styles on builder sections (patch 0043): devices and states on a hero and a features section (a valid doc). */
function localDoc(): DocState {
  const hero = createSection('hero')
  const features = createSection('features')
  hero.local = {
    title: {
      v: [
        { bp: '', st: '', p: { 'letter-spacing': '-0.02em', color: 'var(--wb-color-primary, #0f172a)' } },
        { bp: 'tablet', st: '', p: { 'font-size': 'clamp(28px, 5vw, 44px)' } },
        { bp: 'mobile', st: '', p: { 'font-size': '28px', 'text-align': 'left' } },
        { bp: '', st: 'hover', p: { color: '#2f4bd8' } },
      ],
    },
  }
  features.local = { title: { v: [{ bp: '', st: '', p: { 'margin-bottom': '48px' } }] } }
  return { site, sections: [hero, features] }
}

/** Ready-made sections in container cells (patch 0045): a hero and an FAQ side by side, a form below. */
function nestedDoc(): DocState {
  const outer = createLayout('flex', '50-50')
  const hero = createSection('hero')
  const faq = createSection('faq')
  const form = createSection('form')
  hero.local = { title: { v: [{ bp: 'mobile', st: '', p: { 'font-size': '30px' } }] } }
  outer.items = outer.items.map((it, i) => ({ ...it, title: 'layout', text: '', sub: i === 0 ? hero : faq }))
  const below = createLayout('flex', 'col')
  below.items = below.items.map((it, i) => (i === 0 ? { ...it, title: 'layout', text: '', sub: form } : it))
  return { site, sections: [outer, below] }
}

const dynamicCases: [string, DocState][] = [
  ['dynamic-header', { site, sections: starterSections('header') }],
  ['dynamic-footer', { site, sections: starterSections('footer') }],
  ['dynamic-single', { site, sections: starterSections('single') }],
  ['dynamic-single-page', { site, sections: starterSections('single', 'single-page') }],
  ['dynamic-archive', { site, sections: starterSections('archive') }],
  ['dynamic-search', { site, sections: starterSections('search') }],
  ['dynamic-widgets', widgetsDoc()],
  ['dynamic-loops', loopsDoc()],
  ['dynamic-navs', boundDoc('nav')],
  ['dynamic-footers', boundDoc('footer')],
]
cases.push(...dynamicCases)
// Last: its sections take uids after every earlier case, which keeps their fixtures unchanged.
cases.push(['local', localDoc()])
// Patch 0045: ready-made sections as widgets in container cells (after 'local', for the same reason).
cases.push(['nested-widgets', nestedDoc()])
// Patch 0048: a site layout (header, the page's slot, footer), after the rest for the same reason.
const layoutCase: [string, DocState] = ['dynamic-layout', { site, sections: starterSections('layout') }]
cases.push(layoutCase)
const dynamicNames = new Set([...dynamicCases, layoutCase].map(([n]) => n))

/** Sample values that must never reach a published snapshot (placeholders only, contract §11.5). */
const SAMPLE_ONLY = [...SAMPLE_DYNAMIC.posts.map((p) => p.title), SAMPLE_DYNAMIC.posts[0].author.name, SAMPLE_DYNAMIC.site.tagline, SAMPLE_DYNAMIC.view.archiveTitle]

/* ---------- Checks ---------- */
const cssEscape = (v: string) =>
  v.replace(/[^A-Za-z0-9_-]/g, (c) => `\\${c}`).replace(/^([0-9])/, (d) => `\\3${d} `)

function check(name: string, r: RenderResult, siteCss: string): string[] {
  const bad: string[] = []
  // The html section's sandboxed srcdoc is the author's own (escaped) document; check the page markup only.
  const h = r.html.replace(/ srcdoc="[^"]*"/gi, ' srcdoc=""')
  if (!/^<div class="wb-page[ "]/.test(h) || !h.includes(' data-wb-root=""')) bad.push('root element')
  const editorAttr = h.match(/ data-(?!wb-)[A-Za-z0-9_.:-]+=/g)
  if (editorAttr) bad.push(`editor attributes: ${[...new Set(editorAttr)].join(' ')}`)
  if (/opacity:0(?![.\d])/.test(h)) bad.push('inline opacity:0')
  if (/<(style|script|link|meta)[\s>]/i.test(h)) bad.push('style/script/link/meta element')
  if (/ (?:on[a-z]+|contenteditable|spellcheck|draggable)=/i.test(h)) bad.push('event handler or editing attribute')
  for (const c of r.classes) if (/^@(?:min|max)-\[/.test(c) && !siteCss.includes(`.${cssEscape(c)}`)) bad.push(`class ${c} missing from site.css`)
  return bad.map((b) => `${name}: ${b}`)
}

const out = process.argv[2]
const siteCss = process.argv[3] ? fs.readFileSync(process.argv[3], 'utf8') : ''
if (!out) throw new Error('usage: fixtures <out-dir> [site.css]')
fs.rmSync(out, { recursive: true, force: true })
fs.mkdirSync(out, { recursive: true })
const problems: string[] = []
let bytes = 0
for (const [name, doc] of cases) {
  let r: RenderResult
  try {
    r = renderStatic(doc, opts)
  } catch (e) {
    problems.push(`${name}: ${(e as Error).stack ?? e}`)
    continue
  }
  if (siteCss) problems.push(...check(name, r, siteCss))
  // Every element with local styles keeps data-wb-el and gets its rule (patch 0043).
  for (const sec of doc.sections)
    for (const k of nativeLocalKeys(sec)) {
      const key = `${sec.id}:${k}`
      if (!r.html.includes(` data-wb-el="${key}"`)) problems.push(`${name}: ${key} lost data-wb-el`)
      if (!r.css.includes(`[data-wb-el="${key}"]:not(#_):not(#_)`)) problems.push(`${name}: no local rule for ${key}`)
    }
  const json = JSON.stringify(r) + '\n'
  bytes += json.length
  fs.writeFileSync(path.join(out, `${name}.doc.json`), JSON.stringify(doc) + '\n')
  fs.writeFileSync(path.join(out, `${name}.render.json`), json)
  if (!dynamicNames.has(name)) continue
  // Placeholders only; the parity suite compares the editor with the snapshot filled like the server would.
  for (const v of SAMPLE_ONLY) if (r.html.includes(v)) problems.push(`${name}: sample value ${JSON.stringify(v)} in the snapshot`)
  if (!/ data-wb-(slot|loop|menu-loc)=/.test(r.html)) problems.push(`${name}: no placeholders`)
  let filled: RenderResult
  try {
    filled = renderStatic(doc, { ...opts, sample: SAMPLE_DYNAMIC })
  } catch (e) {
    problems.push(`${name} (sample): ${(e as Error).stack ?? e}`)
    continue
  }
  if (siteCss) problems.push(...check(`${name} (sample)`, filled, siteCss))
  if (/ data-wb-(slot|if|if-not|menu-loc)=/.test(filled.html)) problems.push(`${name} (sample): placeholder left in the filled snapshot`)
  fs.writeFileSync(path.join(out, `${name}.sample.json`), JSON.stringify(filled) + '\n')
}
const count = (sections: Section[]) => sections.length
console.log(`[web-builder] fixtures: ${cases.length} docs, ${cases.reduce((n, [, d]) => n + count(d.sections), 0)} sections, ${(bytes / 1024).toFixed(0)} KB of render JSON → ${out}`)
if (problems.length) {
  console.error(problems.join('\n'))
  process.exit(1)
}
