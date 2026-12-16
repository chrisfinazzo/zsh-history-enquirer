import '@fontsource-variable/jetbrains-mono'
import '@xterm/xterm/css/xterm.css'
import './styles/fonts.css'
import './styles/page.css'
import './styles/terminal-theme.css'

import type { HistoryTool } from './demos'
import type { LinuxBootSnapshot, LinuxMachine } from './runtime/kernel'
import type { TerminalState } from './terminal/terminal'
import type { ColorScheme } from './terminal/themes'
import { getHistoryToolSpec, isHistoryTool, PRESET_DEMOS, switchHistoryTool } from './demos'
import { attachTerminalResize } from './resize'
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
import { applyColorScheme, getColorScheme, restoreColorScheme, subscribeColorScheme, toggleColorScheme } from './theme'

const byId = <T extends HTMLElement>(id: string): T => document.getElementById(id) as T

const terminalWindow = byId<HTMLElement>('terminal-window')
const terminalTabsEl = byId<HTMLElement>('terminal-tabs')
const terminalPanelsEl = byId<HTMLElement>('terminal-panels')
const newTabBtn = byId<HTMLButtonElement>('new-terminal')
const resetBtn = byId<HTMLButtonElement>('terminal-reset')
const fullscreenBtn = byId<HTMLButtonElement>('fullscreen')
const vmBadge = byId<HTMLElement>('vm-badge')
const statusLine = byId<HTMLElement>('terminal-status')
const dimsBadge = byId<HTMLElement>('terminal-dims')
const bootOverlay = byId<HTMLElement>('boot-overlay')
const bootHeading = byId<HTMLElement>('boot-heading')
const bootStages = byId<HTMLElement>('boot-stages')
const bootProgressRow = byId<HTMLElement>('boot-progress-row')
const bootProgress = byId<HTMLProgressElement>('boot-progress')
const bootBytes = byId<HTMLElement>('boot-bytes')
const bootError = byId<HTMLElement>('boot-error')
const bootUnsupported = byId<HTMLElement>('boot-unsupported')
const bootRetry = byId<HTMLButtonElement>('boot-retry')
const presetButtons = [...document.querySelectorAll<HTMLButtonElement>('[data-preset-demo]')]
const toolRadios = [...document.querySelectorAll<HTMLButtonElement>('[data-history-tool]')]

const BOOT_STAGE_KEYS: ReadonlyArray<keyof LinuxBootSnapshot> = ['kernel', 'disk', 'boot', 'shell']
const DEFAULT_BOOT_HEADING = 'Loading offline Linux image…'
const DEFAULT_BOOT_STAGE_DETAIL = 'aarch64 VM'

function readyStatusText(tool: HistoryTool): string {
  const spec = getHistoryToolSpec(tool)
  return `Ready · Ctrl+R → ${spec.label} · Press Ctrl+R to search 57 preloaded commands, or pick a preset above`
}

interface TabEntry {
  id: number
  term: InteractiveTerminal
  tool: HistoryTool
  panel: HTMLDivElement
  item: HTMLDivElement
  button: HTMLButtonElement
  closeBtn: HTMLButtonElement
}

const tabs = new Map<number, TabEntry>()
let activeTabId: number | undefined
let nextTabId = 1
let activeDemoAbort: AbortController | undefined
let activeDemoId: string | undefined
let currentMachine: LinuxMachine | undefined
let bootFatalError: { message: string, unsupported: boolean } | undefined

restoreColorScheme()
void prefetchLinux()

function activeTab(): TabEntry | undefined {
  return activeTabId === undefined ? undefined : tabs.get(activeTabId)
}

function syncTabCloseButtons(): void {
  const onlyOne = tabs.size <= 1
  for (const entry of tabs.values())
    entry.closeBtn.hidden = onlyOne
}

function keepActiveTabVisible(): void {
  const item = activeTab()?.item
  if (!item)
    return
  const parentRect = terminalTabsEl.getBoundingClientRect()
  const itemRect = item.getBoundingClientRect()
  if (itemRect.left < parentRect.left)
    terminalTabsEl.scrollLeft -= parentRect.left - itemRect.left
  else if (itemRect.right > parentRect.right)
    terminalTabsEl.scrollLeft += itemRect.right - parentRect.right
}

function selectTab(id: number, focus = true): void {
  const target = tabs.get(id)
  if (!target)
    return
  cancelActiveDemo()
  activeTabId = id
  for (const [key, entry] of tabs) {
    const selected = key === id
    entry.button.setAttribute('aria-selected', String(selected))
    entry.button.tabIndex = selected ? 0 : -1
    entry.item.toggleAttribute('data-selected', selected)
    entry.panel.hidden = !selected
  }
  keepActiveTabVisible()
  target.term.resize()
  if (focus && target.term.state === 'ready')
    target.term.focus()
  syncUiFromActiveTab()
}

function createTab(label = '~/workspace'): TabEntry {
  const id = nextTabId++
  const panel = document.createElement('div')
  panel.className = 'terminal-panel'
  panel.id = `terminal-panel-${id}`
  panel.hidden = true
  panel.setAttribute('role', 'tabpanel')
  panel.setAttribute('aria-labelledby', `terminal-tab-${id}`)

  const item = document.createElement('div')
  item.className = 'terminal-tab-item'
  item.dataset.state = 'booting'

  const button = document.createElement('button')
  button.type = 'button'
  button.className = 'terminal-tab'
  button.id = `terminal-tab-${id}`
  button.setAttribute('role', 'tab')
  button.setAttribute('aria-controls', panel.id)
  button.setAttribute('aria-selected', 'false')
  button.tabIndex = -1
  button.title = `Zsh session ${id} (${label})`

  const dot = document.createElement('span')
  dot.className = 'terminal-tab-dot'
  dot.setAttribute('aria-hidden', 'true')
  const titleSpan = document.createElement('span')
  titleSpan.textContent = `${id} ${label}`
  button.append(dot, titleSpan)

  button.addEventListener('click', () => selectTab(id))
  button.addEventListener('keydown', (event) => {
    const ids = [...tabs.keys()]
    const idx = ids.indexOf(id)
    let nextId: number | undefined
    if (event.key === 'ArrowRight')
      nextId = ids[(idx + 1) % ids.length]
    else if (event.key === 'ArrowLeft')
      nextId = ids[(idx - 1 + ids.length) % ids.length]
    else if (event.key === 'Home')
      nextId = ids[0]
    else if (event.key === 'End')
      nextId = ids.at(-1)
    if (nextId !== undefined) {
      event.preventDefault()
      selectTab(nextId, false)
      tabs.get(nextId)?.button.focus()
    }
  })

  const closeBtn = document.createElement('button')
  closeBtn.type = 'button'
  closeBtn.className = 'terminal-tab-close'
  closeBtn.setAttribute('aria-label', `Close terminal ${id}`)
  closeBtn.title = `Close terminal ${id}`
  closeBtn.textContent = '×'
  closeBtn.addEventListener('click', () => closeTab(id))

  item.append(button, closeBtn)
  terminalTabsEl.append(item)
  terminalPanelsEl.append(panel)

  const term = new InteractiveTerminal(
    panel,
    getColorScheme(),
    (state, error) => {
      item.dataset.state = state
      if (state === 'error') {
        currentMachine = undefined
        bootFatalError = { message: error || 'Linux VM session stopped unexpectedly.', unsupported: false }
      }
      if (activeTabId === id)
        syncUiFromActiveTab()
    },
    () => {
      cancelActiveDemo()
    },
  )

  term.term.onResize(({ cols, rows }) => {
    if (activeTabId === id)
      dimsBadge.textContent = `${cols} × ${rows}`
  })

  const entry: TabEntry = { id, term, tool: 'zshireki', panel, item, button, closeBtn }
  tabs.set(id, entry)
  syncTabCloseButtons()
  return entry
}

function closeTab(id: number): void {
  if (tabs.size <= 1)
    return
  const entry = tabs.get(id)
  if (!entry)
    return
  const ids = [...tabs.keys()]
  const idx = ids.indexOf(id)
  tabs.delete(id)
  entry.item.remove()
  entry.panel.remove()
  void entry.term.dispose()
  syncTabCloseButtons()
  if (activeTabId === id) {
    const next = ids[idx + 1] ?? ids[idx - 1]
    if (next !== undefined)
      selectTab(next)
  }
}

const resizeHandle = attachTerminalResize({
  element: terminalWindow,
  container: terminalWindow.parentElement!,
  getMinimumHeight() {
    const row = activeTab()?.panel.querySelector('.xterm-rows > div')?.getBoundingClientRect().height || 16
    const chrome = terminalWindow.getBoundingClientRect().height - terminalPanelsEl.getBoundingClientRect().height
    return Math.max(280, Math.round(chrome + row * 12 + 2))
  },
  onResize() {
    activeTab()?.term.scheduleResize()
  },
})

function refreshOpenTerminalsForTheme(scheme: ColorScheme): void {
  cancelActiveDemo()
  for (const entry of tabs.values())
    entry.term.setTheme(scheme)

  if (currentMachine && isMachineAlive(currentMachine)) {
    const machine = currentMachine
    for (const entry of tabs.values()) {
      entry.tool = 'zshireki'
      void entry.term.attach(machine, {
        reportBootStage: false,
        focusOnReady: entry.id === activeTabId,
      })
    }
  }
}

subscribeColorScheme((scheme) => {
  refreshOpenTerminalsForTheme(scheme)
  syncLightboxImageForTheme()
})

byId<HTMLButtonElement>('theme-toggle').addEventListener('click', () => {
  toggleColorScheme()
})

// Clicking any non-interactive region inside the terminal window returns focus to xterm.
terminalWindow.addEventListener('click', (event) => {
  const tab = activeTab()
  if (!tab || tab.term.state !== 'ready')
    return
  const target = event.target
  if (target instanceof Element && target.closest('button, a, input, textarea, select'))
    return
  tab.term.focus()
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

    const tab = activeTab()
    const active = document.activeElement
    if (tab && tab.panel.contains(active)) {
      event.preventDefault()
      return
    }

    if (terminalWindow.contains(active)) {
      if (tab?.term.state !== 'error')
        event.preventDefault()
      if (key === 'r' && tab?.term.state === 'ready') {
        event.stopPropagation()
        cancelActiveDemo()
        tab.term.focus()
        tab.term.send(seq)
      }
      return
    }

    if (key === 'r' && tab?.term.state === 'ready' && !isEditableElement(active)) {
      event.preventDefault()
      event.stopPropagation()
      cancelActiveDemo()
      tab.term.focus()
      tab.term.send(seq)
    }
  },
  { capture: true },
)

function setActivePresetUi(id: string | undefined): void {
  for (const btn of presetButtons) {
    const active = id !== undefined && btn.dataset.presetDemo === id
    btn.classList.toggle('is-running', active)
    btn.setAttribute('aria-pressed', String(active))
  }
}

function syncToolRadioUi(tool: HistoryTool, ready: boolean): void {
  for (const radio of toolRadios) {
    const checked = radio.dataset.historyTool === tool
    radio.classList.toggle('is-checked', checked)
    radio.setAttribute('aria-checked', String(checked))
    radio.tabIndex = checked ? 0 : -1
    radio.disabled = !ready
  }
}

function cancelActiveDemo(): void {
  if (activeDemoAbort) {
    activeDemoAbort.abort()
    activeDemoAbort = undefined
  }
  activeDemoId = undefined
  setActivePresetUi(undefined)
  const tab = activeTab()
  if (tab?.term.state === 'ready')
    statusLine.textContent = readyStatusText(tab.tool)
}

async function runPresetDemo(id: string): Promise<void> {
  const tab = activeTab()
  if (!tab || tab.term.state !== 'ready')
    return
  const demo = PRESET_DEMOS.find(item => item.id === id)
  if (!demo)
    return

  cancelActiveDemo()
  const controller = new AbortController()
  activeDemoAbort = controller
  activeDemoId = id

  setActivePresetUi(id)
  statusLine.textContent = `Running preset ${demo.index}: ${demo.label}…`
  tab.term.focus()

  try {
    await demo.run(tab.term, controller.signal, tab.tool)
  }
  finally {
    if (activeDemoAbort === controller) {
      activeDemoAbort = undefined
      activeDemoId = undefined
      setActivePresetUi(undefined)
      const current = activeTab()
      if (current?.term.state === 'ready')
        statusLine.textContent = readyStatusText(current.tool)
    }
  }
}

async function selectHistoryTool(tool: HistoryTool): Promise<void> {
  const tab = activeTab()
  if (!tab || tab.term.state !== 'ready')
    return
  const spec = getHistoryToolSpec(tool)

  cancelActiveDemo()
  const controller = new AbortController()
  activeDemoAbort = controller
  activeDemoId = `tool:${tool}`

  tab.tool = tool
  syncToolRadioUi(tool, true)
  statusLine.textContent = `Switching Ctrl+R to ${spec.label}…`
  tab.term.focus()

  try {
    await switchHistoryTool(tab.term, tool, controller.signal)
  }
  finally {
    if (activeDemoAbort === controller) {
      activeDemoAbort = undefined
      activeDemoId = undefined
      const current = activeTab()
      if (current?.term.state === 'ready')
        statusLine.textContent = readyStatusText(current.tool)
    }
  }
}

// Wire the single interactive preset dock right above the terminal
for (const btn of presetButtons) {
  btn.disabled = true
  btn.addEventListener('click', () => {
    const id = btn.dataset.presetDemo
    if (!id)
      return
    terminalWindow.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    void runPresetDemo(id)
  })
}

// Wire the Ctrl+R history tool radio group (supports clicking already-selected option too)
toolRadios.forEach((radio, index) => {
  radio.disabled = true
  radio.addEventListener('click', () => {
    const tool = radio.dataset.historyTool
    if (!isHistoryTool(tool))
      return
    terminalWindow.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    void selectHistoryTool(tool)
  })
  radio.addEventListener('keydown', (event) => {
    let nextIndex: number | undefined
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown')
      nextIndex = (index + 1) % toolRadios.length
    else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp')
      nextIndex = (index - 1 + toolRadios.length) % toolRadios.length
    else if (event.key === 'Home')
      nextIndex = 0
    else if (event.key === 'End')
      nextIndex = toolRadios.length - 1
    if (nextIndex === undefined)
      return
    event.preventDefault()
    const nextRadio = toolRadios[nextIndex]
    const nextTool = nextRadio.dataset.historyTool
    if (!isHistoryTool(nextTool))
      return
    nextRadio.focus()
    void selectHistoryTool(nextTool)
  })
})

// Wire Mobile Virtual Key Bar
const MOBILE_KEY_MAP: Readonly<Record<string, string>> = {
  'ctrl-r': '\x12',
  'escape': '\x1B',
  'tab': '\t',
  'up': '\x1B[A',
  'down': '\x1B[B',
  'ctrl-c': '\x03',
}

for (const keyBtn of document.querySelectorAll<HTMLButtonElement>('[data-key]')) {
  keyBtn.disabled = true
  keyBtn.addEventListener('click', () => {
    const tab = activeTab()
    const seq = MOBILE_KEY_MAP[keyBtn.dataset.key ?? '']
    if (!tab || tab.term.state !== 'ready' || !seq)
      return
    cancelActiveDemo()
    tab.term.send(seq)
  })
}

// Fullscreen toggle
if (!document.fullscreenEnabled) {
  fullscreenBtn.hidden = true
}
else {
  fullscreenBtn.addEventListener('click', () => {
    const req = document.fullscreenElement ? document.exitFullscreen() : terminalWindow.requestFullscreen()
    void req.catch(() => {})
  })
  document.addEventListener('fullscreenchange', () => {
    const isFs = document.fullscreenElement === terminalWindow
    fullscreenBtn.setAttribute('aria-label', isFs ? 'Exit fullscreen' : 'Enter fullscreen')
    fullscreenBtn.title = isFs ? 'Exit fullscreen' : 'Fullscreen'
    activeTab()?.term.resize()
    resizeHandle.refresh()
  })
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

function syncUiFromActiveTab(): void {
  const tab = activeTab()
  const state: TerminalState = bootFatalError ? 'error' : (tab?.term.state ?? 'booting')
  const ready = state === 'ready'

  terminalWindow.dataset.terminalState = state
  document.documentElement.dataset.terminalState = state

  for (const btn of presetButtons)
    btn.disabled = !ready
  syncToolRadioUi(tab?.tool ?? 'zshireki', ready)
  for (const keyBtn of document.querySelectorAll<HTMLButtonElement>('[data-key]'))
    keyBtn.disabled = !ready
  newTabBtn.disabled = !ready
  resetBtn.disabled = !ready

  if (tab)
    dimsBadge.textContent = `${tab.term.cols} × ${tab.term.rows}`

  if (ready && tab) {
    bootOverlay.hidden = true
    vmBadge.textContent = `${tab.term.cpus} ${tab.term.cpus === 1 ? 'CPU' : 'CPUs'} · Alpine aarch64 · Jovial`
    vmBadge.dataset.state = 'ready'
    if (!activeDemoId)
      statusLine.textContent = readyStatusText(tab.tool)
  }
  else if (state === 'error') {
    const unsupported = Boolean(bootFatalError?.unsupported)
    const message = bootFatalError?.message || tab?.term.errorMessage || 'Unknown error while starting the in-browser Linux VM.'
    bootOverlay.hidden = false
    bootError.hidden = false
    bootError.textContent = message
    if (unsupported) {
      bootHeading.textContent = 'Live demo requires WebAssembly JSPI'
      bootStages.hidden = true
      bootProgressRow.hidden = true
      bootUnsupported.hidden = false
      bootRetry.hidden = true
      vmBadge.textContent = 'Unsupported browser'
      statusLine.textContent = 'WebAssembly JSPI unavailable in this browser'
    }
    else {
      bootHeading.textContent = 'Could not start Linux session'
      bootStages.hidden = false
      bootProgressRow.hidden = false
      bootUnsupported.hidden = true
      bootRetry.hidden = false
      vmBadge.textContent = 'Unavailable'
      statusLine.textContent = 'Session interrupted · click Try again'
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
    vmBadge.textContent = currentMachine ? 'Starting Zsh…' : 'Booting Linux…'
    vmBadge.dataset.state = 'booting'
    statusLine.textContent = currentMachine ? 'Opening fresh Zsh + Jovial session…' : 'Starting offline Alpine Linux VM…'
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
    bootHeading.textContent = 'Starting Zsh, Jovial & zshireki…'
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

const AUTO_OPEN_WIDGET = new URLSearchParams(window.location.search).get('auto') !== '0'

async function startSession(): Promise<void> {
  cancelActiveDemo()
  bootFatalError = undefined
  if (!isMachineAlive(currentMachine)) {
    resetBootStages()
    resetBootIndicators()
  }

  // Dispose any stale tabs on full reboot and start clean with Tab 1
  if (!isMachineAlive(currentMachine) && tabs.size > 0) {
    const stale = [...tabs.values()]
    tabs.clear()
    activeTabId = undefined
    nextTabId = 1
    terminalTabsEl.replaceChildren()
    terminalPanelsEl.replaceChildren()
    await Promise.all(stale.map(entry => entry.term.dispose()))
  }

  let primary = activeTab()
  if (!primary) {
    primary = createTab('~/workspace')
    selectTab(primary.id, false)
  }
  syncUiFromActiveTab()

  try {
    const [, machine] = await Promise.all([loadTerminalFonts(), useLinux()])
    currentMachine = machine
    primary.term.ensureOpen()
    await primary.term.attach(machine, { reportBootStage: true, focusOnReady: true })
    if (AUTO_OPEN_WIDGET && primary.term.state === 'ready' && activeTabId === primary.id && !activeDemoAbort)
      primary.term.send('\x12')
  }
  catch (error) {
    currentMachine = undefined
    const unsupported = error instanceof UnsupportedBrowserError
    const message = error instanceof Error ? error.message : String(error)
    bootFatalError = { message, unsupported }
    syncUiFromActiveTab()
  }
}

newTabBtn.addEventListener('click', () => {
  if (!currentMachine || !isMachineAlive(currentMachine))
    return
  const entry = createTab('~/workspace')
  selectTab(entry.id, false)
  void entry.term.attach(currentMachine, { reportBootStage: false, focusOnReady: true })
})

resetBtn.addEventListener('click', () => {
  cancelActiveDemo()
  const tab = activeTab()
  if (tab && currentMachine && isMachineAlive(currentMachine)) {
    tab.tool = 'zshireki'
    void tab.term.attach(currentMachine, { reportBootStage: false, focusOnReady: true })
  }
  else {
    void startSession()
  }
})

bootRetry.addEventListener('click', () => {
  void startSession()
})

// Mobile (<640px) per-scenario 3-tab comparison switcher
for (const scenario of document.querySelectorAll<HTMLElement>('[data-compare-scenario]')) {
  const toolTabs = [...scenario.querySelectorAll<HTMLButtonElement>('[data-compare-tab]')]
  for (const tabBtn of toolTabs) {
    tabBtn.addEventListener('click', () => {
      const tool = tabBtn.dataset.compareTab
      if (!tool)
        return
      scenario.dataset.activeTool = tool
      for (const item of toolTabs) {
        const selected = item === tabBtn
        item.classList.toggle('is-active', selected)
        item.setAttribute('aria-selected', String(selected))
      }
    })
  }
}

// Native <dialog> lightbox for 2x comparison screenshots
const lightbox = byId<HTMLDialogElement>('shot-lightbox')
const lightboxScenario = byId<HTMLElement>('lightbox-scenario')
const lightboxTitle = byId<HTMLElement>('lightbox-title')
const lightboxDesc = byId<HTMLElement>('lightbox-desc')
const lightboxCounter = byId<HTMLElement>('lightbox-counter')
const lightboxImg = byId<HTMLImageElement>('lightbox-img')
const lightboxPrev = byId<HTMLButtonElement>('lightbox-prev')
const lightboxNext = byId<HTMLButtonElement>('lightbox-next')
const lightboxClose = byId<HTMLButtonElement>('lightbox-close')
const shotTriggers = [...document.querySelectorAll<HTMLButtonElement>('.shot-trigger')]

let lightboxIndex = 0

function renderLightbox(index: number): void {
  if (shotTriggers.length === 0)
    return
  lightboxIndex = (index + shotTriggers.length) % shotTriggers.length
  const trigger = shotTriggers[lightboxIndex]
  const theme = getColorScheme()
  const src = theme === 'light' ? (trigger.dataset.shotLight ?? '') : (trigger.dataset.shotDark ?? '')
  const scenario = trigger.dataset.shotScenario ?? ''
  const tool = trigger.dataset.shotTool ?? ''
  const desc = trigger.dataset.shotDesc ?? ''

  lightboxScenario.textContent = scenario
  lightboxTitle.textContent = tool
  lightboxDesc.textContent = desc
  lightboxCounter.textContent = `${lightboxIndex + 1} / ${shotTriggers.length}`
  lightboxImg.src = src
  lightboxImg.alt = `${tool}: ${scenario} (${theme} mode)`
}

function syncLightboxImageForTheme(): void {
  if (lightbox.open)
    renderLightbox(lightboxIndex)
}

shotTriggers.forEach((trigger, index) => {
  trigger.addEventListener('click', () => {
    renderLightbox(index)
    lightbox.showModal()
  })
})

lightboxPrev.addEventListener('click', () => renderLightbox(lightboxIndex - 1))
lightboxNext.addEventListener('click', () => renderLightbox(lightboxIndex + 1))
lightboxClose.addEventListener('click', () => lightbox.close())

lightbox.addEventListener('click', (event) => {
  if (event.target === lightbox)
    lightbox.close()
})

lightbox.addEventListener('keydown', (event) => {
  if (event.key === 'ArrowLeft') {
    event.preventDefault()
    renderLightbox(lightboxIndex - 1)
  }
  else if (event.key === 'ArrowRight') {
    event.preventDefault()
    renderLightbox(lightboxIndex + 1)
  }
})

// Accessible roving-tabindex tab groups for both Install binary and Zero-fork ~/.zshrc cards
for (const group of document.querySelectorAll<HTMLElement>('[data-tab-group]')) {
  const groupTabs = [...group.querySelectorAll<HTMLButtonElement>('[data-tab-target]')]
  const groupPanels = [...group.querySelectorAll<HTMLElement>('[data-tab-panel]')]

  const activate = (target: string | undefined, moveFocus = false): void => {
    if (!target)
      return
    for (const item of groupTabs) {
      const selected = item.dataset.tabTarget === target
      item.setAttribute('aria-selected', String(selected))
      item.classList.toggle('is-active', selected)
      item.tabIndex = selected ? 0 : -1
      if (selected && moveFocus)
        item.focus()
    }
    for (const panel of groupPanels)
      panel.hidden = panel.dataset.tabPanel !== target
  }

  groupTabs.forEach((tab, index) => {
    tab.addEventListener('click', () => activate(tab.dataset.tabTarget))
    tab.addEventListener('keydown', (event) => {
      let nextIndex: number | undefined
      if (event.key === 'ArrowRight')
        nextIndex = (index + 1) % groupTabs.length
      else if (event.key === 'ArrowLeft')
        nextIndex = (index - 1 + groupTabs.length) % groupTabs.length
      else if (event.key === 'Home')
        nextIndex = 0
      else if (event.key === 'End')
        nextIndex = groupTabs.length - 1
      if (nextIndex === undefined)
        return
      event.preventDefault()
      activate(groupTabs[nextIndex].dataset.tabTarget, true)
    })
  })
}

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
    const codeEl = copyBtn.closest('.code-row, .code-window')?.querySelector('code') ?? null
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
    return bootFatalError ? 'error' : (activeTab()?.term.state ?? 'booting')
  },
  get cpus() {
    return activeTab()?.term.cpus ?? 1
  },
  get cols() {
    return activeTab()?.term.cols ?? 0
  },
  get rows() {
    return activeTab()?.term.rows ?? 0
  },
  get tool() {
    return activeTab()?.tool ?? 'zshireki'
  },
  screenText: () => activeTab()?.term.screenText() ?? '',
  bufferText: () => activeTab()?.term.bufferText() ?? '',
  send: (data: string) => activeTab()?.term.send(data),
  type: (text: string, delayMs?: number) => activeTab()?.term.type(text, delayMs) ?? Promise.resolve(),
  runChip: (id: string) => runPresetDemo(id),
  selectTool: (tool: HistoryTool) => selectHistoryTool(tool),
  setTheme: (scheme: ColorScheme) => applyColorScheme(scheme, false),
}

void startSession()
