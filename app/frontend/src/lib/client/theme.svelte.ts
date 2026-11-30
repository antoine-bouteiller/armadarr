type ThemePreference = 'light' | 'system' | 'dark'

// Keep the key and values in sync with the inline script in src/app.html.
const storageKey = 'armadarr-theme'

const stored = localStorage.getItem(storageKey)

export const theme = $state<{ preference: ThemePreference }>({ preference: stored === 'light' || stored === 'dark' ? stored : 'system' })

export const setTheme = (preference: ThemePreference) => {
  theme.preference = preference
  if (preference === 'system') {
    localStorage.removeItem(storageKey)
    document.documentElement.removeAttribute('data-theme')
  } else {
    localStorage.setItem(storageKey, preference)
    document.documentElement.setAttribute('data-theme', preference)
  }
}
