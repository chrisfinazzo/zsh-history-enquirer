import type { InteractiveTerminal } from './terminal/terminal'
import { sleep } from './terminal/terminal'

export type HistoryTool = 'zshireki' | 'fzf' | 'builtin'

export interface HistoryToolSpec {
  id: HistoryTool
  label: string
  widget: string
  switchSeq: string
}

export const HISTORY_TOOLS: readonly HistoryToolSpec[] = [
  {
    id: 'zshireki',
    label: 'zshireki',
    widget: '_zshireki_widget',
    switchSeq: '\x1B[9001~',
  },
  {
    id: 'fzf',
    label: 'fzf',
    widget: 'fzf-history-widget',
    switchSeq: '\x1B[9002~',
  },
  {
    id: 'builtin',
    label: 'zsh built-in',
    widget: 'history-incremental-search-backward',
    switchSeq: '\x1B[9003~',
  },
]

export function isHistoryTool(value: string | undefined): value is HistoryTool {
  return value === 'zshireki' || value === 'fzf' || value === 'builtin'
}

export function getHistoryToolSpec(tool: HistoryTool): HistoryToolSpec {
  return HISTORY_TOOLS.find(item => item.id === tool) ?? HISTORY_TOOLS[0]
}

export interface PresetDemo {
  id: string
  index: string
  label: string
  detail: string
  run: (term: InteractiveTerminal, signal: AbortSignal, tool?: HistoryTool) => Promise<void>
}

const POLL_INTERVAL_MS = 40
const DEFAULT_WAIT_MS = 9000
const FZF_OPEN_WAIT_MS = 15_000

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

const FZF_INFO_LINE_RE = /\b\d+\/\d+\b.*─{4,}/
const BUILTIN_SEARCH_RE = /(?:^|\n)(?:failing )?bck-i-search:/

export function isZshirekiOpen(screen: string): boolean {
  return screen.includes('▎') || screen.includes('^R/↓ next')
}

export function isFzfOpen(screen: string): boolean {
  return FZF_INFO_LINE_RE.test(screen)
}

export function isBuiltinSearchOpen(screen: string): boolean {
  return BUILTIN_SEARCH_RE.test(screen)
}

export function isAnySearchOpen(screen: string): boolean {
  return isZshirekiOpen(screen) || isFzfOpen(screen) || isBuiltinSearchOpen(screen)
}

export function isToolSearchOpen(tool: HistoryTool, screen: string): boolean {
  if (tool === 'zshireki')
    return isZshirekiOpen(screen)
  if (tool === 'fzf')
    return isFzfOpen(screen)
  return isBuiltinSearchOpen(screen)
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
  if (isAnySearchOpen(screen))
    return false
  return JOVIAL_CLEAN_PROMPT_RE.test(lastNonEmptyLine(screen))
}

async function resetPrompt(term: InteractiveTerminal, signal: AbortSignal): Promise<boolean> {
  // Always exit any open search UI (zshireki / fzf / bck-i-search) with Ctrl+C first.
  if (isAnySearchOpen(term.screenText())) {
    term.send('\x03')
    if (!await waitForScreen(term, s => !isAnySearchOpen(s), signal))
      return false
    await sleep(30, signal)
  }

  if (!isCleanPrompt(term.screenText())) {
    term.send('\x03')
    if (!await waitForScreen(term, isCleanPrompt, signal))
      return false
    await sleep(30, signal)
  }
  else {
    term.send('\x15')
    await sleep(35, signal)
  }

  return !signal.aborted
}

/**
 * Cancels any active search/draft with Ctrl+C, rebinds Ctrl+R to `tool` via the guest's
 * history-free ZLE switcher widget (confirmed by OSC 777), then triggers default Ctrl+R.
 */
export async function switchHistoryTool(
  term: InteractiveTerminal,
  tool: HistoryTool,
  signal: AbortSignal,
): Promise<boolean> {
  const spec = getHistoryToolSpec(tool)
  if (!await resetPrompt(term, signal))
    return false

  const ack = term.waitForOsc777(`zshireki-tool:${tool}`, signal, 10_000)
  term.send(spec.switchSeq)
  if (!await ack || signal.aborted)
    return false

  term.send('\x12')
  const openTimeout = tool === 'fzf' ? FZF_OPEN_WAIT_MS : DEFAULT_WAIT_MS
  return waitForScreen(term, s => isToolSearchOpen(tool, s), signal, openTimeout)
}

async function openToolSearch(term: InteractiveTerminal, tool: HistoryTool, signal: AbortSignal): Promise<boolean> {
  term.send('\x12')
  const openTimeout = tool === 'fzf' ? FZF_OPEN_WAIT_MS : DEFAULT_WAIT_MS
  return waitForScreen(
    term,
    s => (tool === 'zshireki' ? isZshirekiOpen(s) && s.includes('╭─') : isToolSearchOpen(tool, s)),
    signal,
    openTimeout,
  )
}

export const PRESET_DEMOS: readonly PresetDemo[] = [
  {
    id: 'inline',
    index: '01',
    label: 'Ctrl+R (trigger search)',
    detail: 'Trigger Ctrl+R history search directly beneath the live prompt.',
    async run(term, signal, tool = 'zshireki') {
      if (!await resetPrompt(term, signal))
        return
      await openToolSearch(term, tool, signal)
    },
  },
  {
    id: 'multiword',
    index: '02',
    label: 'Multi word match',
    detail: 'Type reversed keywords (`prod docker`) to test unordered multi-word matching.',
    async run(term, signal, tool = 'zshireki') {
      if (!await resetPrompt(term, signal))
        return
      if (!await openToolSearch(term, tool, signal))
        return
      await term.type('prod docker', 50, signal)

      if (tool === 'builtin') {
        await waitForScreen(term, s => s.includes('failing bck-i-search:') && s.includes('prod docker'), signal)
        return
      }

      if (tool === 'fzf') {
        const matched = await waitForScreen(
          term,
          s => isFzfOpen(s) && s.includes('prod docker') && s.includes('compose.prod.yml'),
          signal,
        )
        if (!matched)
          return
        await sleep(380, signal)
        if (signal.aborted)
          return
        const beforeStep = term.screenText()
        term.send('\x1B[A')
        await waitForScreen(term, s => s !== beforeStep && isFzfOpen(s), signal)
        return
      }

      const filtered = await waitForScreen(
        term,
        s => isZshirekiOpen(s) && s.includes('prod docker') && s.includes('compose.prod.yml') && s.includes('logs -f'),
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
        s => s !== beforeStep && isZshirekiOpen(s) && s.includes('restart api-gateway'),
        signal,
      )
    },
  },
  {
    id: 'long-wrap',
    index: '03',
    label: 'Long command wrap (250+ char)',
    detail: 'Wrap 250+ char commands with continuous ▎ focus bar, ╭│╰ structural rails, and hanging indent.',
    async run(term, signal, tool = 'zshireki') {
      if (!await resetPrompt(term, signal))
        return
      if (!await openToolSearch(term, tool, signal))
        return
      await term.type('https://api', 50, signal)

      if (tool === 'builtin') {
        await waitForScreen(term, s => isBuiltinSearchOpen(s) && s.includes('https://api'), signal)
        return
      }

      if (tool === 'fzf') {
        const matched = await waitForScreen(
          term,
          s => isFzfOpen(s) && s.includes('https://api') && s.includes('v1/deployments'),
          signal,
        )
        if (!matched)
          return
        await sleep(380, signal)
        if (signal.aborted)
          return
        const beforeStep = term.screenText()
        term.send('\x1B[A')
        await waitForScreen(term, s => s !== beforeStep && isFzfOpen(s), signal)
        return
      }

      const matched = await waitForScreen(
        term,
        s => isZshirekiOpen(s) && s.includes('v1/deployments') && s.includes('payments/reconcile'),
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
        s => s !== beforeStep && isZshirekiOpen(s) && s.includes('payments/reconcile') && s.includes('X-Trace-Id'),
        signal,
      )
    },
  },
  {
    id: 'multiline-scroll',
    index: '04',
    label: 'Multi line command expand',
    detail: 'Auto-expand to floor(2/3 * H) on a 28-line YAML block, scroll inside with PageDown, and insert intact.',
    async run(term, signal, tool = 'zshireki') {
      if (!await resetPrompt(term, signal))
        return
      if (!await openToolSearch(term, tool, signal))
        return
      await term.type('compose.prod.yml', 45, signal)

      if (tool === 'builtin') {
        const matched = await waitForScreen(term, s => isBuiltinSearchOpen(s) && s.includes('compose.prod.yml'), signal)
        if (!matched)
          return
        await sleep(420, signal)
        if (signal.aborted)
          return
        const beforeStep = term.screenText()
        term.send('\x12')
        await waitForScreen(term, s => s !== beforeStep && isBuiltinSearchOpen(s), signal)
        return
      }

      if (tool === 'fzf') {
        const matched = await waitForScreen(
          term,
          s => isFzfOpen(s) && s.includes('compose.prod.yml'),
          signal,
        )
        if (!matched)
          return
        await sleep(420, signal)
        if (signal.aborted)
          return
        const beforeStep = term.screenText()
        term.send('\x1B[A')
        await waitForScreen(term, s => s !== beforeStep && isFzfOpen(s), signal)
        return
      }

      const matched = await waitForScreen(
        term,
        s => isZshirekiOpen(s) && s.includes('compose.prod.yml') && s.includes('logs -f'),
        signal,
      )
      if (!matched)
        return
      await sleep(420, signal)
      if (signal.aborted)
        return

      // Step down through the newer matches onto the 28-line `cat <<'YAML' > compose.prod.yml`
      // block, which auto-expands once focused.
      // The focus bar `▎` marks the focused row; unfocused multi-line rows render too.
      const isExpanded = (s: string) => isZshirekiOpen(s) && /▎ *cat <<'YAML'/.test(s) && s.includes('services:')
      let expanded = false
      for (let step = 0; step < 6 && !expanded; step++) {
        const beforeStep = term.screenText()
        term.send('\x1B[B')
        if (!await waitForScreen(term, s => s !== beforeStep && isZshirekiOpen(s), signal))
          return
        expanded = isExpanded(term.screenText())
        if (!expanded)
          await sleep(260, signal)
        if (signal.aborted)
          return
      }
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
          s => isZshirekiOpen(s) && s.includes('redis:7.4-alpine'),
          signal,
        )
        if (!scrolled)
          return
        await sleep(620, signal)
        if (signal.aborted || !isZshirekiOpen(term.screenText()))
          return
      }

      // Insert all 28 lines intact into ZLE without executing.
      term.send('\r')
      await waitForScreen(
        term,
        s => !isZshirekiOpen(s) && s.includes('redis:7.4-alpine'),
        signal,
      )
    },
  },
  {
    id: 'multiline-esc',
    index: '05',
    label: 'Lossless Cancel',
    detail: 'Type a 2-line loop draft, open Ctrl+R to filter, then Esc restores both lines and prompt intact.',
    async run(term, signal, tool = 'zshireki') {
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
      if (tool === 'builtin') {
        const opened = await waitForScreen(term, isBuiltinSearchOpen, signal)
        if (!opened)
          return
        await sleep(680, signal)
        if (signal.aborted || !isBuiltinSearchOpen(term.screenText()))
          return
        term.send('\x1B')
        await waitForScreen(term, s => !isBuiltinSearchOpen(s), signal)
        return
      }

      if (tool === 'fzf') {
        const opened = await waitForScreen(term, isFzfOpen, signal, FZF_OPEN_WAIT_MS)
        if (!opened)
          return
        await sleep(680, signal)
        if (signal.aborted || !isFzfOpen(term.screenText()))
          return
        term.send('\x1B')
        await waitForScreen(term, s => !isFzfOpen(s), signal)
        return
      }

      const opened = await waitForScreen(
        term,
        s => isZshirekiOpen(s) && s.includes('rollout status'),
        signal,
      )
      if (!opened)
        return
      await sleep(680, signal)
      if (signal.aborted || !isZshirekiOpen(term.screenText()))
        return

      term.send('\x1B')
      await waitForScreen(
        term,
        s => !isZshirekiOpen(s) && s.includes('╭─') && s.includes('for svc in gateway worker; do') && lastNonEmptyLine(s).includes('kubectl rollout'),
        signal,
      )
    },
  },
]
