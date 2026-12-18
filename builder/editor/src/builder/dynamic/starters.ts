/**
 * Starter designs of Theme Builder templates (contract §11.2): the editor loads one when a
 * template's doc is empty (starterDoc, template mode); the fixtures render them too. Document
 * content, so plain English and not translated.
 */
import { createLayout, createSection, defaultBox, initialDoc, uid } from '../data'
import type { DocState, DynSettings, DynWidget, Section } from '../types'
import { dynDefaults } from './model'
import { t } from '../i18n'
import type { StarterId, TemplateType } from './types'

export type { StarterId } from './types'
export const STARTER_IDS = ['blank', 'layout', 'header', 'footer', 'single', 'archive', 'search', 'product', 'product-archive'] as const satisfies readonly StarterId[]

/** The starter a template type gets when the host names none (contract DEFAULT_STARTERS). */
export const DEFAULT_STARTER: Record<TemplateType, StarterId> = {
  layout: 'layout',
  header: 'header',
  footer: 'footer',
  'single-post': 'single',
  'single-page': 'single',
  single: 'single',
  'front-page': 'blank',
  archive: 'archive',
  'search-results': 'search',
  'error-404': 'blank',
  'single-product': 'product',
  'product-archive': 'product-archive',
  popup: 'blank',
}

/** A boxed one-column grid of dynamic widgets, top to bottom. */
function stack(cells: [DynWidget, DynSettings?][], o: { width?: number; padT?: number; padB?: number; gap?: number } = {}): Section {
  const s = createLayout('grid', 'g3r')
  s.name = 'Content'
  s.items = cells.map(([w, dyn]) => ({ id: uid('c'), title: w, text: '', dyn: { ...dynDefaults(w), ...dyn } }))
  // Side padding of a ready-made section's content (W: 40px on wide screens), so stacks line up with loops.
  const pad = { t: o.padT ?? 64, r: 40, b: o.padB ?? 64, l: 40 }
  s.box = { ...defaultBox(s), gridCols: 1, gridRows: s.items.length, width: o.width ?? 760, gapX: 16, gapY: o.gap ?? 20, padding: pad }
  return s
}

function header(): Section[] {
  // brand is passed here: DEFAULTS' t('Your site') ran at import, before ssr.ts set the site's locale.
  const nav = createSection('nav', { menu: 'primary', logoSource: 'site', brand: t('Your site'), primary: t('Contact us') })
  nav.name = 'Header'
  return [nav]
}

function footer(): Section[] {
  const f = createSection('footer', { menu: 'footer', logoSource: 'site', brand: t('Your site'), note: '' })
  f.name = 'Footer'
  const legal = stack([['copyright']], { width: 1160, padT: 0, padB: 32 })
  legal.name = 'Copyright'
  legal.style = { ...legal.style, palette: f.style.palette }
  return [f, legal]
}

/** A site layout: the header, the page's slot, the footer (contract §11.12). */
function layout(): Section[] {
  const slot = createSection('slot')
  slot.name = 'Page content'
  return [...header(), slot, ...footer()]
}

// Visitor-facing starter text is written in the editor's language (or the site's, from the
// server: ssr.ts __wbStarter); section names stay English labels (patch 0027) and are translated
// where they are shown (starterName).

/** The editor-language label for a name a starter gave its section; any other name as it is. */
export function starterName(name: string): string {
  switch (name) {
    case 'Header':
      return t('Header')
    case 'Footer':
      return t('Footer')
    case 'Copyright':
      return t('Copyright')
    case 'Page content':
      return t('Page content')
    case 'Content':
      return t('Content')
    case 'Post header':
      return t('Post header')
    case 'Product':
      return t('Product')
    case 'Notices':
      return t('Notices')
    case 'Details':
      return t('Details')
    case 'Archive header':
      return t('Archive header')
    case 'Products':
      return t('Products')
  }
  return name
}

/**
 * An article header: the title and what sits right under it, close together, above the body.
 * The body stack starts with no top padding so the header's bottom padding is the only gap.
 */
function postHeader(cells: [DynWidget, DynSettings?][]): Section {
  const s = stack(cells, { padB: 32, gap: 12 })
  s.name = 'Post header'
  return s
}

function postBody(cells: [DynWidget, DynSettings?][]): Section {
  return stack(cells, { padT: 0, gap: 32 })
}

/** A page has no meta line, terms, author box or post navigation. */
function singlePage(): Section[] {
  return [postHeader([['post-title', { tag: 'h1' }]]), postBody([['post-image', { size: 'large', ratio: 1.78 }], ['post-content'], ['post-comments']])]
}

function single(): Section[] {
  return [
    postHeader([
      ['post-title', { tag: 'h1' }],
      ['post-meta', { fields: ['date', 'author', 'comments'] }],
    ]),
    postBody([
      ['post-image', { size: 'large', ratio: 1.78 }],
      ['post-content'],
      ['post-terms', { prefix: t('Filed under') }],
      ['author-box'],
      ['post-nav'],
      ['post-comments'],
    ]),
  ]
}

function loop(empty: string): Section {
  const l = createSection('loop', { source: 'main', pagination: 'numbers', empty })
  l.box = { ...defaultBox(l), padding: { t: 16, r: 0, b: 96, l: 0 } }
  return l
}

function archive(): Section[] {
  return [stack([['archive-title', { tag: 'h1' }], ['archive-desc']], { width: 1160, padB: 24, gap: 12 }), loop(t('No posts yet.'))]
}

function search(): Section[] {
  return [
    stack([['search-query', { tag: 'h1', prefix: t('Search results for:') }], ['search-form']], { width: 1160, padB: 24, gap: 16 }),
    loop(t('Nothing matched your search. Try different words.')),
  ]
}

/** A nested one-column grid of widgets (a cell of a two-column layout). */
function column(cells: [DynWidget, DynSettings?][], gap: number): Section {
  const s = createLayout('grid', 'g3r', { nested: true })
  s.items = cells.map(([w, dyn]) => ({ id: uid('c'), title: w, text: '', dyn: { ...dynDefaults(w), ...dyn } }))
  s.box = { ...defaultBox(s), ...s.box, gridCols: 1, gridRows: s.items.length, gapX: gap, gapY: gap }
  return s
}

/** A single product: the images beside the summary, then the tabs, upsells and related products. */
function product(): Section[] {
  const top = createLayout('grid', 'g3r')
  top.name = 'Product'
  const images = column([['shop-breadcrumb'], ['product-images']], 16)
  const summary = column([['product-sale-badge'], ['product-title', { tag: 'h1' }], ['product-rating'], ['product-price'], ['product-short-desc'], ['product-add-to-cart'], ['product-meta']], 14)
  top.items = [
    { id: uid('c'), title: 'layout', text: '', sub: images },
    { id: uid('c'), title: 'layout', text: '', sub: summary },
  ]
  top.box = { ...defaultBox(top), gridCols: 2, gridRows: 1, width: 1160, gapX: 48, gapY: 32, stackMobile: true, padding: { t: 48, r: 40, b: 32, l: 40 } }
  const notices = stack([['shop-notices']], { width: 1160, padT: 24, padB: 0 })
  notices.name = 'Notices'
  const more = stack([['product-tabs'], ['product-upsells'], ['product-related']], { width: 1160, padT: 16, padB: 96, gap: 48 })
  more.name = 'Details'
  return [notices, top, more]
}

/** The shop and product categories: the title and description above the store's own product grid. */
function productArchive(): Section[] {
  const head = stack([['shop-breadcrumb'], ['shop-archive-title', { tag: 'h1' }], ['shop-archive-desc']], { width: 1160, padB: 24, gap: 12 })
  head.name = 'Archive header'
  const grid = stack([['shop-archive-products']], { width: 1160, padT: 0, padB: 96 })
  grid.name = 'Products'
  return [head, grid]
}

/**
 * The sections of a starter (fresh ids on every call). `type` adapts a starter to the template
 * type it is loaded for: 'single' on a Single Page template leaves out the post-only widgets.
 */
export function starterSections(id: StarterId, type?: TemplateType): Section[] {
  switch (id) {
    case 'layout':
      return layout()
    case 'header':
      return header()
    case 'footer':
      return footer()
    case 'single':
      return type === 'single-page' ? singlePage() : single()
    case 'archive':
      return archive()
    case 'search':
      return search()
    case 'product':
      return product()
    case 'product-archive':
      return productArchive()
    default:
      return []
  }
}

/** A template's first doc: its starter (else the type's default) with the default site settings. */
export function starterDoc(type: TemplateType, starter?: StarterId | string): DocState {
  const id = (STARTER_IDS as readonly string[]).includes(starter ?? '') ? (starter as StarterId) : (DEFAULT_STARTER[type] ?? 'blank')
  return { site: { ...initialDoc.site }, sections: starterSections(id, type) }
}
