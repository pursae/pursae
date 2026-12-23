import { afterEach, describe, expect, it } from 'vitest'
import { colorRef, pickerHex, setDesignTokens, tokenRef, tokensFor, type TokenVar } from '../../editor/src/builder/designTokens'
import { nativeLocalCSS } from '../../editor/src/builder/localStyles'
import { badTokenColor, diffDraft, isTokenColor, paletteSlug, type DesignTokens, type SiteDraft, type SiteSettings } from '../../host/site-settings'

const vars: TokenVar[] = [
  { group: 'color', name: 'color-primary', value: '#abc' },
  { group: 'space', name: 'space-md', value: '24px' },
  { group: 'radius', name: 'radius-lg', value: '20px' },
  { group: 'shadow', name: 'shadow-sm', value: 'none' },
]
afterEach(() => setDesignTokens(null))

describe('design tokens', () => {
  it('offers the variables that fit a property', () => {
    const names = (p: string) => tokensFor(p, vars).map((v) => v.name)
    expect(names('background-color')).toEqual(['color-primary'])
    expect(names('padding-top')).toEqual(['space-md'])
    expect(names('border-top-left-radius')).toEqual(['radius-lg'])
    expect(names('box-shadow')).toEqual(['shadow-sm'])
    expect(names('display')).toEqual([])
  })
  it('links and resolves colours', () => {
    expect(tokenRef(vars[0])).toBe('var(--wb-color-primary)')
    expect(pickerHex('var(--wb-color-primary)', vars)).toBe('#aabbcc')
    expect(pickerHex('var(--wb-color-gone)', vars)).toBe('#000000')
    expect(colorRef('var(--wb-color-primary)')).toBe('var(--wb-color-primary)')
    expect(colorRef('#fff')).toBeUndefined()
  })
  it('names a colour', () => {
    expect(paletteSlug('Brand Blue')).toBe('brand-blue')
    expect(paletteSlug('Açık Gri 2')).toBe('acik-gri-2')
    expect(paletteSlug('42')).toBe('')
  })
  it('knows what is no colour before it is sent', () => {
    for (const v of ['#abc', '#2271b1', '#2271b1cc', 'rgb(34, 113, 177)', 'rgba(0,0,0,.5)', 'hsl(210deg 50% 40%)', 'tomato']) expect(isTokenColor(v), v).toBe(true)
    for (const v of ['', '#12', '2271b1', 'red;}', 'url(x)', 'var(--x)', 'inherit', 'koyu mavi']) expect(isTokenColor(v), v).toBe(false)
    const tokens = (over: object) => ({ colors: {}, fonts: {}, palette: {}, values: {}, breakpoints: { tablet: 1023, mobile: 639 }, ...over }) as unknown as DesignTokens
    expect(badTokenColor(tokens({ colors: { primary: '#fff', accent: '' } }))).toBeNull()
    expect(badTokenColor(tokens({ palette: { brand: ' koyu mavi ' } }))).toBe('koyu mavi')
  })
  it("uses the site's breakpoints on the canvas and the defaults in a snapshot", () => {
    const s = { id: 's', kind: 'text' as const, local: { title: { v: [{ bp: 'tablet' as const, st: '' as const, p: { color: 'red' } }] } } }
    expect(nativeLocalCSS(s, 'data-el', { bps: { tablet: 900, mobile: 500 } })).toContain('max-width:900px')
    expect(nativeLocalCSS(s, 'data-wb-el')).toContain('max-width:1023px')
  })
  it('sends the tokens when a value, a colour or a breakpoint changed', () => {
    const tokens = { colors: {}, fonts: {}, palette: { a: '#111111' }, values: {}, breakpoints: { tablet: 1023, mobile: 639 } }
    const data = { tokens } as unknown as SiteSettings
    const d = (t: object) => diffDraft(data, { ...data, tokens: { ...tokens, ...t } } as unknown as SiteDraft)
    expect(d({ values: { 'space-md': '' } })).toEqual({})
    expect(d({ palette: {} })).toHaveProperty('tokens.palette', {})
    expect(d({ values: { 'space-md': '8px' } })).toHaveProperty('tokens')
    expect(d({ breakpoints: { tablet: 900, mobile: 639 } })).toHaveProperty('tokens')
  })
})
