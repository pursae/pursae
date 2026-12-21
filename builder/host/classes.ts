/**
 * The site's global classes in the editor (patch 0049; server: internal/server/webbuilder_classes.go).
 *
 * The editor keeps its edits in doc.wbClasses, a working copy that never reaches the published doc
 * (withoutClasses); an autosaved draft carries it with its base while it differs (forDraft,
 * restore), so unpublished class edits survive a reload. Publishing the page saves it with PUT web-builder/v2/classes when it differs
 * from what this editor last saved, so a class edit goes live with the page it was made on. The
 * copy it started from goes along (base): the server applies only this editor's changes, so a class
 * another open editor added in the meantime stays.
 */
import type { DocState } from '@/builder/types'
import type { LocalStyles } from '@/builder/localStyles'
import { routes } from './contract'
import { tn } from './notices-tr'
import { isRestError, type RestClient } from './rest'

/**
 * Key of the classes a draft's working copy started from. An autosaved draft carries the working
 * copy and this base while they differ, so unpublished class edits (and the classes an element's
 * own styles were moved into) survive a reload; the published doc never has either.
 */
export const BASE_KEY = 'wbClassesBase'

/** The doc without the classes' working copy (and the base a draft keeps it against). */
export function withoutClasses<T extends DocState>(doc: T): T {
  if (!('wbClasses' in doc) && !(BASE_KEY in doc)) return doc
  const { wbClasses: _drop, [BASE_KEY]: _base, ...rest } = doc as T & { [BASE_KEY]?: unknown }
  return rest as unknown as T
}

/**
 * The working copy of a restored draft rebased on the classes stored now: this editor's changes
 * (mine against base: added, changed, deleted) applied over current, so a class another editor
 * saved in the meantime stays.
 */
export function rebaseClasses(mine: LocalStyles, base: LocalStyles, current: LocalStyles): LocalStyles {
  const out: LocalStyles = { ...current }
  for (const id of Object.keys(mine)) {
    if (stableJson(mine[id]) !== stableJson(base[id])) out[id] = mine[id]
  }
  for (const id of Object.keys(base)) {
    if (!(id in mine)) delete out[id]
  }
  return out
}

/** JSON with sorted object keys (two copies of the same classes compare equal). */
export function stableJson(v: unknown): string {
  if (Array.isArray(v)) return '[' + v.map(stableJson).join(',') + ']'
  if (v && typeof v === 'object') {
    return '{' + Object.keys(v as Record<string, unknown>).sort().map((k) => JSON.stringify(k) + ':' + stableJson((v as Record<string, unknown>)[k])).join(',') + '}'
  }
  return JSON.stringify(v ?? null)
}

export interface ClassesDeps {
  rest: Pick<RestClient, 'request'>
  notify: (n: { tone: 'warning'; message: string }) => void
  editable: boolean
  initial: LocalStyles | undefined
}

export class ClassesController {
  private base: LocalStyles
  constructor(private deps: ClassesDeps) {
    this.base = deps.initial ?? {}
  }

  /**
   * The doc an autosave sends: with the working copy and its base while this editor changed the
   * classes (unpublished class edits are saved like any other edit), else without them.
   */
  forDraft<T extends DocState>(doc: T): T {
    const bare = withoutClasses(doc)
    if (!this.deps.editable || !doc.wbClasses || stableJson(doc.wbClasses) === stableJson(this.base)) return bare
    return { ...bare, wbClasses: doc.wbClasses, [BASE_KEY]: this.base } as T
  }

  /** The doc the editor opens: a restored draft's class edits rebased on the stored classes. */
  restore<T extends DocState>(doc: T): T {
    const mine = doc.wbClasses
    const base = (doc as T & { [BASE_KEY]?: LocalStyles })[BASE_KEY]
    const bare = withoutClasses(doc)
    if (!this.deps.editable || !mine || !base || typeof mine !== 'object' || typeof base !== 'object') return bare
    return { ...bare, wbClasses: rebaseClasses(mine, base, this.base) }
  }

  /** Saves the doc's working copy when it changed; the page is published either way. */
  async publish(doc: DocState): Promise<void> {
    if (!this.deps.editable || !doc.wbClasses) return
    const next = doc.wbClasses
    if (stableJson(next) === stableJson(this.base)) return
    try {
      await this.deps.rest.request<{ classes: LocalStyles }>('PUT', routes.classes(), { json: { classes: next, base: this.base } })
      // Not the answer: it may hold another editor's classes, which the working copy lacks and the
      // next save would then delete.
      this.base = next
    } catch (err) {
      this.deps.notify({ tone: 'warning', message: tn('The classes could not be saved: {m}', { m: isRestError(err) ? err.message : String(err) }) })
    }
  }
}
