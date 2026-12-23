/**
 * Turkish strings added to the theme library dialog (ThemeLibraryDialog.tsx), kept beside it so the
 * dialog adds no lines to the shared host catalog (./i18n-tr.ts). tl() falls back to the host's t().
 */
import { lang, type Vars } from '@/builder/i18n'
import { t as hostT } from './i18n'

const tr: Record<string, string> = {
  'Open in the editor': 'Editörde aç', // i18n-ignore
  'Some buttons and links lead to pages this site does not have:': 'Bazı düğme ve bağlantılar sitenizde olmayan sayfalara gidiyor:', // i18n-ignore
  'Change the links': 'Bağlantıları değiştirin', // i18n-ignore
  'Import the theme’s missing pages too, make pages at these addresses, or change the links.': 'Temanın eksik sayfalarını da içe aktarın, bu adreslerde sayfa oluşturun ya da bağlantıları değiştirin.', // i18n-ignore
  "This theme includes a shop, but Pursae Commerce is off. Its shop links are left out of the menus; buttons in the design that lead to shop pages show “page not found” until you turn Pursae Commerce on under Plugins.": "Bu tema bir mağaza içeriyor ama Pursae Commerce kapalı. Mağaza bağlantıları menülere eklenmez; tasarımdaki mağazaya giden düğmeler ise Pursae Commerce'i Eklentiler'den açana kadar “sayfa bulunamadı” gösterir.", // i18n-ignore
}

/** The dialog's string `source` in the editor's language. */
export function tl(source: string, vars?: Vars): string {
  if (lang() === 'tr' && tr[source]) {
    const msg = tr[source]
    return vars ? msg.replace(/\{(\w+)\}/g, (m, k: string) => (k in vars ? String(vars[k] ?? '') : m)) : msg
  }
  return hostT(source, vars)
}
