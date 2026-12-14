import type { ITheme } from '@xterm/xterm'

export type ColorScheme = 'dark' | 'light'

/**
 * Reads the displayed CSS terminal surface tokens so @xterm/xterm@6.0.0 answers OSC 11
 * with the exact background color rendered in the viewport, letting Jovial auto-detect
 * dark vs light palette cleanly.
 * Reference: @xterm/xterm@6.0.0 src/browser/CoreBrowserTerminal.ts
 */
export function getTerminalTheme(scheme: ColorScheme): ITheme {
  const css = getComputedStyle(document.documentElement)
  const token = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback
  const light = scheme === 'light'

  return {
    background: token('--terminal-bg', light ? '#f6f5f1' : '#1e202c'),
    foreground: token('--terminal-fg', light ? '#242938' : '#f2f4f8'),
    cursor: token('--terminal-accent', light ? '#166d7e' : '#56d4e4'),
    cursorAccent: token('--terminal-bg', light ? '#f6f5f1' : '#1e202c'),
    selectionBackground: token('--terminal-selection', light ? '#cad8ea' : '#3a4058'),
    ...(light
      ? {
          black: '#242938',
          red: '#b93838',
          green: '#2a6f42',
          yellow: '#8f5f16',
          blue: '#265c96',
          magenta: '#9a3e5e',
          cyan: '#166d7e',
          white: '#dcdbd4',
          brightBlack: '#667085',
          brightRed: '#c94141',
          brightGreen: '#318049',
          brightYellow: '#9f6a12',
          brightBlue: '#2f6cad',
          brightMagenta: '#ad496d',
          brightCyan: '#147f91',
          brightWhite: '#ffffff',
        }
      : {
          black: '#161822',
          red: '#f2777a',
          green: '#8bd49c',
          yellow: '#ecc47d',
          blue: '#79b2f2',
          magenta: '#e594a6',
          cyan: '#56d4e4',
          white: '#dce2ec',
          brightBlack: '#768099',
          brightRed: '#ff9699',
          brightGreen: '#a8e8b6',
          brightYellow: '#fae09b',
          brightBlue: '#9fc8ff',
          brightMagenta: '#f2afc0',
          brightCyan: '#7ee6f2',
          brightWhite: '#ffffff',
        }),
  }
}
