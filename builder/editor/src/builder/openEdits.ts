/**
 * Text being typed right now. A field writes its draft to the document every so often while the author
 * types; what it has not written yet is written when the page is about to be left (editor-main.tsx), so
 * closing the tab with the caret still in a text asks first and loses nothing.
 */
import { flushSync } from 'react-dom'

/** How long typing on the canvas goes on before the document (and the autosave) gets it. */
export const TYPING_DELAY = 1200

const open = new Set<() => void>()
let handOver: (() => void) | null = null

/** Registers the write of an open field; returns its removal. */
export function trackOpenEdit(write: () => void): () => void {
  open.add(write)
  return () => {
    open.delete(write)
  }
}

/** The builder's: hands the newest document to the host's autosave now, without the usual delay. */
export function setHandOver(f: () => void) {
  handOver = f
}

/** Writes every open field to the document and hands the document over, all before it returns. */
export function saveOpenEdits() {
  flushSync(() => {
    for (const write of [...open]) write()
  })
  handOver?.()
}
