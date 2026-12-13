import type { ITheme } from '@xterm/xterm'

export type ColorScheme = 'dark' | 'light'

/**
 * Calibrated ANSI-16 terminal themes tailored to zshireki's lipgloss + chroma highlight slots:
 *   cyan / brightCyan  -> active gutter `▎ ` & search prompt `❯ `
 *   green              -> shell command names
 *   yellow             -> strings & focused search match underline
 *   blue               -> shell keywords
 *   magenta            -> shell operators (`|`, `&&`, `;`) — warm muted coral, never neon purple
 */
export const DARK_TERMINAL_THEME: ITheme = {
  background: '#0d0f12',
  foreground: '#e6edf3',
  cursor: '#39c5cf',
  cursorAccent: '#0d0f12',
  selectionBackground: 'rgba(57, 197, 207, 0.24)',
  black: '#1c2128',
  red: '#f47067',
  green: '#6ee7b7',
  yellow: '#f2c97d',
  blue: '#6cb6ff',
  magenta: '#e28f9d',
  cyan: '#39c5cf',
  white: '#cdd9e5',
  brightBlack: '#6e7681',
  brightRed: '#ff938a',
  brightGreen: '#86efac',
  brightYellow: '#fde047',
  brightBlue: '#93c5fd',
  brightMagenta: '#f0a6b3',
  brightCyan: '#56d4dd',
  brightWhite: '#ffffff',
}

export const LIGHT_TERMINAL_THEME: ITheme = {
  background: '#fdfdfd',
  foreground: '#181c22',
  cursor: '#0e7490',
  cursorAccent: '#fdfdfd',
  selectionBackground: 'rgba(14, 116, 144, 0.18)',
  black: '#1f2937',
  red: '#c9342b',
  green: '#157a50',
  yellow: '#9a5b08',
  blue: '#1d5fa7',
  magenta: '#9f3b58',
  cyan: '#0e7490',
  white: '#e5e7eb',
  brightBlack: '#6b7280',
  brightRed: '#dc2626',
  brightGreen: '#16a34a',
  brightYellow: '#b45309',
  brightBlue: '#2563eb',
  brightMagenta: '#be185d',
  brightCyan: '#0891b2',
  brightWhite: '#ffffff',
}

export function getTerminalTheme(scheme: ColorScheme): ITheme {
  return scheme === 'light' ? LIGHT_TERMINAL_THEME : DARK_TERMINAL_THEME
}
