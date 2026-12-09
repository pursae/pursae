/**
 * Patches 0028–0030: every library design has a renderer, the quote / FAQ / call designs are wired,
 * and the "Ready blocks" widgets point at designs that exist.
 */
import { describe, expect, it } from 'vitest'
import { WIDGET_GROUPS, createSection } from '@/builder/data'
import { LIBRARY, applyVariant, currentVariant, findVariant, variantsOf } from '@/builder/variants'

describe('design library', () => {
  it('shows the quote, FAQ and call designs', () => {
    expect(variantsOf('quote').length).toBeGreaterThanOrEqual(14)
    expect(variantsOf('faq').length).toBeGreaterThanOrEqual(12)
    expect(variantsOf('cta').length).toBeGreaterThanOrEqual(6)
    for (const k of LIBRARY) for (const v of k.variants) expect(v.id === 'default' || typeof v.C === 'function').toBe(true)
  })

  it('ready blocks name real designs and apply them', () => {
    const blocks = WIDGET_GROUPS.flatMap((g) => g.items).filter((w) => w.payload.variant)
    expect(blocks.length).toBeGreaterThanOrEqual(8)
    for (const b of blocks) {
      expect(findVariant(b.payload.kind, b.payload.variant), b.id).toBeTruthy()
      const s = applyVariant(createSection(b.payload.kind, b.payload.content), b.payload.variant!)
      expect(currentVariant(s)?.id).toBe(b.payload.variant)
    }
    // Counters start with numbers, not the feature cards' sample titles.
    const counters = blocks.find((b) => b.id === 'counters')!
    expect(counters.payload.items?.[0].title).toMatch(/\d/)
    // Pricing: three plans, each text starting with its price line.
    const pricing = blocks.find((b) => b.id === 'pricing')!
    expect(pricing.payload.variant).toBe('pricing')
    expect(pricing.payload.items).toHaveLength(3)
    for (const it of pricing.payload.items!) expect(it.text.split('\n').length).toBeGreaterThan(2)
  })
})
