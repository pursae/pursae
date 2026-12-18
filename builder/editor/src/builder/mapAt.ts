/**
 * Map location of a section (patch 0033): what the author pasted (an OpenStreetMap or Google Maps link,
 * or "latitude, longitude") → coordinates; and the OpenStreetMap embed for them. The page stores only
 * "lat,lon,zoom" (data-wb-map); the site runtime builds the iframe when the visitor asks for the map,
 * so nothing loads from openstreetmap.org before that click.
 */
export interface MapAt {
  lat: number
  lon: number
  zoom: number
}

const ok = (lat: number, lon: number, zoom: number): MapAt | null =>
  isFinite(lat) && isFinite(lon) && Math.abs(lat) <= 90 && Math.abs(lon) <= 180 ? { lat, lon, zoom: Math.min(19, Math.max(3, Math.round(isFinite(zoom) ? zoom : 16))) } : null

/** Coordinates from a pasted link or "lat, lon"; null when there are none. */
export function parseMapAt(v?: string): MapAt | null {
  const s = (v ?? '').trim()
  if (!s) return null
  let m = s.match(/#map=(\d{1,2})\/(-?\d+(?:\.\d+)?)\/(-?\d+(?:\.\d+)?)/) // openstreetmap.org/#map=Z/LAT/LON
  if (m) return ok(+m[2], +m[3], +m[1])
  m = s.match(/[?&]mlat=(-?\d+(?:\.\d+)?)&mlon=(-?\d+(?:\.\d+)?)/) // OSM marker link
  if (m) return ok(+m[1], +m[2], 16)
  m = s.match(/@(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?)(?:,(\d+(?:\.\d+)?)z)?/) // google.com/maps/@LAT,LON,Zz
  if (m) return ok(+m[1], +m[2], m[3] ? +m[3] : 16)
  m = s.match(/[?&](?:q|ll|query)=(-?\d+(?:\.\d+)?),\s*(-?\d+(?:\.\d+)?)/) // ?q=LAT,LON
  if (m) return ok(+m[1], +m[2], 16)
  m = s.match(/^(-?\d+(?:\.\d+)?)\s*[,;\s]\s*(-?\d+(?:\.\d+)?)$/) // "LAT, LON"
  if (m) return ok(+m[1], +m[2], 16)
  return null
}

/** The data-wb-map value. */
export const mapAttr = (p: MapAt) => `${p.lat.toFixed(6)},${p.lon.toFixed(6)},${p.zoom}`

/** data-wb-map value → coordinates (validated again: the runtime trusts nothing on the page). */
export const readMapAttr = (v?: string): MapAt | null => {
  const m = (v ?? '').match(/^(-?\d+(?:\.\d+)?),(-?\d+(?:\.\d+)?),(\d{1,2})$/)
  return m ? ok(+m[1], +m[2], +m[3]) : null
}

/** OpenStreetMap's embeddable map around the point, with a marker. */
export function osmEmbedUrl(p: MapAt): string {
  const dLon = (360 / 2 ** p.zoom) * 1.6
  const dLat = dLon * Math.cos((p.lat * Math.PI) / 180) * 0.6
  const f = (n: number) => n.toFixed(6)
  const bbox = [p.lon - dLon / 2, p.lat - dLat / 2, p.lon + dLon / 2, p.lat + dLat / 2].map(f).join(',')
  return `https://www.openstreetmap.org/export/embed.html?bbox=${bbox}&layer=mapnik&marker=${f(p.lat)},${f(p.lon)}`
}

/** A link that opens the place (or the address search) on openstreetmap.org. */
export function osmLink(p: MapAt | null, address?: string): string | null {
  if (p) return `https://www.openstreetmap.org/?mlat=${p.lat.toFixed(6)}&mlon=${p.lon.toFixed(6)}#map=${p.zoom}/${p.lat.toFixed(6)}/${p.lon.toFixed(6)}`
  const a = (address ?? '').replace(/<[^>]+>/g, '').trim()
  return a ? `https://www.openstreetmap.org/search?query=${encodeURIComponent(a)}` : null
}
