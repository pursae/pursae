/**
 * A select's options as the inspector's "value|label, one per line" text, and back (FieldPanel).
 *
 * The label is shown decoded ("Ödeme & Kargo", never "&amp;") and written escaped once, so editing
 * the list never doubles an entity. An option without a value attribute is one bare line (the
 * browser submits its text) and is written back the same way. Rewriting the list keeps each
 * option's other attributes (selected, disabled, data-…): a line is matched to the option it
 * came from (same line, else same value, else same label). A list with groups (optgroup) is not
 * written from this text (optionsEditable): its structure would be lost.
 */
import { attr, decode, elementKids, inner, type El, type Tree } from './html'

const esc = (v: string) => v.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;')
const norm = (v: string) => v.replace(/\s+/g, ' ').trim()

interface Opt {
  value: string | null
  label: string
  /** Source of every attribute but value (` selected disabled`), "" when none. */
  rest: string
}

function readOptions(tr: Tree, el: El): Opt[] {
  return elementKids(el)
    .filter((k) => k.tag === 'option')
    .map((o) => ({
      value: attr(o, 'value'),
      label: norm(decode(inner(tr, o).replace(/<[^>]*>/g, ''))),
      rest: o.attrs
        .filter((a) => a.name !== 'value')
        .map((a) => ' ' + tr.src.slice(a.start, a.end))
        .join(''),
    }))
}

const line = (o: Pick<Opt, 'value' | 'label'>) => (o.value === null ? o.label : `${o.value}|${o.label}`)

/** False when the select groups its options (optgroup): the one-per-line text cannot hold that. */
export const optionsEditable = (el: El) => !elementKids(el).some((k) => k.tag === 'optgroup')

/** The text of the inspector's options box. */
export function optionsText(tr: Tree, el: El): string {
  return readOptions(tr, el).map(line).join('\n')
}

/** The select's new inner markup from the options box. */
export function optionsMarkup(tr: Tree, el: El, text: string): string {
  const old = readOptions(tr, el)
  const used = new Set<number>()
  const take = (f: (o: Opt) => boolean) => {
    const i = old.findIndex((o, n) => !used.has(n) && f(o))
    if (i < 0) return ''
    used.add(i)
    return old[i].rest
  }
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
    .map((l) => {
      const bar = l.indexOf('|')
      const value = bar < 0 ? null : l.slice(0, bar).trim()
      const label = (bar < 0 ? l : l.slice(bar + 1)).trim()
      const rest = take((o) => line(o) === line({ value, label })) || take((o) => value !== null && value !== '' && o.value === value) || take((o) => o.label === label)
      return `<option${value === null ? '' : ` value="${esc(value)}"`}${rest}>${esc(label)}</option>`
    })
    .join('')
}
