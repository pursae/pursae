/**
 * The design's class and variable edits (host/elements/kitstyle.ts) are kit drafts saved apart
 * from the page: a failed save on the way (network, server) is retried and counts as pending
 * (unload warning); a refusal is not retried (scan 2026-12-17).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { blankDoc } from '@/builder/data'
import type { DocState } from '@/builder/types'
import { KIT_RETRY_MS, flushKits, kitsPending, loadKits, syncKits } from '../../host/elements/kitstyle'
import { RestError } from '../../host/rest'

const view = (draft: unknown, v: number) => ({ data: { live: { rules: [] }, version: 1, draft, draftVersion: v, pending: true } })
const doc = (slug: string, color: string) => ({ ...blankDoc(), wbKits: { [slug]: { rules: [{ sel: '.btn', p: { color } }] } } }) as unknown as DocState

let puts: unknown[]
let fail: (n: number) => unknown
const ui = { notify: vi.fn(() => 7), dismiss: vi.fn() }

beforeEach(() => {
  vi.useFakeTimers()
  puts = []
  fail = () => null
  ui.notify.mockClear()
  ui.dismiss.mockClear()
  const request = vi.fn(async (method: string, _route: string, o?: { json?: { draft: unknown } }) => {
    if (method === 'GET') return view({ rules: [] }, 1)
    puts.push(o?.json)
    const e = fail(puts.length)
    if (e) throw e
    return view(o?.json?.draft, puts.length + 1)
  })
  ;(globalThis as { window?: unknown }).window = { __WEB_BUILDER_HOST__: { rest: { request }, ui } }
})

afterEach(() => {
  vi.useRealTimers()
  delete (globalThis as { window?: unknown }).window
})

describe('kit drafts', () => {
  it('retry after a network failure and stay pending until saved', async () => {
    await loadKits(['net'])
    fail = (n) => (n === 1 ? new RestError(0, 'wb_network', 'offline') : null)
    syncKits(doc('net', 'red'))
    expect(kitsPending()).toBe(true)
    await vi.advanceTimersByTimeAsync(600)
    expect(puts).toHaveLength(1)
    expect(kitsPending()).toBe(true)
    expect(ui.notify).toHaveBeenCalledTimes(1)
    // A later edit (before the fix nothing was sent again until a reload).
    syncKits(doc('net', 'blue'))
    await vi.advanceTimersByTimeAsync(KIT_RETRY_MS[0])
    expect(puts.length).toBeGreaterThanOrEqual(2)
    expect((puts[puts.length - 1] as { draft: { rules: { p: { color: string } }[] } }).draft.rules[0].p.color).toBe('blue')
    expect(kitsPending()).toBe(false)
    expect(ui.dismiss).toHaveBeenCalledWith(7)
  })

  it('a refusal (conflict) is not retried', async () => {
    await loadKits(['ref'])
    fail = () => new RestError(409, 'wb_kit_override_conflict', 'conflict')
    const notify = vi.fn()
    syncKits(doc('ref', 'red'), notify)
    await vi.advanceTimersByTimeAsync(600)
    expect(notify).toHaveBeenCalledTimes(1)
    syncKits(doc('ref', 'green'), notify)
    await vi.advanceTimersByTimeAsync(KIT_RETRY_MS[KIT_RETRY_MS.length - 1] * 2)
    expect(puts.filter((p) => JSON.stringify(p).includes('green'))).toHaveLength(0)
  })

  it('flush sends an edit still waiting for its debounce (publish, page close)', async () => {
    await loadKits(['fl'])
    syncKits(doc('fl', 'red'))
    await flushKits({ keepalive: true })
    expect(puts.some((p) => JSON.stringify(p).includes('red'))).toBe(true)
  })
})
