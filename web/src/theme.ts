// Light or dark: the person's choice, or the computer's setting ("system").
// public/theme.js applies the same rule before the app starts.

export type ThemeChoice = 'system' | 'light' | 'dark'

const key = 'seealso.theme'
const query = () => window.matchMedia('(prefers-color-scheme: dark)')

export function themeChoice(): ThemeChoice {
  const stored = localStorage.getItem(key)
  return stored === 'light' || stored === 'dark' ? stored : 'system'
}

function apply(choice: ThemeChoice) {
  const dark = choice === 'dark' || (choice === 'system' && query().matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
}

export function setThemeChoice(choice: ThemeChoice) {
  if (choice === 'system') localStorage.removeItem(key)
  else localStorage.setItem(key, choice)
  apply(choice)
}

/** The theme in effect now. */
export const isDark = () => document.documentElement.dataset.theme === 'dark'

/** Follows the computer's setting while the choice is "system". */
export function watchSystemTheme() {
  apply(themeChoice())
  query().addEventListener('change', () => themeChoice() === 'system' && apply('system'))
}
