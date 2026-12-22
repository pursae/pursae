/**
 * Light / dark mode of the editor's own interface (builder menu, last row). It never touches the
 * page: ./ui-theme.css keeps the canvas on its own colours. The choice is kept in this browser.
 */
export type UiTheme = 'dark' | 'light'

export const UI_THEME_KEY = 'pursae-builder-ui-theme'

export function uiTheme(): UiTheme {
  return document.documentElement.dataset.wbUi === 'light' ? 'light' : 'dark'
}

function apply(theme: UiTheme) {
  if (theme === 'light') document.documentElement.dataset.wbUi = 'light'
  else delete document.documentElement.dataset.wbUi
}

/** Applies the stored choice (dark when there is none); called before the editor first draws. */
export function initUiTheme() {
  try {
    apply(localStorage.getItem(UI_THEME_KEY) === 'light' ? 'light' : 'dark')
  } catch {
    apply('dark') // storage blocked
  }
}

export function setUiTheme(theme: UiTheme) {
  apply(theme)
  try {
    localStorage.setItem(UI_THEME_KEY, theme)
  } catch {
    /* storage blocked: the choice lasts until the page is left */
  }
}
