import { afterEach, expect, it, vi } from 'vitest'
import { ThemeLibraryController, type ThemeCard } from '../../host/theme-library'
import type { RestClient } from '../../host/rest'

// A classic theme shipped as a site (site: true) is imported through the HTML site import: the
// controller asks the server to stage it and opens the import's analysis step.

const card: ThemeCard = { slug: 'bean-there', name: 'Bean There', description: '', version: '1.1.0', screenshot: '', templates: [], pages: [], menus: 0, images: 0, store: false, imported: false, site: true }
const boot = { links: { site: 'https://example.test' }, rendererVersion: 1, rest: { root: '/wp-json/' } }

afterEach(() => vi.unstubAllGlobals())

it('stages a site theme and opens the site import', async () => {
  const calls: [string, string][] = []
  const rest = { request: async (method: string, route: string) => (calls.push([method, route]), { data: { url: 'https://example.test/wp-admin/web-builder-import?import=abc' } }) } as unknown as RestClient
  const assign = vi.fn()
  vi.stubGlobal('window', { location: { assign }, top: { location: { assign } } })
  const c = new ThemeLibraryController({ rest, boot })
  c.select(card)
  await c.run()
  expect(calls).toEqual([['POST', 'web-builder/v2/themes/bean-there/site']])
  expect(assign).toHaveBeenCalledWith('https://example.test/wp-admin/web-builder-import?import=abc')
  expect(c.getState().phase).toBe('working')
})

it('shows the server’s error when the theme cannot be staged', async () => {
  const rest = { request: async () => Promise.reject(new Error('The theme cannot be imported: boom')) } as unknown as RestClient
  vi.stubGlobal('window', { location: { assign: vi.fn() }, top: null })
  const c = new ThemeLibraryController({ rest, boot })
  c.select(card)
  await c.run()
  expect(c.getState().phase).toBe('error')
  expect(c.getState().message).toContain('boom')
})
