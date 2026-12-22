import { useSyncExternalStore } from 'react'
import { getHost } from '../host'

/** Favourites and recently used designs of the design library (patch 0057), kept per user by the host. */
const FAVORITES = 'library-favorites'
const RECENT = 'library-recent'
const MAX_FAVORITES = 60
const MAX_RECENT = 12

const read = (key: string): string[] => {
  const v = getHost().storage.get<unknown>(key, [])
  return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []
}

interface Lists {
  favorites: string[]
  recent: string[]
}
let lists: Lists | null = null
const subs = new Set<() => void>()
const current = () => (lists ??= { favorites: read(FAVORITES), recent: read(RECENT) })
const put = (patch: Partial<Lists>) => {
  lists = { ...current(), ...patch }
  if (patch.favorites) getHost().storage.set(FAVORITES, patch.favorites)
  if (patch.recent) getHost().storage.set(RECENT, patch.recent)
  subs.forEach((f) => f())
}

export const designKey = (kind: string, id: string) => `${kind}:${id}`
export const pageKey = (id: string) => `page:${id}`

export function toggleFavorite(key: string) {
  const { favorites } = current()
  put({ favorites: favorites.includes(key) ? favorites.filter((x) => x !== key) : [key, ...favorites].slice(0, MAX_FAVORITES) })
}
export const markUsed = (key: string) => put({ recent: [key, ...current().recent.filter((x) => x !== key)].slice(0, MAX_RECENT) })

const subscribe = (f: () => void) => {
  subs.add(f)
  return () => subs.delete(f)
}
export const useLibraryLists = () => useSyncExternalStore(subscribe, current)
