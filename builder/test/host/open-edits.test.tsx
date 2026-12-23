// @vitest-environment jsdom
/**
 * Text typed on the canvas (sections.tsx Editable, openEdits.ts): it reaches the document while the
 * typing goes on, as one history entry, the caret's element is not drawn again, and what is not
 * written yet is written before the page is left.
 */
import { act as reactAct, createElement, useReducer } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { blankDoc, createSection } from '@/builder/data'
import { TYPING_DELAY, saveOpenEdits, setHandOver } from '@/builder/openEdits'
import { E } from '@/builder/sections'
import { BuilderCtx, historyReducer, initHistory, type BuilderApi, type HistoryState } from '@/builder/store'
import type { DocState, ElKind } from '@/builder/types'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })

let root: Root
let h: HistoryState
let box: HTMLElement

function mount(kind: ElKind, el: string, value: string) {
  const s = createSection('hero')
  s.content = { ...s.content, [el]: value }
  const doc: DocState = { ...blankDoc(), sections: [s] }
  function Page() {
    const [state, dispatch] = useReducer(historyReducer, doc, initHistory)
    h = state
    const d = state.entries[state.cursor].doc
    const b = { doc: d, history: state, dispatch, preview: false, mode: 'studio', selection: null, activeField: null, select: () => {}, notify: () => {} } as unknown as BuilderApi
    return createElement(BuilderCtx.Provider, { value: b }, createElement(E, { s: d.sections[0], el, kind, as: 'h1' }))
  }
  box = document.body.appendChild(document.createElement('div'))
  root = createRoot(box)
  reactAct(() => root.render(createElement(Page)))
}
const node = () => box.querySelector<HTMLElement>('.ed')!
const stored = () => h.entries[h.cursor].doc.sections[0].content.title
const open = () => reactAct(() => void node().dispatchEvent(new MouseEvent('dblclick', { bubbles: true })))
const type = (html: string) =>
  reactAct(() => {
    node().innerHTML = html
    node().dispatchEvent(new Event('input', { bubbles: true }))
  })
const wait = (ms: number) => reactAct(() => void vi.advanceTimersByTime(ms))
const key = (k: string) => reactAct(() => void node().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true })))

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(1_000_000)
})
afterEach(() => {
  reactAct(() => root.unmount())
  box.remove()
  vi.useRealTimers()
})

describe('typing on the canvas', () => {
  it('writes while the typing goes on, without touching the element, as one step', () => {
    mount('heading', 'title', 'Hello')
    open()
    const el = node()
    type('Hello w')
    expect(stored()).toBe('Hello')
    wait(TYPING_DELAY - 200)
    type('Hello wo') // the timer is not put off by more typing
    wait(200)
    expect(stored()).toBe('Hello wo')
    expect(node()).toBe(el)
    expect(el.innerHTML).toBe('Hello wo')
    expect(el.getAttribute('contenteditable')).toBe('true')
    wait(5000)
    type('Hello <b>world</b>')
    wait(TYPING_DELAY)
    expect(stored()).toBe('Hello <b>world</b>')
    expect(el.innerHTML).toBe('Hello <b>world</b>')
    key('Enter')
    expect(h.cursor).toBe(1)
    expect(node().innerHTML).toBe('Hello <b>world</b>')
    expect(node().hasAttribute('contenteditable')).toBe(false)
  })

  it('Escape takes the drafts back', () => {
    mount('heading', 'title', 'Hello')
    open()
    type('Something else')
    wait(TYPING_DELAY)
    expect(stored()).toBe('Something else')
    key('Escape')
    expect(stored()).toBe('Hello')
    expect(h.cursor).toBe(0)
    expect(node().textContent).toBe('Hello')
  })

  it('an emptied text waits for the end of the edit', () => {
    mount('heading', 'title', 'Hello')
    open()
    type('')
    wait(TYPING_DELAY)
    expect(stored()).toBe('Hello')
    key('Enter')
    expect(stored()).toBe('')
  })

  it('leaving the page writes the text under the caret and hands the document over', () => {
    mount('heading', 'title', 'Hello')
    const handed: string[] = []
    setHandOver(() => handed.push(stored() as string))
    open()
    type('Typed just now')
    reactAct(() => saveOpenEdits())
    expect(stored()).toBe('Typed just now')
    expect(handed).toEqual(['Typed just now'])
    // The author stayed: the edit goes on.
    expect(node().getAttribute('contenteditable')).toBe('true')
    type('Typed just now, and more')
    key('Enter')
    expect(stored()).toBe('Typed just now, and more')
    expect(h.cursor).toBe(1)
    reactAct(() => saveOpenEdits())
    expect(h.cursor).toBe(1)
  })
})
