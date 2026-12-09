// @vitest-environment jsdom
/** Patch 0040: uploaded fonts (site.customFonts) — names and URLs checked, @font-face for the page. */
import { describe, expect, it } from 'vitest'
import { initialDoc } from '@/builder/data'
import { cleanFontFamily, customFamilyOk, customFontFaceCss, customFonts, customFontUrlOk, familyFromFile, fontUploadPath } from '@/builder/fonts'
import { renderStatic } from '@/builder/live/renderStatic'
import type { DocState, SiteSettings } from '@/builder/types'
import { checkUpload } from '../../host/cms-host'
import type { Boot } from '../../host/contract'

const site = (customFonts: SiteSettings['customFonts'], extra: Partial<SiteSettings> = {}): SiteSettings => ({ ...initialDoc.site, customFonts, ...extra })
const brand = { family: 'Brand Sans', url: '/wp-content/uploads/2026/12/brand.woff2' }

describe('uploaded fonts', () => {
  it('emits @font-face (swap) and a url font need in the static render', () => {
    const doc = { ...initialDoc, site: site([brand, { family: 'Note Serif', url: '/blog/wp-content/uploads/note.woff', weight: '700' }], { headingFont: 'Brand Sans' }) } as DocState
    const out = renderStatic(doc, { postId: 1, formAction: () => '', siteUrl: 'https://x.test' })
    expect(out.fonts).toContainEqual({ family: 'Brand Sans', weights: [], italic: false, url: brand.url })
    expect(out.fonts).toContainEqual({ family: 'Note Serif', weights: [700], italic: false, url: '/blog/wp-content/uploads/note.woff' })
    expect(out.html).toContain('Brand Sans')
    const css = customFontFaceCss(customFonts(doc.site))
    // Same rule as internal/webbuilder CustomFontFaceCSS prints on the published page.
    expect(css).toContain('@font-face{font-family:"Brand Sans";src:url("/wp-content/uploads/2026/12/brand.woff2") format("woff2");font-weight:100 900;font-style:normal;font-display:swap}')
    expect(css).toContain('src:url("/blog/wp-content/uploads/note.woff") format("woff");font-weight:700;')
  })

  it('sanitizes typed and file names; rejects unsafe or library names', () => {
    expect(cleanFontFamily('  Brand  Sans!! ')).toBe('Brand Sans')
    expect(cleanFontFamily('Şık Başlık')).toBe('Sik Baslik')
    expect(cleanFontFamily('x";}body{color:red')).toBe('xbodycolorred')
    expect(cleanFontFamily('<script>')).toBe('script')
    expect(cleanFontFamily('Inter')).toBe('') // a library family
    expect(cleanFontFamily('---')).toBe('')
    expect(cleanFontFamily('a'.repeat(60))).toHaveLength(40)
    expect(familyFromFile('Brand_Sans-Bold.woff2')).toBe('Brand Sans-Bold')
    for (const bad of ['', ' Lead', 'Two  Spaces', 'Quote"', "Apo'", 'Semi;', 'Brace{', 'a'.repeat(41), 'Inter', 'Playfair Display']) expect(customFamilyOk(bad), bad).toBe(false)
  })

  it('accepts only woff2/woff paths in the site uploads', () => {
    expect(customFontUrlOk('/wp-content/uploads/2026/12/a.woff2')).toBe(true)
    for (const bad of ['javascript:alert(1)', 'https://evil.test/wp-content/uploads/a.woff2', '//evil.test/wp-content/uploads/a.woff2', '/wp-content/uploads/../wp-config.woff2', '/wp-content/uploads/a.svg', '/wp-content/uploads/a.woff2?x', '/wp-admin/a.woff2', 'data:font/woff2;base64,AAAA'])
      expect(customFontUrlOk(bad), bad).toBe(false)
    expect(fontUploadPath(`${location.origin}/wp-content/uploads/2026/12/a.woff2`)).toBe('/wp-content/uploads/2026/12/a.woff2')
    expect(fontUploadPath('https://cdn.evil.test/wp-content/uploads/2026/12/a.woff2')).toBe('')
    // A doc that holds bad entries (an old or forged one) never turns them into CSS.
    const forged = site([{ family: 'x"}*{color:red', url: brand.url }, { family: 'Ok', url: 'https://evil.test/a.woff2' }, { family: 'Fine', url: brand.url, weight: 'bold' }, brand, { ...brand }])
    expect(customFonts(forged)).toEqual([brand])
  })

  it('the host only uploads .woff2 / .woff as fonts', () => {
    const boot = { caps: { uploadFiles: true }, media: { types: ['image/png'], maxUploadBytes: 1 << 20 } } as unknown as Boot
    expect(() => checkUpload(boot, new File(['wOF2'], 'Brand.woff2', { type: 'application/octet-stream' }), 'font')).not.toThrow()
    expect(() => checkUpload(boot, new File(['<svg'], 'logo.svg', { type: 'image/svg+xml' }), 'font')).toThrow(/not a font|yazı tipi değil/)
  })
})
