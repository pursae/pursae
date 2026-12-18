/**
 * A select's options in the element editor's form panel (host/elements/options.ts, FieldPanel):
 * shown decoded, written escaped once, other attributes kept (scan 2026-12-17).
 */
import { describe, expect, it } from 'vitest'
import { optionsEditable, optionsMarkup, optionsText } from '../../host/elements/options'
import { tree } from '../../host/elements/ops'

const select = (inner: string) => {
  const tr = tree(`<select name="konu">${inner}</select>`)
  return { tr, el: tr.all.find((e) => e.tag === 'select')! }
}

describe('select options', () => {
  it('shows a label decoded and never doubles an entity on save', () => {
    let { tr, el } = select('<option value="kargo">Ödeme &amp; Kargo</option>') // i18n-ignore
    expect(optionsText(tr, el)).toBe('kargo|Ödeme & Kargo') // i18n-ignore
    // The user adds a line; the old option is written back unchanged.
    let html = optionsMarkup(tr, el, optionsText(tr, el) + '\nnew|Yeni')
    expect(html).toBe('<option value="kargo">Ödeme &amp; Kargo</option><option value="new">Yeni</option>') // i18n-ignore
    ;({ tr, el } = select(html))
    html = optionsMarkup(tr, el, optionsText(tr, el))
    expect(html).not.toContain('&amp;amp;')
  })

  it('keeps selected, disabled and other attributes, and options without a value', () => {
    const { tr, el } = select('<option value="" disabled selected>Choose</option><option value="a" data-x="1">A</option><option>Other</option>')
    const text = optionsText(tr, el)
    expect(text).toBe('|Choose\na|A\nOther')
    expect(optionsMarkup(tr, el, text)).toBe('<option value="" disabled selected>Choose</option><option value="a" data-x="1">A</option><option>Other</option>')
    // Reordered and relabelled: attributes follow their option.
    expect(optionsMarkup(tr, el, 'a|Alpha\n|Choose')).toBe('<option value="a" data-x="1">Alpha</option><option value="" disabled selected>Choose</option>')
  })

  it('does not offer the one-per-line box for a list with groups', () => {
    const { el } = select('<optgroup label="G"><option>A</option></optgroup>')
    expect(optionsEditable(el)).toBe(false)
    expect(optionsEditable(select('<option>A</option>').el)).toBe(true)
  })
})
