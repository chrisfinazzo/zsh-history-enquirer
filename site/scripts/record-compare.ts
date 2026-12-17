#!/usr/bin/env bun
/**
 * Captures the landing page comparison screenshots (site/public/images/compare/) from the real
 * offline unkernel VM: built-in Ctrl+R, fzf and zshireki, each in the dark and light terminal
 * themes, for the four scenarios of the "Built-in Ctrl+R vs fzf vs zshireki" section:
 *
 *   prompt     `git status -sb` output above the prompt, then Ctrl+R
 *   multiline  Ctrl+R filtered to the multi-line and wrapped `curl` commands
 *   multiword  Ctrl+R with the unordered query `prod docker`
 *   cancel     a 2-line draft (`until curl` / `  sleep`), then Ctrl+R
 *
 * Every shot drives the terminal through window.__ZSHIREKI_DEMO__ and waits for the screen the
 * caption describes before capturing the terminal at 2x (<scenario>-<tool>-<theme>.png).
 *
 * Usage (after `task site:image && task site:build`):
 *   bun scripts/record-compare.ts
 *   CHROME="/path/to/chrome" bun scripts/record-compare.ts
 */
import { existsSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { chromium, type Page } from 'playwright-core'

const siteDir = resolve(import.meta.dir, '..')
const distDir = join(siteDir, 'dist')
const outDir = join(siteDir, 'public/images/compare')
// 1334x656 at 2x, the <img width/height> of the comparison cards.
const TERMINAL_CSS = { width: 667, height: 328 }

const log = (msg: string) => console.log(`[record-compare] ${msg}`)

type Tool = 'builtin' | 'fzf' | 'zshireki'
type Theme = 'dark' | 'light'

const isZshirekiOpen = (s: string) => s.includes('▎') || s.includes('^R/↓ next')
const isFzfOpen = (s: string) => /\b\d+\/\d+\b.*─{4,}/.test(s)
const isBuiltinOpen = (s: string) => /(?:^|\n)(?:failing )?bck-i-search:/.test(s)
const isOpen = (tool: Tool, s: string) => tool === 'zshireki' ? isZshirekiOpen(s) : tool === 'fzf' ? isFzfOpen(s) : isBuiltinOpen(s)
const lastLine = (s: string) => s.split('\n').map(l => l.trimEnd()).filter(Boolean).at(-1) ?? ''
const isCleanPrompt = (s: string) => !isZshirekiOpen(s) && !isFzfOpen(s) && !isBuiltinOpen(s) && /^╰─\S+$/.test(lastLine(s))

function findChrome(): string {
  const candidates = [
    process.env.CHROME,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/Chromium',
    Bun.which('google-chrome'),
    Bun.which('chromium'),
    Bun.which('chromium-browser'),
  ].filter((item): item is string => Boolean(item))
  const found = candidates.find(c => existsSync(c))
  if (!found)
    throw new Error('Could not find Chrome/Chromium executable. Set CHROME=/path/to/chrome.')
  return found
}

async function startPreviewServer(): Promise<{ url: string, stop: () => Promise<void> }> {
  const proc = Bun.spawn(['pnpm', 'exec', 'vite', 'preview', '--host', '127.0.0.1', '--port', '0'], {
    cwd: siteDir,
    stdout: 'pipe',
    stderr: 'pipe',
  })
  const decoder = new TextDecoder()
  let buf = ''
  const url = await new Promise<string>((resolveUrl, rejectUrl) => {
    const timer = setTimeout(() => rejectUrl(new Error(`Timed out waiting for vite preview URL; output:\n${buf}`)), 15_000)
    const consume = async (stream: ReadableStream<Uint8Array>) => {
      const reader = stream.getReader()
      for (;;) {
        const { done, value } = await reader.read()
        if (done)
          return
        buf += decoder.decode(value, { stream: true }).replace(/\x1B\[[0-9;]*m/g, '')
        const match = /https?:\/\/127\.0\.0\.1:\d+\/?/.exec(buf)
        if (match) {
          clearTimeout(timer)
          resolveUrl(match[0])
          return
        }
      }
    }
    void consume(proc.stdout)
    void consume(proc.stderr)
    void proc.exited.then(code => rejectUrl(new Error(`vite preview exited early (${code}); output:\n${buf}`)))
  })
  return {
    url,
    async stop() {
      proc.kill('SIGTERM')
      await proc.exited.catch(() => {})
    },
  }
}

class Terminal {
  constructor(readonly page: Page) {}

  screen(): Promise<string> {
    return this.page.evaluate(() => window.__ZSHIREKI_DEMO__?.screenText() ?? '')
  }

  async waitFor(label: string, predicate: (s: string) => boolean, timeoutMs = 15_000): Promise<string> {
    const deadline = Date.now() + timeoutMs
    let last = ''
    while (Date.now() < deadline) {
      last = await this.screen()
      if (predicate(last))
        return last
      await Bun.sleep(40)
    }
    throw new Error(`Timed out (${timeoutMs} ms) waiting for ${label}.\nScreen:\n${last}`)
  }

  send(data: string): Promise<void> {
    return this.page.evaluate(d => window.__ZSHIREKI_DEMO__!.send(d), data)
  }

  type(text: string): Promise<void> {
    return this.page.evaluate(t => window.__ZSHIREKI_DEMO__!.type(t, 12), text)
  }

  /** Cancels any search or draft and leaves a clean prompt on a cleared screen. */
  async reset(): Promise<void> {
    for (let attempt = 0; attempt < 4; attempt++) {
      await this.send('\x07\x1B\x03')
      await Bun.sleep(250)
      if (isCleanPrompt(await this.screen()))
        break
    }
    await this.send('\x0C')
    await this.waitFor('clean prompt at the top', s => isCleanPrompt(s) && s.trimStart().startsWith('╭─'))
    await Bun.sleep(200)
  }

  async ctrlR(tool: Tool, settle: (s: string) => boolean = () => true): Promise<void> {
    await this.send('\x12')
    await this.waitFor(`${tool} search open`, s => isOpen(tool, s) && settle(s), 20_000)
  }
}

interface Scenario {
  id: 'prompt' | 'multiline' | 'multiword' | 'cancel'
  run: (term: Terminal, tool: Tool) => Promise<void>
}

const SCENARIOS: Scenario[] = [
  {
    id: 'prompt',
    async run(term, tool) {
      await term.type('git status -sb')
      await term.send('\r')
      await term.waitFor('git status output and a fresh prompt', s => s.includes('## main') && isCleanPrompt(s))
      await Bun.sleep(200)
      if (tool === 'builtin') {
        await term.ctrlR(tool)
        await term.type('docker')
        await term.waitFor('bck-i-search: docker', s => s.includes('bck-i-search: docker'))
        return
      }
      await term.ctrlR(tool, s => tool === 'fzf' || s.includes('git status -sb'))
    },
  },
  {
    id: 'multiline',
    async run(term, tool) {
      if (tool === 'builtin') {
        await term.ctrlR(tool)
        await term.type('reconcile')
        await term.waitFor('wrapped reconcile match', s => s.includes('bck-i-search: reconcile') && s.includes('X-Trace-Id'))
        return
      }
      await term.ctrlR(tool)
      await term.type('curl')
      if (tool === 'fzf') {
        await term.waitFor('fzf curl matches', s => isFzfOpen(s) && s.includes('\\n'))
        return
      }
      await term.waitFor('zshireki curl matches', s => s.includes('until curl') && s.includes('sleep 2'))
      // Focus the multi-line `curl | jq` pipeline, whose first line also soft-wraps.
      await term.send('\x1B[B')
      await term.waitFor('focus on the curl | jq block', s => /^▎ *curl -fsSL\b/m.test(s) && /\b2\/\d+/.test(s))
    },
  },
  {
    id: 'multiword',
    async run(term, tool) {
      await term.ctrlR(tool)
      await term.type('prod docker')
      if (tool === 'builtin') {
        await term.waitFor('failing bck-i-search', s => s.includes('failing bck-i-search: prod docker'))
        return
      }
      await term.waitFor(`${tool} prod docker matches`, s => s.includes('compose.prod.yml') && s.includes('prod docker'))
    },
  },
  {
    id: 'cancel',
    async run(term, tool) {
      await term.type('until curl')
      // Alt+Enter (ESC CR) inserts a literal newline into the draft.
      await term.send('\x1B\r')
      await Bun.sleep(80)
      await term.type('  sleep')
      await term.waitFor('2-line draft', s => s.includes('until curl') && lastLine(s).includes('sleep'))
      await Bun.sleep(200)
      if (tool === 'builtin') {
        await term.ctrlR(tool)
        return
      }
      if (tool === 'fzf') {
        await term.ctrlR(tool, s => s.includes('sleep'))
        return
      }
      await term.ctrlR(tool, s => s.includes('waiting for api-gateway'))
    },
  },
]

if (!existsSync(join(distDir, 'index.html')) || !existsSync(join(distDir, 'linux/manifest.json')))
  throw new Error('Missing built site in site/dist/ or guest image in site/dist/linux/. Run `task site:image && task site:build` first.')

const preview = await startPreviewServer()
log(`preview server at ${preview.url}`)
const browser = await chromium.launch({ executablePath: findChrome(), headless: true, args: ['--disable-dev-shm-usage'] })
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 })
  page.on('pageerror', err => console.error('[pageerror]', err))
  await page.goto(`${preview.url}?auto=0`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-terminal-state="ready"]', { timeout: 90_000 })
  // Pin the terminal to the card size; xterm refits to it through its ResizeObserver.
  await page.addStyleTag({
    content: `
      .workspace[data-resizable] .terminal-body, .terminal-body {
        box-sizing: border-box !important;
        width: ${TERMINAL_CSS.width + 1}px !important; height: ${TERMINAL_CSS.height + 1}px !important;
        flex: none !important; min-height: 0 !important;
      }
      .terminal-panel .xterm .xterm-viewport { scrollbar-width: none !important; overflow: hidden !important; }
      .terminal-panel .xterm .xterm-viewport::-webkit-scrollbar { display: none !important; }
      .terminal-panel .xterm .xterm-decoration-overview-ruler, .terminal-panel .xterm .scrollbar { display: none !important; }
    `,
  })
  const body = page.locator('.terminal-body')
  await body.scrollIntoViewIfNeeded()
  const term = new Terminal(page)
  await term.waitFor('Jovial prompt', s => s.includes('╭─') && s.includes('╰─'), 60_000)
  await Bun.sleep(600)
  const grid = await page.evaluate(() => `${window.__ZSHIREKI_DEMO__?.cols}x${window.__ZSHIREKI_DEMO__?.rows}`)
  log(`terminal grid ${grid}`)

  for (const theme of ['dark', 'light'] as Theme[]) {
    if (await page.evaluate(() => document.documentElement.dataset.theme ?? 'dark') !== theme) {
      // A theme change re-attaches a fresh shell, so Jovial re-detects the palette through OSC 11.
      await page.evaluate(t => window.__ZSHIREKI_DEMO__!.setTheme(t), theme)
      await Bun.sleep(1500)
      await page.waitForFunction(() => window.__ZSHIREKI_DEMO__?.state === 'ready', undefined, { timeout: 60_000 })
      await term.waitFor(`fresh ${theme} prompt`, isCleanPrompt, 60_000)
      await Bun.sleep(800)
    }
    for (const tool of ['builtin', 'fzf', 'zshireki'] as Tool[]) {
      await term.reset()
      await page.evaluate(t => window.__ZSHIREKI_DEMO__!.selectTool(t), tool)
      await Bun.sleep(300)
      for (const scenario of SCENARIOS) {
        await term.reset()
        await scenario.run(term, tool)
        await Bun.sleep(500)
        const file = join(outDir, `${scenario.id}-${tool}-${theme}.png`)
        // The terminal sits at a fractional y offset; an element shot would round in a 1px
        // line of the tab bar above, so clip whole pixels inside the terminal box instead.
        const box = (await body.boundingBox())!
        const clip = { x: Math.ceil(box.x), y: Math.ceil(box.y), width: TERMINAL_CSS.width, height: TERMINAL_CSS.height }
        await page.screenshot({ path: file, clip, animations: 'disabled', caret: 'hide' })
        log(`captured ${scenario.id}-${tool}-${theme}.png`)
      }
    }
  }
  await term.reset()
}
finally {
  await browser.close()
  await preview.stop()
}
log('PASS')
