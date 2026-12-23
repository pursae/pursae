/**
 * Publish flow of the CMS host (docs/developer/web-builder-contract.md §3.1, §4):
 * live renderStatic snapshot → PublishRequest → POST documents/{id}/publish, with the 409 flows
 * (rev conflict, detached page, lock, API mismatch) asked through the host UI.
 *
 * The renderer (upstream src/builder/live/renderStatic, patch 0002) is loaded lazily: it pulls in
 * react-dom/server, which the editor only needs when the user publishes.
 */
import type { DocState, PageSettings } from '@/builder/types'
import { ERR, LIMITS, routes, type Boot, type LockResponse, type PublishRequest, type PublishResponse, type PublishStatus, type RenderOptions, type RenderResult, type Stripped } from './contract'
import { isRestError, type RestClient } from './rest'
import type { HostSession, HostUi } from './cms-host'
import { t } from './i18n'
import { tn } from './notices-tr'

/** Server-render answers of a publish (internal/server/webbuilder_ssr.go, wbRESTPublish): busy or a failed render, both worth a retry. */
const SERVER_RENDER_ERRORS = new Set(['wb_server_render_failed'])

export interface LiveRenderer {
  renderStaticAsync(doc: DocState, opts: RenderOptions): Promise<RenderResult>
}

export type RendererLoader = () => Promise<LiveRenderer>

/** The real renderer: a separate chunk, fetched on the first publish. */
export const loadLiveRenderer: RendererLoader = () => import('@/builder/live/renderStatic')

export interface PublishContext {
  boot: Boot
  rest: RestClient
  ui: HostUi
  session: HostSession
  loadRenderer: RendererLoader
  /** Leaves the editor (navigation); injectable for tests. */
  navigate(url: string): void
  reload(): void
  /**
   * Template mode: the "Preview as" front URL, shown instead of the publish answer's permalink (a
   * template has no page of its own).
   */
  previewUrl?: () => string
  /** Scheduled publish (ScheduleController.pending): the RFC 3339 date, "" = publish now. */
  scheduleAt?: () => string
  /** Told the status and date the server stored (ScheduleController.published). */
  onPublished?: (status: string, date?: string) => void
}

export interface PublishOutcome {
  message: string
  permalink: string
  rev: number
  status: string
  stripped: Stripped[]
}

/** Thrown when the user cancels a publish prompt; the message is shown as a toast. */
export class PublishCancelled extends Error {
  constructor(message = tn('Publishing cancelled')) {
    super(message)
    this.name = 'PublishCancelled'
  }
}

export function renderOptions(boot: Boot): RenderOptions {
  const postId = boot.document.postId
  return {
    postId,
    formAction: (sectionId: string) => boot.rest.root + routes.form(postId, sectionId),
    siteUrl: boot.links.site.replace(/\/+$/, ''),
  }
}

/**
 * Status a publish asks for: private pages stay private; a schedule date (ScheduleController) asks
 * for future; the server turns it into pending without caps.publish.
 */
export function publishStatus(boot: Boot, scheduleAt = ''): PublishStatus {
  if (boot.document.status === 'private') return 'private'
  return scheduleAt && !boot.template ? 'future' : 'publish'
}

/**
 * The PublishRequest body. `utilityCss` stays empty: the per-release site stylesheet
 * (web/web-builder/site/wb.<hash>.css, built from a scan of every file that draws sections)
 * already holds every utility class the renderer can emit, so the editor does not ship the
 * Tailwind compiler (K0 report §3). The server sanitizes it like `render.css` either way.
 */
export function buildPublishRequest(input: { doc: DocState; page: PageSettings }, render: RenderResult, o: { baseRev: number; status: PublishStatus; reattach: boolean; date?: string }): PublishRequest {
  const body: PublishRequest = { baseRev: o.baseRev, status: o.status, doc: input.doc, page: input.page, render, utilityCss: '' }
  if (o.status === 'future' && o.date) body.date = o.date
  if (o.reattach) body.reattach = true
  return body
}

const byteLength = (s: string) => new TextEncoder().encode(s).length

/** What the server removed, in plain language (keys: contract Stripped). */
export function strippedText(k: Stripped | string, removed?: string[]): string {
  switch (k) {
    case 'html-sections':
      return tn("Your account can't publish custom code, so code sections were removed. An administrator can publish them for you.")
    case 'custom-css':
      return tn("Your account can't publish custom code, so your custom styles were removed. An administrator can publish them for you.")
    case 'markup':
      if (removed?.length) return tn('For safety, this was taken out of the published page: {names}. Check the page.', { names: removed.join(', ') })
      return tn('Some content was tidied up for safety. Check the published page.')
    case 'css':
      return tn('Some styles were removed for safety. If something looks broken, ask your administrator.')
  }
  return tn('Some content was removed for safety. Check the published page.')
}

export function successMessage(status: string, template = false): string {
  // A template is live (publish) or disabled (draft); it has no review or private path.
  if (template) return status === 'publish' ? t('Template published') : t('Template saved as draft')
  switch (status) {
    case 'pending':
      return tn('Submitted for review')
    case 'draft':
      return tn('Saved as draft')
    case 'private':
      return tn('Published privately')
    case 'future':
      return tn('Scheduled')
    default:
      return tn('Page published')
  }
}

const when = (iso?: string) => {
  if (!iso) return ''
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : tn(' at {time}', { time: d.toLocaleString() })
}

/** Asks what to do about a page edited outside the builder; resolves when the user chose to replace those edits. */
async function confirmReattach(ctx: PublishContext): Promise<void> {
  const choice = await ctx.ui.ask({
    tone: 'warning',
    title: tn('Edited outside the builder'),
    message: tn('This page was changed in another editor. If you publish from here, this version replaces those changes.'),
    actions: [
      { id: 'replace', label: tn('Publish and replace'), primary: true },
      { id: 'leave', label: tn('Leave the builder'), href: ctx.boot.links.editPost },
      { id: 'cancel', label: tn('Cancel') },
    ],
  })
  if (choice === 'leave') {
    ctx.navigate(ctx.boot.links.editPost)
    throw new PublishCancelled(tn('Leaving the builder'))
  }
  if (choice !== 'replace') throw new PublishCancelled()
  ctx.session.reattach = true
}

/**
 * Buttons and links that go nowhere, by their text, in the order they appear. A dynamic one gets its
 * address on the server (data-wb-*), an empty one is a named anchor.
 */
export function linksWithoutAddress(html: string): string[] {
  const out = new Set<string>()
  for (const m of html.matchAll(/<a(?=[\s>])([^>]*)>([\s\S]*?)<\/a>/g)) {
    // A new widget's "#" is a link to nowhere too.
    if (/\s(?:href(?!="#")|data-wb-(?!el\b)[\w-]+)(?:=|\s|$)/.test(m[1])) continue
    const text = m[2]
      .replace(/<[^>]*>/g, '')
      .replace(/&(amp|lt|gt|quot|nbsp|#x27|#39);/g, (_, e: string) => ({ amp: '&', lt: '<', gt: '>', quot: '"', nbsp: ' ' })[e] ?? "'")
      .replace(/\s+/g, ' ')
      .trim()
    if (text) out.add(text.length > 40 ? `${text.slice(0, 39)}…` : text)
  }
  return [...out]
}

/** Names the buttons that have no link before they go live; asks again only when the list changes. */
async function confirmLinks(ctx: PublishContext, html: string): Promise<void> {
  const names = linksWithoutAddress(html)
  const key = names.join('\n')
  if (!names.length || key === ctx.session.noLinks) return
  const shown = names.slice(0, 5).map((n) => `“${n}”`).join(', ') + (names.length > 5 ? ' …' : '')
  const choice = await ctx.ui.ask({
    key: 'no-links',
    tone: 'warning',
    title: tn('Some buttons have no link'),
    message: tn('Nothing happens when a visitor clicks these: {names}. Select a button and choose where it goes, or publish the page as it is.', { names: shown }),
    actions: [
      { id: 'back', label: tn('Go back and add links'), primary: true },
      { id: 'publish', label: tn('Publish anyway') },
    ],
  })
  if (choice !== 'publish') throw new PublishCancelled()
  ctx.session.noLinks = key
}

export async function publishDocument(ctx: PublishContext, input: { doc: DocState; page: PageSettings }): Promise<PublishOutcome> {
  const { boot, rest, ui, session } = ctx
  if (session.stopped) {
    ui.showReload()
    throw new Error(tn('Reload the editor before publishing.'))
  }
  if (session.detached && !session.reattach) await confirmReattach(ctx)

  let render: RenderResult
  try {
    const live = await ctx.loadRenderer()
    render = await live.renderStaticAsync(input.doc, renderOptions(boot))
  } catch (e) {
    console.error('[web-builder] renderStatic failed', e)
    throw new Error(tn('The page could not be prepared for publishing. Reload the page and try again.'))
  }
  if (render.renderer !== boot.rendererVersion) {
    session.stop('renderer')
    ui.showReload(tn('This editor is out of date. Reload it to publish; your changes are kept as a draft.'))
    throw new Error(tn('The editor is out of date. Reload it to publish.'))
  }
  await confirmLinks(ctx, render.html)

  const scheduleAt = ctx.scheduleAt?.() ?? ''
  const status = publishStatus(boot, scheduleAt)
  for (let attempt = 0; attempt < 4; attempt++) {
    const body = buildPublishRequest(input, render, { baseRev: session.baseRev, status, reattach: session.reattach, date: scheduleAt })
    const raw = JSON.stringify(body)
    if (byteLength(raw) > LIMITS.maxDocBytes) throw new Error(tn('This page is too large to publish (limit {mb} MB). Remove large images or some sections and try again.', { mb: LIMITS.maxDocBytes >> 20 }))
    try {
      const r = await rest.request<PublishResponse>('POST', routes.publish(boot.document.postId), { json: body })
      const out = r.data
      session.published(out.rev, input)
      ctx.onPublished?.(out.status, out.date)
      const isTemplate = !!boot.template
      const message = successMessage(out.status, isTemplate) + (out.status === 'future' ? when(out.date) : '')
      const permalink = (isTemplate && ctx.previewUrl?.()) || out.permalink
      const stripped = Array.isArray(out.stripped) ? out.stripped : []
      if (stripped.length) {
        ui.notify({ tone: 'warning', title: message, message: [...new Set(stripped.map((k) => strippedText(k, out.removed)))].join(' ') })
      }
      if (permalink) {
        ui.notify({ tone: 'success', message: `${message}.`, actions: [{ id: 'view', label: isTemplate ? t('Preview on the site') : tn('View page'), href: permalink, external: true }], timeout: 8000 })
      }
      return { message, permalink, rev: out.rev, status: out.status, stripped }
    } catch (e) {
      if (!isRestError(e)) throw e
      if (e.code === ERR.apiMismatch) {
        session.stop('api')
        ui.showReload()
        throw new Error(tn('The editor was updated. Reload to publish.'))
      }
      if (e.code === ERR.revConflict) {
        const by = e.data.modifiedBy?.name
        const choice = await ui.ask({
          tone: 'warning',
          title: tn('This page was published by someone else'),
          message: tn('{name} published this page{when} after you started editing. Publishing now replaces their version.', { name: by || tn('Another user'), when: when(e.data.modified) }),
          actions: [
            { id: 'overwrite', label: tn('Publish mine anyway'), primary: true },
            { id: 'reload', label: tn('Load their version') },
            { id: 'cancel', label: tn('Cancel') },
          ],
        })
        if (choice === 'overwrite') {
          if (typeof e.data.rev === 'number') session.baseRev = e.data.rev
          continue
        }
        if (choice === 'reload') {
          // Their version wins: drop this user's draft so the reload does not bring it back. Stop
          // first, so no autosave can write a new draft after the DELETE (the host holds autosaves
          // while publishing, so none is in flight).
          session.stop('reload')
          await rest.request('DELETE', routes.autosave(boot.document.postId)).catch(() => undefined)
          ctx.reload()
          throw new PublishCancelled(tn('Loading the latest version…'))
        }
        throw new PublishCancelled()
      }
      if (e.code === ERR.detached) {
        session.detached = true
        session.reattach = false
        await confirmReattach(ctx)
        continue
      }
      if (e.code === ERR.locked) {
        const holder = e.data.lock?.user?.name ?? tn('Another user')
        const choice = await ui.ask({
          tone: 'warning',
          title: tn('Someone else is editing'),
          message: tn('{name} is editing this page right now. Take over to publish your version.', { name: holder }),
          actions: [
            { id: 'take', label: tn('Take over and publish'), primary: true },
            { id: 'cancel', label: tn('Cancel') },
          ],
        })
        if (choice !== 'take') throw new PublishCancelled()
        await rest.request<LockResponse>('POST', routes.lock(boot.document.postId), { json: { take: true } })
        continue
      }
      if (e.code === ERR.invalidDoc) {
        const first = e.data.errors?.[0]
        if (first?.code === 'bad_renderer') {
          session.stop('renderer')
          ui.showReload(tn('This editor is out of date. Reload it to publish; your changes are kept as a draft.'))
        }
        console.error('[web-builder] publish rejected', e.data.errors ?? e.message)
        throw new Error(tn('Part of this page cannot be published. Undo your last changes and try again.'))
      }
      if (e.code === ERR.tooLarge) throw new Error(tn('This page is too large to publish. Remove large images or some sections and try again.'))
      if (SERVER_RENDER_ERRORS.has(e.code)) {
        // The server draws this page itself (stored code sections, serverRender) and could not right
        // now: busy or failed. The detail is technical; the draft is kept, so trying again is safe.
        console.error('[web-builder] publish: server render', e.code, e.message)
        throw new Error(tn('The page could not be prepared for publishing right now. Wait a few seconds and try again; your changes are kept as a draft.'))
      }
      throw new Error(e.message)
    }
  }
  throw new Error(tn('The page could not be published. Try again.'))
}
