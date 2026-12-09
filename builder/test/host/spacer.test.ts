/** Patch 0037: the spacer and the divider line (banner designs) and their Studio widgets. */
import { describe, expect, it } from 'vitest'
import { WIDGET_GROUPS, createSection, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, Section } from '@/builder/types'
import { applyVariant } from '@/builder/variants'

const docOf = (sections: Section[]): DocState => ({ ...initialDoc, sections }) as unknown as DocState
const render = (s: Section) => renderStatic(docOf([s]), { postId: 1, formAction: () => '', siteUrl: 'https://x.test' }).html

describe('spacer and divider', () => {
  it('the spacer is empty room on the site: no label, hidden from screen readers', () => {
    const s = applyVariant(createSection('banner'), 'spacer')
    expect(s.box?.padding?.t).toBe(32)
    const html = render(s)
    expect(html).toContain('aria-hidden="true"')
    expect(html).not.toMatch(/Space|Boşluk|border-dashed/)
  })

  it('the divider is a line', () => {
    expect(render(applyVariant(createSection('banner'), 'line'))).toContain('<hr')
  })

  it('the Divider and Spacer widgets add those designs', () => {
    const all = WIDGET_GROUPS.flatMap((g) => g.items)
    expect(all.find((w) => w.id === 'divider')?.payload.variant).toBe('line')
    expect(all.find((w) => w.id === 'spacer')?.payload.variant).toBe('spacer')
  })
})
