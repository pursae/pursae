/** Patch 0038: shape dividers (wave / curve / … edge at a section's top or bottom). */
import { describe, expect, it } from 'vitest'
import { createSection, initialDoc } from '@/builder/data'
import { renderStatic } from '@/builder/live/renderStatic'
import { SHAPES } from '@/builder/shapes'
import type { DocState, Section } from '@/builder/types'

const docOf = (sections: Section[]): DocState => ({ ...initialDoc, sections }) as unknown as DocState
const render = (s: Section) => renderStatic(docOf([s]), { postId: 1, formAction: () => '', siteUrl: 'https://x.test' }).html
const withBg = (bg: Section['bg']) => ({ ...createSection('text'), bg }) as Section

describe('shape dividers', () => {
  it('a bottom wave renders a full-width, stretched svg path in the shape color', () => {
    const html = render(withBg({ shapeBottom: 'wave', shapeColor: '#123456', shapeHeight: 90 }))
    expect(html).toContain(`d="${SHAPES.wave}"`)
    expect(html).toContain('preserveAspectRatio="none"')
    expect(html).toMatch(/bottom:-1px/)
    expect(html).toMatch(/height:90px/)
    expect(html).toContain('#123456')
    expect(html).not.toMatch(/opacity:\s*0[;"]/)
  })

  it('a top shape is turned over; mirror adds a flip; height is clamped', () => {
    const html = render(withBg({ shapeTop: 'slant', shapeFlip: true, shapeHeight: 999 }))
    expect(html).toContain(`d="${SHAPES.slant}"`)
    expect(html).toMatch(/top:-1px/)
    expect(html).toContain('rotate(180deg) scaleX(-1)')
    expect(html).toMatch(/height:200px/)
    expect(html).toContain('#ffffff')
  })

  it('none, a missing value or an unknown id renders nothing', () => {
    for (const bg of [undefined, { shapeBottom: 'none' as const }, { shapeTop: 'bogus' as never }]) {
      const html = render(withBg(bg))
      expect(html).not.toContain('viewBox="0 0 1000 100"')
    }
  })

  it('every shape has a closed path', () => {
    for (const d of Object.values(SHAPES)) expect(d).toMatch(/^M.*Z$/)
  })
})
