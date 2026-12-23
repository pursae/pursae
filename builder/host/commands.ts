/**
 * The host's commands for the editor's command search (BuilderHost.commands): what the rows of the
 * builder menu open, each with the other names people look for.
 */
import { CalendarClock, History, ListFilter, MapPin, Moon, PanelTop, Settings2, SlidersHorizontal, Sun } from 'lucide-react'
import type { HostCommand } from '@/builder/host'
import type { CmsHost } from './cms-host'
import { t } from './i18n'
import type { PageToolsController } from './page-tools'
import type { SiteSettingsController } from './site-settings'
import type { PopupController, RevisionsController } from './tools'
import { setUiTheme, uiTheme } from './ui-theme'

export interface CommandSources {
  host: CmsHost
  /** null: this user may not change the site settings. */
  siteSettings: SiteSettingsController | null
  pageTools: PageToolsController | null
  revisions: RevisionsController
  popup: PopupController | null
}

export function hostCommands({ host, siteSettings, pageTools, revisions, popup }: CommandSources): HostCommand[] {
  const out: HostCommand[] = []
  if (siteSettings)
    out.push({ id: 'site-settings', label: t('Site settings'), icon: Settings2, run: () => siteSettings.open(), words: `site title logo icon homepage additional css colors fonts variables ${t('title logo icon homepage css colors fonts variables')}` })
  if (pageTools?.available && pageTools.getState().panels) out.push({ id: 'page-tools', label: t('Page tools'), icon: SlidersHorizontal, run: () => pageTools.open(), words: `seo languages translation ${t('seo languages translation')}` })
  if (popup) out.push({ id: 'popup', label: t('Popup settings'), icon: PanelTop, run: popup.open, words: `trigger delay modal ${t('trigger delay')}` })
  const templates = host.templates
  if (templates) {
    out.push({ id: 'conditions', label: t('Display Conditions'), icon: ListFilter, run: () => void templates.openConditions('edit'), words: `where show pages ${t('where it shows')}` })
    out.push({ id: 'preview-as', label: t('Preview as'), icon: MapPin, run: () => templates.openPreview() })
  }
  if (host.schedule.available) out.push({ id: 'schedule', label: t('Schedule publish'), icon: CalendarClock, run: host.schedule.open, words: `date time later ${t('date time later')}` })
  out.push({ id: 'revisions', label: t('Revisions'), icon: History, run: revisions.open, words: `history versions restore old ${t('history versions restore')}` })
  const light = uiTheme() === 'light'
  out.push({ id: 'ui-theme', label: light ? t('Dark mode') : t('Light mode'), icon: light ? Moon : Sun, run: () => setUiTheme(light ? 'dark' : 'light'), words: `theme dark light mode night ${t('dark light theme night')}` })
  return out
}
