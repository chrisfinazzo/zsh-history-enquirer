import '@fontsource-variable/jetbrains-mono'
import '@xterm/xterm/css/xterm.css'
import './styles/main.css'

import type { LinuxBootSnapshot, LinuxMachine } from './runtime/kernel'
import type { TerminalState } from './terminal/terminal'
import { QUICK_TRY_DEMOS } from './demos'
import { subscribeDownloads } from './runtime/downloads'
import {
  isMachineAlive,
  prefetchLinux,
  resetBootStages,
  subscribeBoot,
  UnsupportedBrowserError,
  useLinux,
} from './runtime/kernel'
import { INTERCEPTED_CTRL_KEYS, InteractiveTerminal, loadTerminalFonts } from './terminal/terminal'
import { restoreColorScheme, subscribeColorScheme, toggleColorScheme } from './theme'

const byId = <T extends HTMLElement>(id: string): T => document.getElementById(id) as T

const terminalWindow = byId<HTMLElement>('terminal-window')
const terminalMount = byId<HTMLElement>('terminal-mount')
const bootOverlay = byId<HTMLElement>('boot-overlay')
const bootHeading = byId<HTMLElement>('boot-heading')
const bootStages = byId<HTMLElement>('boot-stages')
const bootProgressRow = byId<HTMLElement>('boot-progress-row')
const bootProgress = byId<HTMLProgressElement>('boot-progress')
const bootBytes = byId<HTMLElement>('boot-bytes')
const bootError = byId<HTMLElement>('boot-error')
const bootUnsupported = byId<HTMLElement>('boot-unsupported')
const bootRetry = byId<HTMLButtonElement>('boot-retry')
const vmBadge = byId<HTMLElement>('vm-badge')
const dimsBadge = byId<HTMLElement>('terminal-dims')
const resetBtn = byId<HTMLButtonElement>('terminal-reset')
const chipsRow = byId<HTMLElement>('quick-try-chips')

const BOOT_STAGE_KEYS: ReadonlyArray<keyof LinuxBootSnapshot> = ['kernel', 'disk', 'boot', 'shell']
const DEFAULT_BOOT_HEADING = 'Loading offline Linux image…'
const DEFAULT_BOOT_STAGE_DETAIL = 'aarch64 VM'

const initialTheme = restoreColorScheme()
void prefetchLinux()

let activeChipAbort: AbortController | undefined
let currentMachine: LinuxMachine | undefined

const terminal = new InteractiveTerminal(
  terminalMount,
  initialTheme,
  (state, error) => {
    if (state === 'error')
      currentMachine = undefined
    terminalWindow.dataset.terminalState = state
    document.documentElement.dataset.terminalState = state
    updateControls(state, error)
  },
  () => {
    cancelActiveChip()
  },
)

subscribeColorScheme((scheme) => {
  terminal.setTheme(scheme)
})

byId<HTMLButtonElement>('theme-toggle').addEventListener('click', () => {
  toggleColorScheme()
})

// Clicking any non-interactive region inside the terminal window returns focus to xterm.
terminalWindow.addEventListener('click', (event) => {
  if (terminal.state !== 'ready')
    return
  const target = event.target
  if (target instanceof Element && target.closest('button, a, input, textarea, select'))
    return
  terminal.focus()
})

function isEditableElement(el: Element | null): boolean {
  if (!el)
    return false
  if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement)
    return true
  return el instanceof HTMLElement && el.isContentEditable
}

// Guard against browser shortcuts using the shared Ctrl key table and recover focus when
// Ctrl+R is pressed inside the terminal chrome or after focus escapes to non-editable page UI.
window.addEventListener(
  'keydown',
  (event) => {
    if (!event.ctrlKey || event.altKey || event.metaKey || event.shiftKey)
      return
    const key = event.key.toLowerCase()
    const seq = INTERCEPTED_CTRL_KEYS[key]
    if (!seq)
      return

    const active = document.activeElement
    if (terminalMount.contains(active)) {
      // Block the browser default early; xterm's custom key handler forwards `seq` once.
      event.preventDefault()
      return
    }

    if (terminalWindow.contains(active)) {
      if (terminal.state !== 'error')
        event.preventDefault()
      if (key === 'r' && terminal.state === 'ready') {
        event.stopPropagation()
        cancelActiveChip()
        terminal.focus()
        terminal.send(seq)
      }
      return
    }

    if (key === 'r' && terminal.state === 'ready' && !isEditableElement(active)) {
      event.preventDefault()
      event.stopPropagation()
      cancelActiveChip()
      terminal.focus()
      terminal.send(seq)
    }
  },
  { capture: true },
)

function cancelActiveChip(): void {
  if (activeChipAbort) {
    activeChipAbort.abort()
    activeChipAbort = undefined
    for (const btn of chipsRow.querySelectorAll<HTMLButtonElement>('.chip'))
      btn.classList.remove('is-running')
  }
}

async function runQuickTryChip(id: string): Promise<void> {
  if (terminal.state !== 'ready')
    return
  const demo = QUICK_TRY_DEMOS.find(item => item.id === id)
  if (!demo)
    return

  cancelActiveChip()
  const controller = new AbortController()
  activeChipAbort = controller
  const button = chipsRow.querySelector<HTMLButtonElement>(`[data-chip="${id}"]`)
  button?.classList.add('is-running')
  terminal.focus()

  try {
    await demo.run(terminal, controller.signal)
  }
  finally {
    if (activeChipAbort === controller)
      activeChipAbort = undefined
    button?.classList.remove('is-running')
  }
}

// Render Quick-Try chips
for (const demo of QUICK_TRY_DEMOS) {
  const btn = document.createElement('button')
  btn.type = 'button'
  btn.className = 'chip'
  btn.dataset.chip = demo.id
  btn.title = demo.hint
  btn.disabled = true
  btn.textContent = demo.label
  btn.addEventListener('click', () => {
    void runQuickTryChip(demo.id)
  })
  chipsRow.append(btn)
}

function resetBootIndicators(): void {
  bootHeading.textContent = DEFAULT_BOOT_HEADING
  bootProgress.value = 0
  bootBytes.textContent = ''
  for (const key of BOOT_STAGE_KEYS) {
    const li = bootStages.querySelector<HTMLElement>(`[data-stage="${key}"]`)
    if (!li)
      continue
    li.dataset.state = 'waiting'
    const mark = li.querySelector<HTMLElement>('.stage-mark')
    if (mark)
      mark.textContent = '○'
    if (key === 'boot') {
      const detail = li.querySelector<HTMLElement>('.stage-detail')
      if (detail)
        detail.textContent = DEFAULT_BOOT_STAGE_DETAIL
    }
  }
}

function updateControls(state: TerminalState, error?: string, unsupported = false): void {
  const ready = state === 'ready'
  for (const btn of chipsRow.querySelectorAll<HTMLButtonElement>('.chip'))
    btn.disabled = !ready
  resetBtn.disabled = !ready
  dimsBadge.textContent = `${terminal.cols}×${terminal.rows}`

  if (ready) {
    bootOverlay.hidden = true
    vmBadge.textContent = `${terminal.cpus} ${terminal.cpus === 1 ? 'CPU' : 'CPUs'} · Alpine aarch64`
    vmBadge.dataset.state = 'ready'
  }
  else if (state === 'error') {
    bootOverlay.hidden = false
    bootError.hidden = false
    bootError.textContent = error || 'Unknown error while starting the in-browser Linux VM.'
    if (unsupported) {
      bootHeading.textContent = 'Live demo requires WebAssembly JSPI'
      bootStages.hidden = true
      bootProgressRow.hidden = true
      bootUnsupported.hidden = false
      bootRetry.hidden = true
      vmBadge.textContent = 'Unsupported browser'
    }
    else {
      bootHeading.textContent = 'Could not start Linux session'
      bootStages.hidden = false
      bootProgressRow.hidden = false
      bootUnsupported.hidden = true
      bootRetry.hidden = false
      vmBadge.textContent = 'Unavailable'
    }
    vmBadge.dataset.state = 'error'
  }
  else {
    bootOverlay.hidden = false
    bootStages.hidden = false
    bootProgressRow.hidden = false
    bootUnsupported.hidden = true
    bootError.hidden = true
    bootRetry.hidden = true
    resetBootIndicators()
    vmBadge.textContent = 'Booting Linux…'
    vmBadge.dataset.state = 'booting'
  }
}

function formatMiB(bytes: number): string {
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`
}

function renderBootSnapshot(snapshot: LinuxBootSnapshot): void {
  for (const key of BOOT_STAGE_KEYS) {
    const li = bootStages.querySelector<HTMLElement>(`[data-stage="${key}"]`)
    if (!li)
      continue
    const stage = snapshot[key]
    li.dataset.state = stage.state
    const mark = li.querySelector<HTMLElement>('.stage-mark')
    if (mark) {
      mark.textContent = stage.state === 'done'
        ? '✓'
        : stage.state === 'failed'
          ? '×'
          : stage.state === 'active'
            ? '●'
            : '○'
    }
    if (key === 'boot') {
      const detail = li.querySelector<HTMLElement>('.stage-detail')
      if (detail) {
        detail.textContent = stage.cpus
          ? `${stage.cpus} ${stage.cpus === 1 ? 'CPU' : 'CPUs'} · 512 MiB`
          : DEFAULT_BOOT_STAGE_DETAIL
      }
    }
  }

  if (snapshot.kernel.state === 'done' && snapshot.disk.state === 'done')
    bootProgress.value = 1

  if (snapshot.shell.state === 'active')
    bootHeading.textContent = 'Starting Zsh & zshireki…'
  else if (snapshot.boot.state === 'active')
    bootHeading.textContent = 'Booting Alpine Linux kernel…'
  else if (snapshot.kernel.state === 'active' || snapshot.disk.state === 'active')
    bootHeading.textContent = DEFAULT_BOOT_HEADING
}

subscribeBoot(renderBootSnapshot)

subscribeDownloads((summary) => {
  if (summary.total > 0) {
    const ratio = Math.min(1, summary.loaded / summary.total)
    bootProgress.value = ratio
    bootBytes.textContent = `${formatMiB(summary.loaded)} / ${formatMiB(summary.total)}`
  }
  else {
    bootProgress.value = 0
    bootBytes.textContent = ''
  }
})

terminal.term.onResize(({ cols, rows }) => {
  dimsBadge.textContent = `${cols}×${rows}`
})

async function startSession(): Promise<void> {
  cancelActiveChip()
  if (!isMachineAlive(currentMachine))
    resetBootStages()
  updateControls('booting')
  try {
    const [, machine] = await Promise.all([loadTerminalFonts(), useLinux()])
    currentMachine = machine
    terminal.ensureOpen()
    await terminal.attach(machine)
  }
  catch (error) {
    currentMachine = undefined
    const unsupported = error instanceof UnsupportedBrowserError
    const message = error instanceof Error ? error.message : String(error)
    terminalWindow.dataset.terminalState = 'error'
    document.documentElement.dataset.terminalState = 'error'
    updateControls('error', message, unsupported)
  }
}

resetBtn.addEventListener('click', () => {
  cancelActiveChip()
  if (currentMachine && isMachineAlive(currentMachine))
    void terminal.attach(currentMachine)
  else
    void startSession()
})

bootRetry.addEventListener('click', () => {
  void startSession()
})

// Install tabs with click and roving-tabindex ArrowLeft / ArrowRight / Home / End keyboard support.
const installTabs = [...document.querySelectorAll<HTMLButtonElement>('[data-install-tab]')]
const installPanels = [...document.querySelectorAll<HTMLElement>('[data-install-panel]')]

function activateInstallTab(target: string | undefined, moveFocus = false): void {
  if (!target)
    return
  for (const item of installTabs) {
    const selected = item.dataset.installTab === target
    item.setAttribute('aria-selected', String(selected))
    item.classList.toggle('is-active', selected)
    item.tabIndex = selected ? 0 : -1
    if (selected && moveFocus)
      item.focus()
  }
  for (const panel of installPanels)
    panel.hidden = panel.dataset.installPanel !== target
}

installTabs.forEach((tab, index) => {
  tab.addEventListener('click', () => {
    activateInstallTab(tab.dataset.installTab)
  })
  tab.addEventListener('keydown', (event) => {
    let nextIndex: number | undefined
    if (event.key === 'ArrowRight')
      nextIndex = (index + 1) % installTabs.length
    else if (event.key === 'ArrowLeft')
      nextIndex = (index - 1 + installTabs.length) % installTabs.length
    else if (event.key === 'Home')
      nextIndex = 0
    else if (event.key === 'End')
      nextIndex = installTabs.length - 1
    if (nextIndex === undefined)
      return
    event.preventDefault()
    activateInstallTab(installTabs[nextIndex].dataset.installTab, true)
  })
})

function selectElementText(el: Element | null): boolean {
  if (!el)
    return false
  const selection = window.getSelection()
  if (!selection)
    return false
  const range = document.createRange()
  range.selectNodeContents(el)
  selection.removeAllRanges()
  selection.addRange(range)
  return true
}

for (const copyBtn of document.querySelectorAll<HTMLButtonElement>('[data-copy]')) {
  let resetTimer: ReturnType<typeof setTimeout> | undefined
  const originalLabel = copyBtn.textContent || 'Copy'
  copyBtn.addEventListener('click', async () => {
    const value = copyBtn.dataset.copy ?? ''
    const codeEl = copyBtn.closest('.code-row')?.querySelector('code') ?? null
    clearTimeout(resetTimer)
    try {
      if (!navigator.clipboard?.writeText)
        throw new Error('Clipboard API unavailable')
      await navigator.clipboard.writeText(value)
      copyBtn.textContent = 'Copied'
      copyBtn.classList.add('is-copied')
      resetTimer = setTimeout(() => {
        copyBtn.textContent = originalLabel
        copyBtn.classList.remove('is-copied')
      }, 1500)
    }
    catch {
      const selected = selectElementText(codeEl)
      copyBtn.classList.remove('is-copied')
      copyBtn.textContent = selected ? 'Press Cmd/Ctrl+C' : 'Select manually'
      resetTimer = setTimeout(() => {
        copyBtn.textContent = originalLabel
      }, 2000)
    }
  })
}

// Read-only & playback handle used by E2E verification and deterministic demo recording.
window.__ZSHIREKI_DEMO__ = {
  get state() {
    return terminal.state
  },
  get cpus() {
    return terminal.cpus
  },
  get cols() {
    return terminal.cols
  },
  get rows() {
    return terminal.rows
  },
  screenText: () => terminal.screenText(),
  bufferText: () => terminal.bufferText(),
  send: (data: string) => terminal.send(data),
  type: (text: string, delayMs?: number) => terminal.type(text, delayMs),
  runChip: (id: string) => runQuickTryChip(id),
}

void startSession()
