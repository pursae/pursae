/**
 * Editor edits fixed after the scan of 2026-12-17 (patch 0053): links typed by hand, CSS IDs and
 * "go to a section" links to a section with a CSS ID.
 */
import { describe, expect, it } from 'vitest'
import { blankDoc, createSection } from '@/builder/data'
import { normalizeHref, safeHref } from '@/builder/rich'
import { cssIdOf } from '@/builder/cssId'
import { renderStatic, retargetAnchors } from '@/builder/live/renderStatic'
import type { DocState } from '@/builder/types'

describe('links typed by hand', () => {
  it('become working links', () => {
    expect(normalizeHref('www.site.com')).toBe('https://www.site.com')
    expect(normalizeHref('info@firma.com')).toBe('mailto:info@firma.com')
    expect(normalizeHref('0532 123 45 67')).toBe('tel:05321234567')
    expect(normalizeHref('tel:+90 (532) 123-45-67')).toBe('tel:+905321234567')
    expect(normalizeHref('mailto:a@b.co?subject=Merhaba dünya')).toBe('mailto:a@b.co?subject=Merhaba%20dünya') // i18n-ignore
    expect(normalizeHref('https://x.test/fiyat listesi.pdf')).toBe('https://x.test/fiyat%20listesi.pdf')
    expect(normalizeHref('//wa.me/905321234567')).toBe('https://wa.me/905321234567')
    expect(normalizeHref('whatsapp://send?phone=+90 532 123 45 67&text=Merhaba')).toBe('https://wa.me/905321234567?text=Merhaba')
    expect(normalizeHref('/iletisim')).toBe('/iletisim')
    expect(normalizeHref('#s_abc')).toBe('#s_abc')
    expect(normalizeHref('  ')).toBe('')
    for (const v of ['www.site.com', '0532 123 45 67', '//wa.me/90', 'whatsapp://send?phone=90']) expect(safeHref(normalizeHref(v))).not.toBeNull()
    expect(safeHref(normalizeHref('javascript:alert(1)'))).toBeNull()
  })
})

describe('CSS IDs', () => {
  it('are always valid ids (the server refused the whole page otherwise)', () => {
    const ok = /^[A-Za-z][A-Za-z0-9_-]{0,63}$/
    const cases: [string, string][] = [
      ['hakkımızda', 'hakkimizda'], // i18n-ignore
      ['bölüm', 'bolum'], // i18n-ignore
      ['#iletisim', 'iletisim'],
      ['1-bolum', 'bolum'],
      ['Şirket Hakkında', 'Sirket-Hakkinda'], // i18n-ignore
      ['İstanbul', 'Istanbul'], // i18n-ignore
    ]
    for (const [typed, id] of cases) {
      expect(cssIdOf(typed)).toBe(id)
      expect(cssIdOf(typed)).toMatch(ok)
    }
    expect(cssIdOf('123')).toBe('')
    expect(cssIdOf('a'.repeat(80))).toHaveLength(64)
  })
})

describe('"go to a section" links', () => {
  it('follow a section published under its CSS ID', () => {
    const hero = createSection('hero')
    const form = createSection('cta')
    form.style = { ...form.style, cssId: 'iletisim' }
    hero.content.primaryHref = `#${form.id}`
    const doc: DocState = { ...blankDoc(), sections: [hero, form] }
    const out = renderStatic(doc, { postId: 7, formAction: (id: string) => `https://x.test/form/${id}`, siteUrl: 'https://x.test' })
    expect(out.html).toContain('id="iletisim"')
    expect(out.html).toContain('href="#iletisim"')
    expect(out.html).not.toContain(`href="#${form.id}"`)
    // A section without a CSS ID keeps its own id; other anchors are untouched.
    expect(retargetAnchors('<a href="#top"></a>', doc)).toBe('<a href="#top"></a>')
  })
})
