import type { InteractiveTerminal } from './terminal/terminal'
import { sleep } from './terminal/terminal'

export interface PresetDemo {
  id: string
  label: string
  detail: string
  tag: string
  run: (term: InteractiveTerminal, signal: AbortSignal) => Promise<void>
}

const POLL_INTERVAL_MS = 40
const DEFAULT_WAIT_MS = 9000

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

function isHtopOpen(screen: string): boolean {
  return screen.includes('F10Quit') || (screen.includes('PID') && screen.includes('Mem['))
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

// Matches Jovial's bottom prompt line (clean git, dirty git, or non-git) with an empty input buffer.
const JOVIAL_CLEAN_PROMPT_RE = /^╰─(?:\(๑˃̵ᴗ˂̵\)و|\(ﾉ˚Д˚\)ﾉ|─➤)$/

export function isCleanPrompt(screen: string): boolean {
  if (isWidgetOpen(screen) || isHtopOpen(screen) || screen.includes('^R/↓ next'))
    return false
  return JOVIAL_CLEAN_PROMPT_RE.test(lastNonEmptyLine(screen))
}

async function resetPrompt(term: InteractiveTerminal, signal: AbortSignal): Promise<boolean> {
  const screen = term.screenText()

  // Exit htop cleanly if it is currently occupying the alternate screen.
  if (isHtopOpen(screen)) {
    term.send('q')
    if (!await waitForScreen(term, s => !isHtopOpen(s), signal))
      return false
  }

  // Exit any open zshireki widget with Esc first.
  if (isWidgetOpen(term.screenText()) || term.screenText().includes('^R/↓ next')) {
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
    term.send('\x15')
    await sleep(35, signal)
  }

  return !signal.aborted
}

export const PRESET_DEMOS: readonly PresetDemo[] = [
  {
    id: 'inline',
    label: 'Inline Ctrl+R',
    detail: 'Preserves Jovial’s two-line prompt and opens a 15-row preview inline underneath.',
    tag: 'Prompt preserved',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      await waitForScreen(term, s => isWidgetOpen(s) && s.includes('╭─'), signal)
    },
  },
  {
    id: 'multiword',
    label: 'Multi-word: docker prod',
    detail: 'Space-separated unordered AND filtering, live match highlight, and ^R stepping.',
    tag: 'Multi-word AND',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('docker prod', 50, signal)
      const filtered = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('docker prod') && s.includes('compose.prod.yml') && s.includes('logs -f'),
        signal,
      )
      if (!filtered)
        return
      await sleep(360, signal)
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
    id: 'long-wrap',
    label: 'Long 220+ char wrap',
    detail: 'Wraps 250-char single-line commands cleanly with a continuous left focus bar and zero trailing spaces.',
    tag: '250+ chars',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('reconcile', 50, signal)
      await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('payments/reconcile') && s.includes('X-Trace-Id'),
        signal,
      )
    },
  },
  {
    id: 'multiline-scroll',
    label: '5–20 line scroll',
    detail: 'Smoothly scrolls 20-, 15-, 10-, and 5-line blocks inside 15 rows and inserts all 20 lines intact.',
    tag: '5 / 10 / 15 / 20 lines',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('production gateway', 45, signal)
      // 1. 20-line kubectl Deployment YAML with `… (+N lines)` truncation
      const saw20 = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('apiVersion: apps/v1') && s.includes('… (+'),
        signal,
      )
      if (!saw20)
        return
      await sleep(650, signal)
      if (signal.aborted)
        return

      // 2. Step down to 15-line multi-service rollout check loop
      term.send('\x1B[B')
      const saw15 = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('for svc in gateway billing worker search'),
        signal,
      )
      if (!saw15)
        return
      await sleep(550, signal)
      if (signal.aborted)
        return

      // 3. Step down to 10-line SQL latency report
      term.send('\x1B[B')
      const saw10 = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('gateway_request_logs') && s.includes('p95_ms'),
        signal,
      )
      if (!saw10)
        return
      await sleep(550, signal)
      if (signal.aborted)
        return

      // 4. Step down to 5-line curl | jq | column -t pipeline
      term.send('\x1B[B')
      const saw5 = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('v1/deployments') && s.includes('column -t'),
        signal,
      )
      if (!saw5)
        return
      await sleep(550, signal)
      if (signal.aborted)
        return

      // 5. Return to 20-line YAML and press Enter to insert all 20 lines into ZLE
      term.send('\x1B[A')
      await sleep(90, signal)
      term.send('\x1B[A')
      await sleep(90, signal)
      term.send('\x1B[A')
      const backTo20 = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('apiVersion: apps/v1') && s.includes('… (+'),
        signal,
      )
      if (!backTo20 || signal.aborted)
        return
      await sleep(360, signal)
      if (signal.aborted || !isWidgetOpen(term.screenText()))
        return
      term.send('\r')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('apiVersion: apps/v1') && s.includes('EOF'),
        signal,
      )
    },
  },
  {
    id: 'multiline-esc',
    label: 'Multiline prompt + Esc',
    detail: 'Types a 2-line curl / jq buffer, opens Ctrl+R, then Esc restores both lines and Jovial intact.',
    tag: 'Lossless Esc',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      await term.type('curl', 55, signal)
      if (!await waitForScreen(term, s => lastNonEmptyLine(s).includes('curl'), signal))
        return
      // Alt+Enter (ESC + CR -> Zsh self-insert-unmeta) inserts a literal newline inside $LBUFFER.
      term.send('\x1B\r')
      await sleep(80, signal)
      await term.type('  jq', 55, signal)
      const typedTwoLines = await waitForScreen(
        term,
        s => s.includes('curl') && lastNonEmptyLine(s).includes('jq'),
        signal,
      )
      if (!typedTwoLines)
        return
      await sleep(220, signal)
      if (signal.aborted)
        return

      term.send('\x12')
      const opened = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('v1/deployments'),
        signal,
      )
      if (!opened)
        return
      await sleep(650, signal)
      if (signal.aborted || !isWidgetOpen(term.screenText()))
        return

      term.send('\x1B')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('╭─') && s.includes('curl') && lastNonEmptyLine(s).includes('jq'),
        signal,
      )
    },
  },
  {
    id: 'htop-jovial',
    label: 'Live htop & Jovial',
    detail: 'Launch real htop in Alpine Linux with Fast Syntax Highlighting — press q anytime to exit.',
    tag: 'Real Alpine tools',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      await term.type('htop', 65, signal)
      if (!await waitForScreen(term, s => lastNonEmptyLine(s).includes('htop'), signal))
        return
      await sleep(260, signal)
      if (signal.aborted)
        return
      term.send('\r')
      await waitForScreen(term, isHtopOpen, signal)
    },
  },
]
