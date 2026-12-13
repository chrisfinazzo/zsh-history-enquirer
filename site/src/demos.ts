import type { InteractiveTerminal } from './terminal/terminal'
import { sleep } from './terminal/terminal'

export interface QuickTryDemo {
  id: string
  label: string
  hint: string
  run: (term: InteractiveTerminal, signal: AbortSignal) => Promise<void>
}

const POLL_INTERVAL_MS = 40
const DEFAULT_WAIT_MS = 8000

async function waitForScreen(
  term: InteractiveTerminal,
  predicate: (screen: string) => boolean,
  signal: AbortSignal,
  timeoutMs = DEFAULT_WAIT_MS,
): Promise<boolean> {
  const deadline = Date.now() + timeoutMs
  while (!signal.aborted) {
    if (predicate(term.screenText()))
      return true
    if (Date.now() >= deadline)
      return false
    await sleep(POLL_INTERVAL_MS, signal)
  }
  return false
}

function isWidgetOpen(screen: string): boolean {
  return screen.includes('▎')
}

function lastNonEmptyLine(screen: string): string {
  const lines = screen.split('\n')
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i].trimEnd()
    if (line.length > 0)
      return line
  }
  return ''
}

function isCleanPrompt(screen: string): boolean {
  if (isWidgetOpen(screen) || screen.includes('^R/↓ next'))
    return false
  return /(?:^|\s)❯$/.test(lastNonEmptyLine(screen))
}

function cursorCellOffset(term: InteractiveTerminal): number {
  const buf = term.term.buffer.active
  return buf.cursorY * term.cols + buf.cursorX
}

async function resetPrompt(term: InteractiveTerminal, signal: AbortSignal): Promise<boolean> {
  // Exit any open zshireki widget with Esc first, then clear any active single/multiline ZLE buffer via Ctrl+C.
  const screen = term.screenText()
  if (isWidgetOpen(screen) || screen.includes('^R/↓ next')) {
    term.send('\x1B')
    if (!await waitForScreen(term, s => !isWidgetOpen(s) && !s.includes('^R/↓ next'), signal))
      return false
  }

  if (!isCleanPrompt(term.screenText())) {
    term.send('\x03')
    if (!await waitForScreen(term, isCleanPrompt, signal))
      return false
  }
  else {
    // Clear any whitespace-only buffer without printing an extra blank prompt line.
    term.send('\x15')
    await sleep(30, signal)
  }

  return !signal.aborted
}

export const QUICK_TRY_DEMOS: readonly QuickTryDemo[] = [
  {
    id: 'inline',
    label: 'Ctrl+R Inline',
    hint: 'Open inline list right beneath the prompt',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      await waitForScreen(term, isWidgetOpen, signal)
    },
  },
  {
    id: 'multiword',
    label: 'Multi-word: docker prod',
    hint: 'Unordered AND filter + Ctrl+R stepping',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('docker prod', 55, signal)
      const filtered = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('docker prod') && s.includes('compose.prod.yml') && s.includes('logs -f'),
        signal,
      )
      if (!filtered)
        return
      await sleep(320, signal)
      if (signal.aborted)
        return
      const beforeStep = term.screenText()
      term.send('\x12')
      await waitForScreen(
        term,
        s => s !== beforeStep && isWidgetOpen(s) && s.includes('restart api-gateway'),
        signal,
      )
    },
  },
  {
    id: 'multiline',
    label: 'Multiline: curl jq',
    hint: '3-line command with ▎ gutter + Enter insert',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      await term.type('curl', 55, signal)
      if (!await waitForScreen(term, s => lastNonEmptyLine(s).endsWith('curl'), signal))
        return
      term.send('\x12')
      // Guard Enter behind confirmed widget rendering so slow devices never execute bare `curl`.
      const opened = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('curl -sS') && s.includes('jq -r') && s.includes('column -t'),
        signal,
      )
      if (!opened)
        return
      await sleep(450, signal)
      if (signal.aborted || !isWidgetOpen(term.screenText()))
        return
      term.send('\r')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('curl -sS') && s.includes('column -t'),
        signal,
      )
    },
  },
  {
    id: 'midline-esc',
    label: 'Mid-line Esc',
    hint: 'Press Ctrl+R mid-line and Esc to preserve $RBUFFER',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      const rbuffer = ' --tail=50'
      await term.type(`kubectl logs${rbuffer}`, 45, signal)
      if (!await waitForScreen(term, s => lastNonEmptyLine(s).includes(`kubectl logs${rbuffer}`), signal))
        return

      // Move hardware cursor left onto the boundary between `logs` ($LBUFFER) and ` --tail=50` ($RBUFFER).
      const endPos = cursorCellOffset(term)
      for (let i = 0; i < rbuffer.length; i++) {
        if (signal.aborted)
          return
        term.send('\x1B[D')
        await sleep(25, signal)
      }
      if (!await waitForScreen(term, () => cursorCellOffset(term) <= endPos - rbuffer.length, signal))
        return

      await sleep(140, signal)
      if (signal.aborted)
        return
      term.send('\x12')
      const opened = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('kubectl logs') && s.includes('api-gateway'),
        signal,
      )
      if (!opened)
        return

      await term.type(' prod', 55, signal)
      const narrowed = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('kubectl logs prod') && s.includes('api-gateway'),
        signal,
      )
      if (!narrowed)
        return

      await sleep(480, signal)
      if (signal.aborted)
        return
      term.send('\x1B')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('kubectl logs prod --tail=50'),
        signal,
      )
    },
  },
  {
    id: 'cjk',
    label: 'Unicode / CJK',
    hint: 'Double-width Chinese text alignment & highlight',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('超时', 85, signal)
      await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('数据库连接超时') && s.includes('支付回调超时'),
        signal,
      )
    },
  },
]
