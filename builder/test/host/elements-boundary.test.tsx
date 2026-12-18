// @vitest-environment jsdom
/**
 * The element editor's parts sit in error boundaries (host/elements/boundary.tsx): a design the
 * editor cannot draw shows a notice in that part, never a blank editor (scan 2026-12-17).
 */
import { describe, expect, it, vi } from 'vitest'
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { guarded, safely } from '../../host/elements/boundary'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

describe('part boundaries', () => {
  it('shows a notice in place of a part that throws, and tries again when its section changes', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {})
    const Part = ({ s }: { s: { bad: boolean } }) => {
      if (s.bad) throw new URIError('URI malformed')
      return <p data-ok="">fine</p>
    }
    const G = guarded(Part)
    const el = document.createElement('div')
    document.body.appendChild(el)
    const root = createRoot(el)
    await act(async () => root.render(<div><G s={{ bad: true }} /><span data-rest="">rest of the editor</span></div>))
    expect(el.querySelector('[role=alert]')?.textContent).toContain('URI malformed')
    expect(el.querySelector('[data-rest]')).not.toBeNull()
    await act(async () => root.render(<div><G s={{ bad: false }} /></div>))
    expect(el.querySelector('[data-ok]')).not.toBeNull()
    await act(async () => root.unmount())
    expect(safely(() => { throw new Error('x') })()).toBeNull()
    err.mockRestore()
  })
})
