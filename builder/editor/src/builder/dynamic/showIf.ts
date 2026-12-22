import type { ShowIf } from '../types'

/** The placeholder attributes of a conditional section (patch 0058); {} when it is always shown. */
export function showIfAttrs(c: ShowIf | undefined): Record<string, string> {
  if (!c) return {}
  if (c.what === 'field') {
    if (!/^[A-Za-z0-9_-]{1,64}$/.test(c.field ?? '')) return {}
    const value = (c.value ?? '').slice(0, 200)
    return { 'data-wb-if': 'post.match', 'data-wb-field': c.field!, 'data-wb-match': c.op === 'set' || c.op === 'empty' ? c.op : `${c.op}:${value}` }
  }
  const slot = { image: 'post.image', terms: 'post.terms', archive: 'archive.description' }[c.what]
  return slot ? { [c.op === 'empty' ? 'data-wb-if-not' : 'data-wb-if']: slot } : {}
}
