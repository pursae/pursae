/** Patch 0033: map locations from pasted links, the OSM embed, and nothing loaded before a click. */
import { describe, expect, it } from 'vitest'
import { mapAttr, osmEmbedUrl, osmLink, parseMapAt, readMapAttr } from '@/builder/mapAt'

describe('map location', () => {
  it('reads OpenStreetMap, Google and plain coordinates', () => {
    expect(parseMapAt('https://www.openstreetmap.org/#map=17/40.98920/29.03600')).toEqual({ lat: 40.9892, lon: 29.036, zoom: 17 })
    expect(parseMapAt('https://www.google.com/maps/@41.0082,28.9784,15z')).toEqual({ lat: 41.0082, lon: 28.9784, zoom: 15 })
    expect(parseMapAt('41.0082, 28.9784')).toEqual({ lat: 41.0082, lon: 28.9784, zoom: 16 })
    expect(parseMapAt('Bağdat Caddesi')).toBeNull()
    expect(parseMapAt('95, 10')).toBeNull()
  })

  it('round-trips the page attribute and refuses anything else', () => {
    const p = parseMapAt('41.0082, 28.9784')!
    expect(readMapAttr(mapAttr(p))).toEqual(p)
    expect(readMapAttr('javascript:alert(1)')).toBeNull()
    expect(osmEmbedUrl(p)).toMatch(/^https:\/\/www\.openstreetmap\.org\/export\/embed\.html\?bbox=[-\d.,]+&layer=mapnik&marker=41\.008200,28\.978400$/)
  })

  it('falls back to an address search link', () => {
    expect(osmLink(null, 'Bağdat Caddesi 112')).toBe('https://www.openstreetmap.org/search?query=Ba%C4%9Fdat%20Caddesi%20112')
    expect(osmLink(null, '')).toBeNull()
  })
})
