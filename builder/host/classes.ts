/**
 * The site's global classes in the editor (patch 0049; server: internal/server/webbuilder_classes.go).
 *
 * The editor keeps its edits in doc.wbClasses, a working copy that never reaches the page's doc
 * (withoutClasses); publishing the page saves it with PUT web-builder/v2/classes when it differs
 * from what this editor last saved, so a class edit goes live with the page it was made on. The
 * copy it started from goes along (base): the server applies only this editor's changes, so a class
 * another open editor added in the meantime stays.
 */
import type { DocState } from '@/builder/types'
import type { LocalStyles } from '@/builder/localStyles'
import { routes } from './contract'
import { tn } from './notices-tr'
import { isRestError, type RestClient } from './rest'

/** The doc without the classes' working copy. */
export function withoutClasses<T extends DocState>(doc: T): T {
  if (!('wbClasses' in doc)) return doc
  const { wbClasses: _drop, ...rest } = doc
  return rest as T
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
