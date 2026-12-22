/**
 * A section's CSS ID as the site accepts it (webbuilder cssIDRE: a letter, then letters, digits,
 * - and _, at most 64), from what a person types (patch 0052): Turkish and other accented letters
 * lose their marks ("hakkımızda" → "hakkimizda"), a leading # and anything else that cannot be in
 * an id go, spaces become -, and it starts at the first letter. "" = no ID.
 */
export function cssIdOf(v: string): string {
  const plain = v
    .replace(/ı/g, 'i')
    .replace(/İ/g, 'I')
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/ß/g, 'ss')
  return plain
    .replace(/\s+/g, '-')
    .replace(/[^A-Za-z0-9_-]/g, '')
    .replace(/^[^A-Za-z]+/, '')
    .slice(0, 64)
}
