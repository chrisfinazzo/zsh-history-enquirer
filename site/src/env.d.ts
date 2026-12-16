/// <reference types="vite/client" />

declare const __UNKERNEL_VERSION__: string
declare const __KERNEL_WASM_BYTES__: number

interface ZshirekiDemoHandle {
  readonly state: 'booting' | 'ready' | 'error'
  readonly cpus: number
  readonly cols: number
  readonly rows: number
  readonly tool: 'zshireki' | 'fzf' | 'builtin'
  screenText: () => string
  bufferText: () => string
  send: (data: string) => void
  type: (text: string, delayMs?: number) => Promise<void>
  runChip: (id: string) => Promise<void>
  selectTool: (tool: 'zshireki' | 'fzf' | 'builtin') => Promise<void>
  setTheme: (scheme: 'dark' | 'light') => void
}

interface Window {
  __ZSHIREKI_DEMO__?: ZshirekiDemoHandle
}
