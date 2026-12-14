import type { ColorScheme } from './terminal/themes'

const STORAGE_KEY = 'zshireki-color-scheme'

type ThemeListener = (scheme: ColorScheme) => void
const listeners = new Set<ThemeListener>()

export function getColorScheme(): ColorScheme {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'
}

export function subscribeColorScheme(listener: ThemeListener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function applyColorScheme(scheme: ColorScheme, persist = false): void {
  document.documentElement.dataset.theme = scheme
  if (persist) {
    try {
      localStorage.setItem(STORAGE_KEY, scheme)
    }
    catch {}
  }

  const toggle = document.getElementById('theme-toggle')
  const label = document.getElementById('theme-toggle-label')
  const next = scheme === 'dark' ? 'light' : 'dark'
  toggle?.setAttribute('aria-label', `Switch to ${next} theme`)
  toggle?.setAttribute('title', `Switch to ${next} theme and refresh Jovial prompt colors`)
  if (label)
    label.textContent = next === 'light' ? 'Light theme' : 'Dark theme'

  const meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  if (meta) {
    const pageBg = getComputedStyle(document.documentElement).getPropertyValue('--page-bg').trim()
    meta.content = pageBg || (scheme === 'light' ? '#eaedf2' : '#05070a')
  }

  for (const listener of listeners)
    listener(scheme)
}

export function restoreColorScheme(): ColorScheme {
  let scheme = getColorScheme()
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'light' || saved === 'dark')
      scheme = saved
  }
  catch {}
  applyColorScheme(scheme, false)
  return scheme
}

export function toggleColorScheme(): ColorScheme {
  const next: ColorScheme = getColorScheme() === 'dark' ? 'light' : 'dark'
  applyColorScheme(next, true)
  return next
}
