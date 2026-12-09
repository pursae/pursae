/**
 * Turkish strings added to the theme library dialog (ThemeLibraryDialog.tsx), kept beside it so the
 * dialog adds no lines to the shared host catalog (./i18n-tr.ts). tl() falls back to the host's t().
 */
import { lang, type Vars } from '@/builder/i18n'
import { t as hostT } from './i18n'

const tr: Record<string, string> = {
  'Open in the editor': 'Editörde aç', // i18n-ignore
  'Exact copy of the classic theme': 'Klasik temanın birebir kopyası', // i18n-ignore
  'The theme’s own design, 1:1, with all its demo pages and posts': 'Temanın kendi tasarımı, birebir; tüm örnek sayfaları ve yazılarıyla', // i18n-ignore
  'Header and footer as Theme Builder templates, and the header menu': 'Tema oluşturucu şablonu olarak üst ve alt bilgi, üst menü', // i18n-ignore
  'Every text, image and link stays editable in place in the editor.': 'Her yazı, görsel ve bağlantı editörde yerinde düzenlenebilir.', // i18n-ignore
  'Next you see what will be created and confirm it; nothing changes on your site before that, and the import can be removed later in one step.': 'Sonraki adımda nelerin oluşturulacağını görüp onaylarsınız; o zamana kadar sitenizde hiçbir şey değişmez, içe aktarma daha sonra tek adımda kaldırılabilir.', // i18n-ignore
  'Continue': 'Devam', // i18n-ignore
  'Preparing the theme…': 'Tema hazırlanıyor…', // i18n-ignore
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
