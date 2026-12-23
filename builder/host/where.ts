/**
 * "Where should this design show?" (Round B): the simple face of the display conditions.
 *
 * - PLACES: picture cards, each a fixed set of rules (some ask for one page or post: `pick`).
 * - coverage(): which parts of a small site map a set of rules reaches ('all' | 'some' | 'none'),
 *   drawn by WhereMap in ConditionsDialog.tsx; also used to show where two templates overlap.
 * - summary(): the rules as one plain sentence.
 *
 * The rules themselves stay the contract's (conditions.ts); a rule set no card stands for is
 * "Custom" and is edited under Advanced. No React here.
 */
import { DEFAULT_CONDITIONS, type SiteBoot, type TemplateType } from './contract'
import { isAudienceRule, parseRule, ruleLabel, ruleScore } from './conditions'
import { t } from './i18n'

export type PlaceId = 'everywhere' | 'not-front' | 'front' | 'pages' | 'posts' | 'one-page' | 'one-post' | 'lists' | 'blog-home' | 'categories' | 'search' | '404' | 'products' | 'shop' | 'link'

export interface Place {
  id: PlaceId
  title: string
  text: string
  /** The rules; for a `pick` place, {id} stands for the chosen item. */
  rules: readonly string[]
  /** The place needs one page or post chosen. */
  pick?: 'pages' | 'posts'
}

/** Parts of the mini site map. */
export type Node = 'front' | 'page' | 'post' | 'list' | 'search' | '404' | 'product' | 'shop'
export type Reach = 'all' | 'some' | 'none'
export type Coverage = Record<Node, Reach>

export const NODES: readonly Node[] = ['front', 'page', 'post', 'list', 'search', '404', 'product', 'shop']

export function nodeLabel(n: Node): string {
  switch (n) {
    case 'front':
      return t('Front page')
    case 'page':
      return t('Pages')
    case 'post':
      return t('Blog posts')
    case 'list':
      return t('Blog list')
    case 'search':
      return t('Search results')
    case '404':
      return t('Page not found')
    case 'product':
      return t('Products')
    case 'shop':
      return t('Shop')
  }
}

function place(id: PlaceId): Place {
  switch (id) {
    case 'everywhere':
      return { id, title: t('Everywhere'), text: t('Every page of the site.'), rules: ['include/general'] }
    case 'not-front':
      return { id, title: t('Everywhere but the front page'), text: t('The front page keeps its own look.'), rules: ['include/general', 'exclude/singular/front_page'] }
    case 'front':
      return { id, title: t('Only the front page'), text: t('The first page visitors see.'), rules: ['include/singular/front_page'] }
    case 'pages':
      return { id, title: t('All pages'), text: t('About, Contact, Services and the other pages.'), rules: ['include/singular/page'] }
    case 'posts':
      return { id, title: t('All blog posts'), text: t('Every post you write in the blog.'), rules: ['include/singular/post'] }
    case 'one-page':
      return { id, title: t('Only one page'), text: t('Choose the page below.'), rules: ['include/singular/page/{id}'], pick: 'pages' }
    case 'one-post':
      return { id, title: t('Only one post'), text: t('Choose the post below.'), rules: ['include/singular/post/{id}'], pick: 'posts' }
    case 'lists':
      return { id, title: t('All lists of posts'), text: t('The blog page, categories, dates and search.'), rules: ['include/archive'] }
    case 'blog-home':
      return { id, title: t('Only the blog page'), text: t('The page that lists your latest posts.'), rules: ['include/archive/home'] }
    case 'categories':
      return { id, title: t('Category pages'), text: t('The list of posts in each category.'), rules: ['include/archive/category'] }
    case 'search':
      return { id, title: t('Search results'), text: t('What visitors see after a search.'), rules: ['include/archive/search'] }
    case '404':
      return { id, title: t('Page not found'), text: t('Shown when an address does not exist.'), rules: ['include/404'] }
    case 'products':
      return { id, title: t('All products'), text: t('Every product page of the shop.'), rules: ['include/singular/product'] }
    case 'shop':
      return { id, title: t('Shop and product lists'), text: t('The shop page, product categories and tags.'), rules: DEFAULT_CONDITIONS['product-archive'] ?? ['include/archive/type/product'] }
    case 'link':
      // No rule: the page that has the link prints it (internal/server/webbuilder_popup.go wbLinkedPopups).
      return { id, title: t('Only from a button or link'), text: t('It opens when a visitor clicks a button that links to it.'), rules: [] }
  }
}

const PLACES_BY_TYPE: Record<TemplateType, PlaceId[]> = {
  layout: ['everywhere', 'not-front', 'front', 'pages', 'posts', 'one-page'],
  header: ['everywhere', 'not-front', 'front', 'pages', 'posts', 'one-page'],
  footer: ['everywhere', 'not-front', 'front', 'pages', 'posts', 'one-page'],
  popup: ['everywhere', 'front', 'pages', 'posts', 'one-page', 'link'],
  'single-post': ['posts', 'one-post'],
  'single-page': ['pages', 'front', 'one-page'],
  single: [],
  'front-page': ['front'],
  archive: ['lists', 'blog-home', 'categories', 'search'],
  'search-results': ['search'],
  'error-404': ['404'],
  'single-product': ['products'],
  'product-archive': ['shop'],
}

/** The picture cards offered for a template type (a 'single' template has only Custom). */
export const placesFor = (type: TemplateType): Place[] => PLACES_BY_TYPE[type].map(place)

/** The rules of a place, with the chosen item for a `pick` place (null while none is chosen). */
export function placeRules(p: Place, id?: string): string[] | null {
  if (!p.pick) return [...p.rules]
  if (!id || !/^[1-9][0-9]{0,18}$/.test(id)) return null
  return p.rules.map((r) => r.replace('{id}', id))
}

const norm = (rules: readonly string[]) => [...new Set(rules.map((r) => r.trim()))].sort().join('\n')

/** The card a rule set stands for (with its chosen item), or null: Custom. */
export function matchPlace(type: TemplateType, rules: readonly string[]): { place: Place; id?: string } | null {
  for (const p of placesFor(type)) {
    if (!p.pick) {
      if (norm(p.rules) === norm(rules)) return { place: p }
      continue
    }
    if (rules.length !== 1) continue
    const re = new RegExp('^' + p.rules[0].replace(/[/]/g, '\\/').replace('{id}', '([1-9][0-9]{0,18})') + '$')
    const m = re.exec(rules[0].trim())
    if (m) return { place: p, id: m[1] }
  }
  return null
}

/* ---------- Coverage (the mini site map) ---------- */

const RANK: Record<Reach, number> = { none: 0, some: 1, all: 2 }
const none = (): Coverage => ({ front: 'none', page: 'none', post: 'none', list: 'none', search: 'none', '404': 'none', product: 'none', shop: 'none' })

/** Which nodes one rule (without its include/exclude) reaches. */
function reach(rule: string): Partial<Coverage> {
  const row = parseRule(rule)
  if (!row) return {}
  if (row.group === 'general') return { front: 'all', page: 'all', post: 'all', list: 'all', search: 'all', '404': 'all', product: 'all', shop: 'all' }
  if (row.group === '404') return { '404': 'all' }
  if (row.group === 'singular') {
    if (!row.sub) return { front: 'all', page: 'all', post: 'all', product: 'all' }
    if (row.sub === 'front_page') return { front: 'all' }
    const node: Node | null = row.sub === 'page' ? 'page' : row.sub === 'post' ? 'post' : row.sub === 'product' ? 'product' : null
    if (!node) return {}
    return { [node]: row.target ? 'some' : 'all' }
  }
  if (row.group === 'archive') {
    if (!row.sub) return { list: 'all', search: 'all', shop: 'all' }
    if (row.sub === 'home') return { list: 'all' }
    if (row.sub === 'search') return { search: 'all' }
    if (row.sub === 'type/product' || row.sub === 'product_cat' || row.sub === 'product_tag') return { shop: row.sub === 'type/product' && !row.target ? 'all' : 'some' }
    return { list: 'some' }
  }
  return {}
}

/** Where a rule set shows the template: include rules add, exclude rules take away. Audience rules do not place. */
export function coverage(rules: readonly string[]): Coverage {
  const out = none()
  const placed = rules.filter((r) => !isAudienceRule(r))
  for (const r of placed.filter((r) => r.trim().startsWith('include/'))) {
    for (const [n, v] of Object.entries(reach(r)) as [Node, Reach][]) if (RANK[v] > RANK[out[n]]) out[n] = v
  }
  for (const r of placed.filter((r) => r.trim().startsWith('exclude/'))) {
    for (const [n, v] of Object.entries(reach(r)) as [Node, Reach][]) {
      if (out[n] === 'none') continue
      out[n] = v === 'all' ? 'none' : 'some'
    }
  }
  return out
}

/** Nodes both rule sets reach: where two templates can compete. */
export function overlap(a: Coverage, b: Coverage): Node[] {
  return NODES.filter((n) => a[n] !== 'none' && b[n] !== 'none')
}

/**
 * "Show this design there instead": raising the priority only decides between rules of the same
 * specificity, so for each of the other template's include rules that is more specific than every
 * rule of ours reaching the same views (and that our rules already reach, so the design shows
 * nowhere new), the same rule is added to ours. With those rules and a higher priority ours wins.
 */
export function takeOverRules(ours: readonly string[], theirs: readonly string[]): string[] {
  const inc = (rs: readonly string[]) => rs.map((r) => r.trim()).filter((r) => r.startsWith('include/') && !isAudienceRule(r))
  const mine = inc(ours)
  const cov = coverage(ours)
  const out: string[] = []
  for (const r of inc(theirs)) {
    if (mine.includes(r) || out.includes(r)) continue
    const where = NODES.filter((n) => coverage([r])[n] !== 'none')
    if (!where.length || where.some((n) => cov[n] === 'none')) continue
    const best = Math.max(0, ...mine.filter((m) => overlap(coverage([m]), coverage([r])).length > 0).map(ruleScore))
    if (ruleScore(r) > best) out.push(r)
  }
  return out
}

/** The nodes worth drawing: store nodes only when the site (or a rule) has products. */
export function mapNodes(hasStore: boolean, ...covs: Coverage[]): Node[] {
  return NODES.filter((n) => (n !== 'product' && n !== 'shop') || hasStore || covs.some((c) => c[n] !== 'none'))
}

/* ---------- Plain sentence ---------- */

type Site = Pick<SiteBoot, 'postTypes' | 'taxonomies' | 'roles'>

const list = (xs: string[]) => (xs.length <= 1 ? xs.join('') : t('{a} and {b}', { a: xs.slice(0, -1).join(', '), b: xs[xs.length - 1] }))

/** "Shown on the entire site, except the front page. Only for logged-in users." */
export function summary(site: Site, rules: readonly string[], labels: Record<string, string> = {}, type?: TemplateType): string {
  const lab = (r: string) => {
    const row = parseRule(r)
    return ruleLabel(site, r.replace(/^exclude\//, 'include/'), row?.id ? labels[row.id] : undefined)
  }
  const inc = rules.filter((r) => r.startsWith('include/') && !isAudienceRule(r)).map(lab)
  const exc = rules.filter((r) => r.startsWith('exclude/') && !isAudienceRule(r)).map(lab)
  const who = rules.filter(isAudienceRule).map((r) => (r.startsWith('exclude/') ? t('not for {who}', { who: lab(r) }) : t('only for {who}', { who: lab(r) })))
  if (!rules.length && type === 'popup') return t('This popup opens only from a button or link. Select a button in a page and choose this popup as its link.')
  if (!inc.length) return t('This design is not shown anywhere yet. Choose a place above.')
  let s = t('This design is shown on: {where}.', { where: list(inc) })
  if (exc.length) s += ' ' + t('Not on: {where}.', { where: list(exc) })
  if (who.length) s += ' ' + t('Visitors: {who}.', { who: list(who) })
  return s
}
