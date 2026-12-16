import type { LinuxMachine } from '../runtime/kernel'
import type { ShellPty } from '../runtime/kernel-worker-host'
import type { ColorScheme } from './themes'
import { FitAddon } from '@xterm/addon-fit'
import { Terminal } from '@xterm/xterm'
import { downloadRestOfDisk, invalidateLinux, setBootStage } from '../runtime/kernel'
import { getTerminalTheme } from './themes'

export type TerminalState = 'booting' | 'ready' | 'error'

export const INTERCEPTED_CTRL_KEYS: Readonly<Record<string, string>> = {
  r: '\x12', // Ctrl+R: open / next older match (prevent browser reload)
  s: '\x13', // Ctrl+S: next newer match (prevent Save Page)
  p: '\x10', // Ctrl+P: previous match (prevent Print)
  n: '\x0E', // Ctrl+N: next match (prevent New Window)
  u: '\x15', // Ctrl+U: clear to line start (prevent View Source)
  k: '\x0B', // Ctrl+K: clear to line end (prevent browser search bar)
  g: '\x07', // Ctrl+G: cancel search (prevent Find Next)
}

// @xterm/xterm@6.0.0 DomRenderer uses the primary font's box-drawing metrics;
// Hack Nerd Font Mono with lineHeight: 1 keeps Jovial's ╭─ / ╰─ prompt connected.
const FONT_FAMILY = [
  '"Hack Nerd Font Mono"',
  '"JetBrains Mono Variable"',
  '"PingFang SC"',
  '"Hiragino Sans GB"',
  '"Noto Sans Mono CJK SC"',
  '"Microsoft YaHei"',
  'ui-monospace',
  'SFMono-Regular',
  'Menlo',
  'Consolas',
  'monospace',
].join(', ')

export async function loadTerminalFonts(): Promise<void> {
  if (!('fonts' in document))
    return
  const sample = 'zshireki ▎ ╭─╰──➤ (๑˃̵ᴗ˂̵)و'
  await Promise.allSettled([
    document.fonts.load('400 14px "Hack Nerd Font Mono"', sample),
    document.fonts.load('700 14px "Hack Nerd Font Mono"', sample),
    document.fonts.load('400 14px "JetBrains Mono Variable"', sample),
  ])
}

export class InteractiveTerminal {
  readonly term: Terminal
  readonly fit = new FitAddon()
  state: TerminalState = 'booting'
  errorMessage = ''
  cpus = 1

  readonly #container: HTMLElement
  readonly #onStateChange: (state: TerminalState, error?: string) => void
  readonly #onUserInput?: () => void
  readonly #resizeObserver: ResizeObserver
  #opened = false
  #pty: ShellPty | undefined
  #abort = new AbortController()
  #pumpTask: Promise<void> | undefined
  #resizeRaf: number | undefined

  constructor(
    container: HTMLElement,
    scheme: ColorScheme,
    onStateChange: (state: TerminalState, error?: string) => void,
    onUserInput?: () => void,
  ) {
    this.#container = container
    this.#onStateChange = onStateChange
    this.#onUserInput = onUserInput

    this.term = new Terminal({
      fontFamily: FONT_FAMILY,
      fontSize: 14,
      lineHeight: 1,
      letterSpacing: 0,
      fontWeight: 'normal',
      fontWeightBold: 'bold',
      cursorBlink: true,
      cursorStyle: 'bar',
      cursorWidth: 2,
      scrollback: 3000,
      overviewRuler: { width: 7, showTopBorder: false, showBottomBorder: false },
      theme: getTerminalTheme(scheme),
      allowProposedApi: false,
    })

    this.term.loadAddon(this.fit)

    // Intercept browser-reserved Ctrl shortcuts so Ctrl+R / Ctrl+S / Ctrl+P / Ctrl+U
    // go directly to the live Zsh PTY instead of reloading/saving/printing the page.
    this.term.attachCustomKeyEventHandler((event) => {
      if (event.ctrlKey && !event.altKey && !event.metaKey && !event.shiftKey) {
        const key = event.key.toLowerCase()
        const seq = INTERCEPTED_CTRL_KEYS[key]
        if (seq) {
          event.preventDefault()
          event.stopPropagation()
          if (event.type === 'keydown') {
            this.#onUserInput?.()
            this.send(seq)
          }
          return false
        }
      }
      if (event.type === 'keydown')
        this.#onUserInput?.()
      return true
    })

    this.term.onData((data) => {
      this.#writeToPty(data)
    })

    this.term.onResize(({ cols, rows }) => {
      this.#pty?.resize(cols, rows)
    })

    this.#resizeObserver = new ResizeObserver(() => {
      this.scheduleResize()
    })
    this.#resizeObserver.observe(container)
  }

  get cols(): number {
    return this.term.cols
  }

  get rows(): number {
    return this.term.rows
  }

  setTheme(scheme: ColorScheme): void {
    this.term.options.theme = getTerminalTheme(scheme)
  }

  resize(): void {
    if (this.#resizeRaf !== undefined) {
      cancelAnimationFrame(this.#resizeRaf)
      this.#resizeRaf = undefined
    }
    if (this.#opened && this.#container.clientWidth > 0 && this.#container.clientHeight > 0)
      this.fit.fit()
  }

  /** Coalesces rapid pointer-drag / ResizeObserver callbacks to one fit+PTY resize per animation frame. */
  scheduleResize(): void {
    if (this.#resizeRaf !== undefined)
      return
    this.#resizeRaf = requestAnimationFrame(() => {
      this.#resizeRaf = undefined
      if (this.#opened && this.#container.clientWidth > 0 && this.#container.clientHeight > 0)
        this.fit.fit()
    })
  }

  /** Opens xterm onto the DOM after webfonts finish loading so cell metrics are exact. */
  ensureOpen(): void {
    if (!this.#opened) {
      this.term.open(this.#container)
      this.#opened = true
    }
    this.resize()
  }

  focus(): void {
    this.term.focus()
  }

  send(data: string): void {
    this.#writeToPty(data)
    this.term.focus()
  }

  async type(text: string, delayMs = 45, signal?: AbortSignal): Promise<void> {
    for (const ch of text) {
      if (signal?.aborted)
        return
      this.#writeToPty(ch)
      await sleep(delayMs, signal)
    }
  }

  /** Returns the currently visible viewport rows as plain text (trimmed right). */
  screenText(): string {
    const buf = this.term.buffer.active
    const lines: string[] = []
    for (let y = 0; y < this.term.rows; y++) {
      const line = buf.getLine(buf.viewportY + y)
      lines.push(line ? line.translateToString(true) : '')
    }
    return lines.join('\n')
  }

  /** Returns the entire active scrollback + viewport buffer as plain text. */
  bufferText(): string {
    const buf = this.term.buffer.active
    const lines: string[] = []
    for (let y = 0; y < buf.length; y++) {
      const line = buf.getLine(y)
      lines.push(line ? line.translateToString(true) : '')
    }
    return lines.join('\n')
  }

  /** Resolves true once the guest emits OSC 777 matching `expected`, or false on abort/timeout. */
  waitForOsc777(expected: string, signal?: AbortSignal, timeoutMs = 8000): Promise<boolean> {
    if (signal?.aborted)
      return Promise.resolve(false)
    return new Promise((resolve) => {
      let settled = false
      const finish = (value: boolean) => {
        if (settled)
          return
        settled = true
        clearTimeout(timer)
        disposable.dispose()
        signal?.removeEventListener('abort', onAbort)
        resolve(value)
      }
      const disposable = this.term.parser.registerOscHandler(777, (data) => {
        if (data !== expected)
          return false
        finish(true)
        return true
      })
      const onAbort = () => finish(false)
      const timer = setTimeout(() => finish(false), timeoutMs)
      signal?.addEventListener('abort', onAbort, { once: true })
    })
  }

  async attach(machine: LinuxMachine, options: { reportBootStage?: boolean, focusOnReady?: boolean } = {}): Promise<void> {
    const { reportBootStage = true, focusOnReady = true } = options
    this.#abort.abort()
    this.#abort = new AbortController()
    const { signal } = this.#abort

    this.cpus = machine.cpus
    this.errorMessage = ''
    this.state = 'booting'
    this.#onStateChange('booting')
    if (reportBootStage)
      setBootStage('shell', { state: 'active' })

    this.ensureOpen()
    this.term.reset()
    this.resize()

    try {
      const ready = waitForReadyOsc(this.term, signal)
      const pty = await machine.vm.spawn(undefined, undefined, {
        cols: Math.max(40, this.term.cols),
        rows: Math.max(12, this.term.rows),
        user: 'root',
      })
      if (signal.aborted)
        return

      this.#pty = pty
      this.#pty.resize(this.term.cols, this.term.rows)
      this.#pumpTask = this.#pump(pty, signal)

      if (machine.notice)
        this.term.writeln(`\x1B[33m${machine.notice}\x1B[0m\r\n`)

      await Promise.race([
        ready,
        sleep(30_000, signal).then(() => {
          throw new Error('Zsh did not emit readiness prompt within 30s.')
        }),
      ])
      if (signal.aborted)
        return

      await new Promise<void>(resolve => this.term.write('', resolve))
      await waitForRender(this.term, signal)
      if (signal.aborted)
        return

      if (reportBootStage)
        setBootStage('shell', { state: 'done' })
      downloadRestOfDisk()
      this.state = 'ready'
      this.#onStateChange('ready')
      if (focusOnReady)
        this.term.focus()
    }
    catch (error) {
      if (signal.aborted)
        return
      const message = error instanceof Error ? error.message : String(error)
      this.#pty = undefined
      invalidateLinux()
      if (reportBootStage)
        setBootStage('shell', { state: 'failed' })
      this.errorMessage = message
      this.state = 'error'
      this.#onStateChange('error', message)
    }
  }

  async dispose(): Promise<void> {
    if (this.#resizeRaf !== undefined) {
      cancelAnimationFrame(this.#resizeRaf)
      this.#resizeRaf = undefined
    }
    this.#abort.abort()
    this.#resizeObserver.disconnect()
    await this.#pumpTask?.catch(() => {})
    this.term.dispose()
  }

  #writeToPty(data: string): void {
    if (!this.#pty || this.#abort.signal.aborted)
      return
    void this.#pty.write(data).catch((error) => {
      if (this.#abort.signal.aborted)
        return
      this.#pty = undefined
      invalidateLinux()
      const message = error instanceof Error ? error.message : String(error)
      this.errorMessage = message
      this.state = 'error'
      this.#onStateChange('error', message)
    })
  }

  async #pump(pty: ShellPty, signal: AbortSignal): Promise<void> {
    try {
      await pty.output.pipeTo(
        new WritableStream<Uint8Array>({
          write: bytes => new Promise<void>(resolve => this.term.write(bytes, resolve)),
        }),
        { signal },
      )
      const end = await pty.ended
      if (signal.aborted)
        return
      if (end.type === 'lost') {
        this.#pty = undefined
        invalidateLinux()
        this.errorMessage = 'Linux VM session terminated unexpectedly. Click Try again to restart.'
        this.state = 'error'
        this.#onStateChange('error', this.errorMessage)
        return
      }
      this.term.writeln('\r\n\x1B[2m[shell exited — click Reset to open a fresh session]\x1B[0m')
    }
    catch (error) {
      if (signal.aborted)
        return
      this.#pty = undefined
      invalidateLinux()
      const message = error instanceof Error ? error.message : String(error)
      this.errorMessage = message || 'Linux VM session crashed unexpectedly.'
      this.state = 'error'
      this.#onStateChange('error', this.errorMessage)
    }
  }
}

function waitForReadyOsc(term: Terminal, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const disposable = term.parser.registerOscHandler(777, (data) => {
      if (data !== 'zshireki-ready')
        return false
      cleanup()
      resolve()
      return true
    })
    const onAbort = () => {
      cleanup()
      reject(signal.reason ?? new DOMException('Aborted', 'AbortError'))
    }
    const cleanup = () => {
      disposable.dispose()
      signal.removeEventListener('abort', onAbort)
    }
    signal.addEventListener('abort', onAbort, { once: true })
    if (signal.aborted)
      onAbort()
  })
}

function waitForRender(term: Terminal, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const disposable = term.onRender(() => {
      cleanup()
      resolve()
    })
    const onAbort = () => {
      cleanup()
      reject(signal.reason ?? new DOMException('Aborted', 'AbortError'))
    }
    const cleanup = () => {
      disposable.dispose()
      signal.removeEventListener('abort', onAbort)
    }
    signal.addEventListener('abort', onAbort, { once: true })
    if (signal.aborted)
      onAbort()
    else
      term.refresh(0, Math.max(0, term.rows - 1))
  })
}

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal?.aborted) {
      resolve()
      return
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    const onAbort = () => {
      clearTimeout(timer)
      resolve()
    }
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}
