/**
 * Theme library of the CMS host (docs/developer/web-builder-theme-library.md): the ready-made
 * full-site themes the editor can import. The server creates the templates and pages as drafts
 * (POST themes/{slug}/import); the browser draws and publishes each of them, because the snapshot is
 * rendered by the editor (contract §4); then POST themes/{slug}/finish disables the replaced templates
 * and creates the demo menus. Nothing of the theme is live until its own document is published.
 *
 * State lives in ThemeLibraryController (ThemeLibraryDialog.tsx draws it); the "Browse theme library"
 * card in the Items panel only calls open() (upstream seam, patch 0012).
 */
import type { DocState, PageSettings } from '@/builder/types'
import type { DocumentResponse, PublishRequest, PublishResponse, RenderOptions } from './contract'
import { routes } from './contract'
import { t } from './i18n'
import { buildPublishRequest, loadLiveRenderer, type RendererLoader } from './publish'
import type { RestClient } from './rest'
import { isRestError } from './rest'

/* ---------- REST shapes (web-builder/v2/themes, contract §12) ---------- */

export interface ThemePart {
  key: string
  type?: string
  label: string
}

export interface ThemeCard {
  slug: string
  name: string
  description: string
  version: string
  category?: string
  style?: string
  screenshot: string
  templates: ThemePart[]
  pages: ThemePart[]
  menus: number
  images: number
  store: boolean
  imported: boolean
  /** The version the site imported ("" / absent: unknown), and whether the library has a newer one. */
  importedVersion?: string
  update?: boolean
  /** The Pursae version the theme needs when this site is older. */
  requires?: string
  error?: string
}

export interface ThemesResponse {
  themes: ThemeCard[]
  /** Published templates the site has now, per template type. */
  existing: Record<string, number>
  /** Why the library is not available ("" when it is). */
  source: string
  /** Pursae Commerce is on (a store theme's shop links work). Absent from older servers. */
  storeOn?: boolean
}

/** One part of a theme, for the preview (GET themes/{slug}/preview). */
export interface PreviewPart {
  key: string
  /** A template type, or 'page'. */
  type: string
  label: string
  doc: DocState
}
export type PreviewDevice = 'desktop' | 'tablet' | 'mobile'

export type ImportMode = 'replace' | 'keep'

export interface ImportedPart {
  id: number
  key: string
  type?: string
  title: string
  rev: number
}

export interface ImportResponse {
  mode: ImportMode
  templates: ImportedPart[]
  pages: ImportedPart[]
  media: number
}

/** The links of one imported page or template that lead to "page not found". */
export interface BrokenLinks {
  title: string
  /** Where the part is edited. */
  edit: string
  links: string[]
}

export interface FinishResponse {
  disabled: string[]
  menus: number
  pages: string[]
  /** Absent from older servers. */
  broken?: BrokenLinks[]
}

export const themeRoutes = {
  list: () => 'web-builder/v2/themes',
  preview: (slug: string) => `web-builder/v2/themes/${encodeURIComponent(slug)}/preview`,
  import: (slug: string) => `web-builder/v2/themes/${encodeURIComponent(slug)}/import`,
  finish: (slug: string) => `web-builder/v2/themes/${encodeURIComponent(slug)}/finish`,
}

/* ---------- Controller ---------- */

export type ThemePhase = 'list' | 'preview' | 'confirm' | 'working' | 'done' | 'error'

export interface ThemeLibraryState {
  open: boolean
  loading: boolean
  /** Library problem (list could not be loaded, or no library is configured). */
  error: string
  data: ThemesResponse | null
  selected: ThemeCard | null
  phase: ThemePhase
  mode: ImportMode
  /** Keys left out of the import: 't:<template>' and 'p:<page>'. */
  skip: ReadonlySet<string>
  /** Create the theme's menus (only with the site layout or header). */
  menus: boolean
  /** Gallery filters. */
  query: string
  category: string
  view: 'all' | 'favorites' | 'recent'
  favorites: string[]
  recent: string[]
  /** Preview: the parts, the open one drawn as HTML, and the device. */
  parts: PreviewPart[] | null
  part: string
  html: { html: string; css: string } | null
  device: PreviewDevice
  /** Working: what is being done, and how far. */
  step: string
  done: number
  total: number
  /** Done: what happened. */
  result: { mode: ImportMode; published: number; kept: number; pages: number; disabled: string[]; menus: number; media: number; links: string[]; broken: BrokenLinks[] } | null
  /** Error: what went wrong. */
  message: string
}

export interface ThemeLibraryDeps {
  rest: RestClient
  boot: { links: { site: string }; rendererVersion: number; rest: { root: string } }
  loadRenderer?: RendererLoader
}

const INITIAL: ThemeLibraryState = {
  open: false,
  loading: false,
  error: '',
  data: null,
  selected: null,
  phase: 'list',
  mode: 'replace',
  skip: new Set(),
  menus: true,
  query: '',
  category: '',
  view: 'all',
  favorites: [],
  recent: [],
  parts: null,
  part: '',
  html: null,
  device: 'desktop',
  step: '',
  done: 0,
  total: 0,
  result: null,
  message: '',
}

/** The message of a failed request, with the server's own text when it sent one. */
export function errorText(e: unknown, fallback: string): string {
  if (isRestError(e) && e.message) return e.message
  return e instanceof Error && e.message ? e.message : fallback
}

/** Per-user preferences of the gallery (web-builder/v2/prefs). */
const PREF_FAVORITES = 'pursae-builder:theme-favorites'
const PREF_RECENT = 'pursae-builder:theme-recent'
const slugs = (v: unknown) => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [])

const plain = (s: string) => s.toLocaleLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')

/** The cards the gallery shows for its search, category and list. */
export function filterThemes(themes: ThemeCard[], s: Pick<ThemeLibraryState, 'query' | 'category' | 'view' | 'favorites' | 'recent'>): ThemeCard[] {
  const q = plain(s.query.trim())
  const out = themes.filter(
    (c) =>
      (!s.category || c.category === s.category) &&
      (s.view === 'all' || (s.view === 'favorites' ? s.favorites : s.recent).includes(c.slug)) &&
      (!q || plain([c.name, c.description, c.category, c.style, ...c.pages.map((p) => p.label)].filter(Boolean).join(' ')).includes(q)),
  )
  return s.view === 'recent' ? out.sort((a, b) => s.recent.indexOf(a.slug) - s.recent.indexOf(b.slug)) : out
}

/** A part as the visitor sees it: inside the theme's site layout, or between its header and footer. */
export function previewDoc(parts: PreviewPart[], key: string): DocState | null {
  const part = parts.find((p) => p.key === key)
  if (!part) return null
  if (['layout', 'header', 'footer', 'popup'].includes(part.type)) return part.doc
  const own = part.doc.sections
  const layout = parts.find((p) => p.type === 'layout')
  if (layout) return { ...layout.doc, sections: layout.doc.sections.flatMap((s) => (s.kind === 'slot' ? own : [s])) }
  const of = (type: string) => parts.find((p) => p.type === type)?.doc.sections ?? []
  return { ...part.doc, sections: [...of('header'), ...own, ...of('footer')] }
}

export class ThemeLibraryController {
  private state: ThemeLibraryState = INITIAL
  private loadSeq = 0
  private listeners = new Set<() => void>()
  private d: ThemeLibraryDeps

  constructor(deps: ThemeLibraryDeps) {
    this.d = deps
  }

  subscribe = (f: () => void) => {
    this.listeners.add(f)
    return () => {
      this.listeners.delete(f)
    }
  }
  getState = () => this.state

  /** Home URL of the site (the result's "View the site" link). */
  siteUrl = () => this.d.boot.links.site.replace(/\/+$/, '') + '/'
  /** Opens the imported design in the builder (Web Builder › Get Started, ?open=editor). */
  editorUrl = () => this.siteUrl() + 'wp-admin/themes?page=web-builder-start&open=editor'

  private set(patch: Partial<ThemeLibraryState>) {
    this.state = { ...this.state, ...patch }
    this.listeners.forEach((f) => f())
  }

  /** True while an import runs: the dialog cannot be closed (a half-finished import is resumable, but not interruptible). */
  get busy() {
    return this.state.phase === 'working'
  }

  open = () => {
    this.set({ open: true, phase: 'list', selected: null, result: null, message: '' })
    void this.load()
    void this.loadLists()
  }

  close = () => {
    if (this.busy) return
    this.set({ open: false })
  }

  /** Back from the confirmation / result to the list. */
  back = () => {
    if (this.busy) return
    this.set({ phase: 'list', selected: null, result: null, message: '' })
    void this.load()
  }

  async load() {
    const seq = ++this.loadSeq
    this.set({ loading: true, error: '' })
    try {
      const r = await this.d.rest.request<ThemesResponse>('GET', themeRoutes.list())
      if (seq !== this.loadSeq) return
      this.set({ data: r.data, loading: false, error: r.data.source || '' })
    } catch (e) {
      if (seq !== this.loadSeq) return
      this.set({ loading: false, data: null, error: errorText(e, t('The theme library could not be loaded.')) })
    }
  }

  private async loadLists() {
    try {
      const { data } = await this.d.rest.request<Record<string, unknown>>('GET', routes.prefs())
      this.set({ favorites: slugs(data?.[PREF_FAVORITES]), recent: slugs(data?.[PREF_RECENT]) })
    } catch {
      /* the gallery works without them */
    }
  }
  private saveList(key: string, value: string[]) {
    void this.d.rest.request('PUT', routes.prefs(), { json: { [key]: value } }).catch(() => {})
  }
  toggleFavorite = (slug: string) => {
    const { favorites } = this.state
    const next = favorites.includes(slug) ? favorites.filter((x) => x !== slug) : [slug, ...favorites].slice(0, 60)
    this.set({ favorites: next })
    this.saveList(PREF_FAVORITES, next)
  }
  private markRecent(slug: string) {
    const next = [slug, ...this.state.recent.filter((x) => x !== slug)].slice(0, 12)
    this.set({ recent: next })
    this.saveList(PREF_RECENT, next)
  }
  filter = (patch: Partial<Pick<ThemeLibraryState, 'query' | 'category' | 'view'>>) => this.set(patch)

  select = (card: ThemeCard) => {
    this.set({ selected: card, phase: 'confirm', mode: 'replace', message: '', skip: new Set(), menus: true })
    this.markRecent(card.slug)
  }

  /** Opens the preview of a theme: its parts, drawn like the site would show them. Nothing is imported. */
  preview = async (card: ThemeCard) => {
    this.set({ selected: card, phase: 'preview', parts: null, part: '', html: null, message: '' })
    this.markRecent(card.slug)
    try {
      const { data } = await this.d.rest.request<{ parts: PreviewPart[] }>('GET', themeRoutes.preview(card.slug))
      if (this.state.selected !== card || this.state.phase !== 'preview') return
      this.set({ parts: data.parts })
      const first = data.parts.find((p) => p.type === 'front-page') ?? data.parts[0]
      if (first) await this.showPart(first.key)
      else this.set({ message: t('The preview could not be loaded.') })
    } catch (e) {
      if (this.state.selected === card) this.set({ message: errorText(e, t('The preview could not be loaded.')) })
    }
  }
  setDevice = (device: PreviewDevice) => this.set({ device })
  showPart = async (key: string) => {
    const { parts, selected } = this.state
    const doc = parts && previewDoc(parts, key)
    if (!doc) return
    this.set({ part: key, html: null, message: '' })
    try {
      const live = await (this.d.loadRenderer ?? loadLiveRenderer)()
      const { html, css } = await live.renderStaticAsync(doc, { postId: 0, formAction: () => '#', siteUrl: this.d.boot.links.site.replace(/\/+$/, '') })
      if (this.state.part === key && this.state.selected === selected) this.set({ html: { html, css } })
    } catch (e) {
      if (this.state.part === key) this.set({ message: errorText(e, t('The preview could not be loaded.')) })
    }
  }
  setMode = (mode: ImportMode) => this.set({ mode })
  setMenus = (menus: boolean) => this.set({ menus })
  /** Takes a part ('t:<key>' or 'p:<key>') into the import or leaves it out. */
  togglePart = (id: string, on: boolean) => {
    const skip = new Set(this.state.skip)
    if (on) skip.delete(id)
    else skip.add(id)
    this.set({ skip })
  }
  /** The keys the import takes. */
  chosen(card: ThemeCard | null = this.state.selected): { templates: string[]; pages: string[] } {
    const { skip } = this.state
    return { templates: (card?.templates ?? []).filter((p) => !skip.has('t:' + p.key)).map((p) => p.key), pages: (card?.pages ?? []).filter((p) => !skip.has('p:' + p.key)).map((p) => p.key) }
  }

  /**
   * Types the theme provides that the site already has published templates for. A theme's site
   * layout draws the header and the footer, so the site's Header and Footer templates count too
   * (the server disables them on replace).
   */
  conflicts(card: ThemeCard | null = this.state.selected): { type: string; label: string; count: number }[] {
    if (!card || !this.state.data) return []
    const seen = new Set<string>()
    const out: { type: string; label: string; count: number }[] = []
    const add = (type: string, label: string) => {
      const n = this.state.data?.existing[type] ?? 0
      if (n > 0 && !seen.has(type)) {
        seen.add(type)
        out.push({ type, label, count: n })
      }
    }
    for (const p of card.templates) {
      if (!p.type || this.state.skip.has('t:' + p.key)) continue
      add(p.type, p.label)
      if (p.type === 'layout') {
        add('header', 'Header')
        add('footer', 'Footer')
      }
    }
    return out
  }

  /** Imports the selected theme. Resolves when it is over (done or error shown in the state). */
  run = async () => {
    const card = this.state.selected
    if (!card || this.busy) return
    const { mode, skip } = this.state
    const parts = this.chosen(card)
    if (!parts.templates.length && !parts.pages.length) return
    const menus = this.state.menus && mode === 'replace' && card.menus > 0
    const rest = this.d.rest
    const publishNow = mode === 'replace'
    this.set({ phase: 'working', step: t('Creating the templates…'), done: 0, total: 1, message: '', result: null })
    let imported: ImportResponse
    try {
      imported = (await rest.request<ImportResponse>('POST', themeRoutes.import(card.slug), { json: { mode, pages: parts.pages.length > 0, ...(skip.size ? { parts } : {}) } })).data
    } catch (e) {
      this.set({ phase: 'error', message: errorText(e, t('The theme could not be imported.')) })
      return
    }
    const todo = [...(publishNow ? imported.templates : []), ...imported.pages]
    this.set({ total: todo.length + 1, done: 1 })
    try {
      const live = await (this.d.loadRenderer ?? loadLiveRenderer)()
      let n = 1
      for (const part of todo) {
        this.set({ step: t('Publishing “{name}”…', { name: part.title }), done: n })
        await this.publishPart(live, part)
        n++
      }
      this.set({ step: t('Finishing…'), done: n })
      const fin = (await rest.request<FinishResponse>('POST', themeRoutes.finish(card.slug), { json: { mode, templates: publishNow ? imported.templates.map((p) => p.id) : [], pages: imported.pages.map((p) => p.id), menus } })).data
      this.set({
        phase: 'done',
        done: todo.length + 1,
        result: {
          mode,
          published: publishNow ? imported.templates.length : 0,
          kept: publishNow ? 0 : imported.templates.length,
          pages: imported.pages.length,
          disabled: fin.disabled,
          menus: fin.menus,
          media: imported.media,
          links: fin.pages,
          broken: fin.broken ?? [],
        },
      })
    } catch (e) {
      this.set({ phase: 'error', message: errorText(e, t('The theme could not be imported.')) })
    }
  }

  private async publishPart(live: { renderStaticAsync(doc: DocState, opts: RenderOptions): Promise<import('./contract').RenderResult> }, part: ImportedPart) {
    const { rest, boot } = this.d
    const doc = (await rest.request<DocumentResponse>('GET', routes.document(part.id))).data
    if (!doc.doc) throw new Error(t('“{name}” has no design.', { name: part.title }))
    const opts: RenderOptions = {
      postId: part.id,
      formAction: (sectionId: string) => boot.rest.root + routes.form(part.id, sectionId),
      siteUrl: boot.links.site.replace(/\/+$/, ''),
    }
    const render = await live.renderStaticAsync(doc.doc, opts)
    if (render.renderer !== boot.rendererVersion) throw new Error(t('This editor is out of date. Reload it and try again.'))
    const page: PageSettings = { ...doc.page, title: part.title }
    const body: PublishRequest = buildPublishRequest({ doc: doc.doc, page }, render, { baseRev: part.rev, status: 'publish', reattach: false })
    await rest.request<PublishResponse>('POST', routes.publish(part.id), { json: body })
  }
}
