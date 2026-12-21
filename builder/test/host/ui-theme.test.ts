// @vitest-environment jsdom
/** Light / dark editor interface (host/ui-theme.ts, ui-theme.css). */
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { initUiTheme, setUiTheme, UI_THEME_KEY, uiTheme } from '../../host/ui-theme'

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const css = fs.readFileSync(path.join(root, 'host', 'ui-theme.css'), 'utf8')

describe('editor interface theme', () => {
  const store = new Map<string, string>()
  beforeEach(() => {
    store.clear()
    vi.stubGlobal('localStorage', { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v) })
    delete document.documentElement.dataset.wbUi
  })

  it('is dark until light is chosen, and remembers the choice', () => {
    initUiTheme()
    expect(uiTheme()).toBe('dark')
    setUiTheme('light')
    expect(store.get(UI_THEME_KEY)).toBe('light')
    delete document.documentElement.dataset.wbUi
    initUiTheme()
    expect(uiTheme()).toBe('light')
    setUiTheme('dark')
    expect(document.documentElement.hasAttribute('data-wb-ui')).toBe(false)
  })

  it('works with storage blocked', () => {
    vi.stubGlobal('localStorage', { getItem: () => { throw new Error('blocked') }, setItem: () => { throw new Error('blocked') } })
    initUiTheme()
    setUiTheme('light')
    expect(uiTheme()).toBe('light')
  })

  it('gives the canvas every token back that it changes', () => {
    const blocks = [...css.matchAll(/\{([^{}]*)\}/g)].map((m) => [...m[1].matchAll(/(--color-[\w-]+):/g)].map((x) => x[1])).filter((b) => b.length > 3)
    const [changed, restored] = blocks
    expect(changed.length).toBeGreaterThan(15)
    expect(restored).toEqual(changed)
    expect(css).toMatch(/:is\(\s*\.cv,/)
    // the restored ink scale is the theme's own
    const theme = fs.readFileSync(path.join(root, '.work', 'upstream', 'src', 'builder', 'live', 'page.css'), 'utf8')
    for (const [, name, value] of theme.matchAll(/(--color-[\w-]+): (#[0-9a-f]+);/g)) {
      if (changed.includes(name)) expect(css).toContain(`${name}: ${value};`)
    }
  })
})
