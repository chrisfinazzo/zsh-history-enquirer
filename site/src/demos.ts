import type { InteractiveTerminal } from './terminal/terminal'
import { sleep } from './terminal/terminal'

export interface PresetDemo {
  id: string
  index: string
  label: string
  detail: string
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
  if (isWidgetOpen(screen) || screen.includes('^R/↓ next'))
    return false
  return JOVIAL_CLEAN_PROMPT_RE.test(lastNonEmptyLine(screen))
}

async function resetPrompt(term: InteractiveTerminal, signal: AbortSignal): Promise<boolean> {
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
    index: '01',
    label: 'Inline Ctrl+R',
    detail: 'Open Ctrl+R inline directly beneath Jovial’s two-line prompt with zero alt-screen.',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      await waitForScreen(term, s => isWidgetOpen(s) && s.includes('╭─'), signal)
    },
  },
  {
    id: 'multiword',
    index: '02',
    label: 'Multi-word AND',
    detail: 'Type reversed terms (`prod docker`) for unordered AND matching and step with ^R.',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('prod docker', 50, signal)
      const filtered = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('prod docker') && s.includes('compose.prod.yml') && s.includes('logs -f'),
        signal,
      )
      if (!filtered)
        return
      await sleep(380, signal)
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
    index: '03',
    label: '250+ char wrap',
    detail: 'Wrap 250+ char commands with continuous ▎ focus bar, ╭│╰ structural rails, and hanging indent.',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('https://api', 50, signal)
      const matched = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('v1/deployments') && s.includes('payments/reconcile'),
        signal,
      )
      if (!matched)
        return
      await sleep(380, signal)
      if (signal.aborted)
        return
      const beforeStep = term.screenText()
      term.send('\x1B[B')
      await waitForScreen(
        term,
        s => s !== beforeStep && isWidgetOpen(s) && s.includes('payments/reconcile') && s.includes('X-Trace-Id'),
        signal,
      )
    },
  },
  {
    id: 'multiline-scroll',
    index: '04',
    label: 'Auto-expand & scroll',
    detail: 'Auto-expand to floor(2/3 * H) on a 28-line YAML block, scroll inside with PageDown, and insert intact.',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      term.send('\x12')
      if (!await waitForScreen(term, isWidgetOpen, signal))
        return
      await term.type('compose.prod.yml', 45, signal)
      const matched = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('compose.prod.yml') && s.includes('logs -f'),
        signal,
      )
      if (!matched)
        return
      await sleep(420, signal)
      if (signal.aborted)
        return

      // Step down onto the 28-line `cat <<'YAML' > compose.prod.yml` block to trigger auto-expand.
      term.send('\x1B[B')
      const expanded = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes("cat <<'YAML'") && s.includes('services:'),
        signal,
      )
      if (!expanded)
        return
      await sleep(680, signal)
      if (signal.aborted)
        return

      // Scroll inside the oversized 28-line YAML block when truncated for the current viewport height.
      if (term.screenText().includes('… (+')) {
        term.send('\x1B[6~')
        const scrolled = await waitForScreen(
          term,
          s => isWidgetOpen(s) && s.includes('redis:7.4-alpine'),
          signal,
        )
        if (!scrolled)
          return
        await sleep(620, signal)
        if (signal.aborted || !isWidgetOpen(term.screenText()))
          return
      }

      // Insert all 28 lines intact into ZLE without executing.
      term.send('\r')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('redis:7.4-alpine'),
        signal,
      )
    },
  },
  {
    id: 'multiline-esc',
    index: '05',
    label: 'Lossless Esc',
    detail: 'Type a 2-line loop draft, open Ctrl+R to filter, then Esc restores both lines and prompt intact.',
    async run(term, signal) {
      if (!await resetPrompt(term, signal))
        return
      await term.type('for svc in gateway worker; do', 42, signal)
      if (!await waitForScreen(term, s => lastNonEmptyLine(s).includes('worker; do'), signal))
        return
      // Alt+Enter (ESC + CR -> Zsh self-insert-unmeta) inserts a literal newline inside $LBUFFER.
      term.send('\x1B\r')
      await sleep(80, signal)
      await term.type('  kubectl rollout', 45, signal)
      const typedTwoLines = await waitForScreen(
        term,
        s => s.includes('for svc in gateway worker; do') && lastNonEmptyLine(s).includes('kubectl rollout'),
        signal,
      )
      if (!typedTwoLines)
        return
      await sleep(240, signal)
      if (signal.aborted)
        return

      term.send('\x12')
      const opened = await waitForScreen(
        term,
        s => isWidgetOpen(s) && s.includes('rollout status'),
        signal,
      )
      if (!opened)
        return
      await sleep(680, signal)
      if (signal.aborted || !isWidgetOpen(term.screenText()))
        return

      term.send('\x1B')
      await waitForScreen(
        term,
        s => !isWidgetOpen(s) && s.includes('╭─') && s.includes('for svc in gateway worker; do') && lastNonEmptyLine(s).includes('kubectl rollout'),
        signal,
      )
    },
  },
]
