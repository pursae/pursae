/**
 * Error boundary around the element editor's parts (canvas, navigator rows, inspector tabs, Basic
 * mode's panel): one design the editor cannot draw (a malformed address, markup it does not
 * expect) shows a notice in that part instead of unmounting the whole editor (a blank page).
 * The boundary tries again when its section changes (an edit, an undo).
 */
import { Component, type ComponentType, type ReactNode } from 'react'
import { tc } from './canvas-tr'

interface Props {
  reset: unknown
  children: ReactNode
}

interface State {
  error: unknown
  reset: unknown
}

export class PartBoundary extends Component<Props, State> {
  state: State = { error: null, reset: this.props.reset }

  static getDerivedStateFromError(error: unknown): Partial<State> {
    return { error }
  }

  static getDerivedStateFromProps(p: Props, s: State): Partial<State> | null {
    return p.reset !== s.reset ? { error: null, reset: p.reset } : null
  }

  componentDidCatch(error: unknown) {
    console.error('[web-builder] a part of the editor could not be drawn', error)
  }

  render() {
    if (!this.state.error) return this.props.children
    const reason = this.state.error instanceof Error ? this.state.error.message : String(this.state.error)
    return (
      <p role="alert" className="m-2 rounded-md bg-amber-500/10 px-3 py-2 text-[12px] text-amber-200">
        {tc('This part of the editor could not be drawn: {reason}. Your page is not changed. Undo your last change or reload the editor.', { reason })}
      </p>
    )
  }
}

/** C inside a PartBoundary that resets when its `s` prop (the section) changes. */
export function guarded<P extends object>(C: ComponentType<P>): ComponentType<P> {
  const G = (props: P) => (
    <PartBoundary reset={(props as { s?: unknown }).s ?? null}>
      <C {...props} />
    </PartBoundary>
  )
  G.displayName = `Guarded(${C.displayName || C.name || 'Part'})`
  return G
}

/** f, or null when it throws (a section list row falls back to the builder's own). */
export function safely<A extends unknown[], R>(f: (...a: A) => R | null): (...a: A) => R | null {
  return (...a: A) => {
    try {
      return f(...a)
    } catch (e) {
      console.error('[web-builder] a section summary could not be made', e)
      return null
    }
  }
}
