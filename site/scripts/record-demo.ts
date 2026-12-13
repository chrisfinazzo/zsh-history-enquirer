#!/usr/bin/env bun
/**
 * Records a deterministic, end-to-end interactive demo video of zshireki running inside
 * the real offline unkernel Alpine Linux VM in Chromium, and transcodes it to docs/assets/demo.mp4.
 *
 * Usage:
 *   bun scripts/record-demo.ts
 *   CHROME="/path/to/chrome" FFMPEG="/path/to/ffmpeg" FFPROBE="/path/to/ffprobe" bun scripts/record-demo.ts
 */
import { $ } from 'bun'
import { existsSync } from 'node:fs'
import { mkdir, readdir, rm } from 'node:fs/promises'
import { join, resolve } from 'node:path'
import { chromium } from 'playwright-core'

const siteDir = resolve(import.meta.dir, '..')
const repoDir = resolve(siteDir, '..')
const distDir = join(siteDir, 'dist')
const outMp4 = join(repoDir, 'docs/assets/demo.mp4')
const workDir = join(siteDir, '.cache/demo-record')
const videoDir = join(workDir, 'video')
const shotsDir = join(workDir, 'shots')

const log = (msg: string) => console.log(`[record-demo] ${msg}`)

function findChrome(): string {
  const candidates = [
    process.env.CHROME,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    Bun.which('google-chrome'),
    Bun.which('chromium'),
    Bun.which('chromium-browser'),
  ].filter((item): item is string => Boolean(item))

  for (const candidate of candidates) {
    if (existsSync(candidate))
      return candidate
  }
  throw new Error('Could not find Chrome/Chromium executable. Set CHROME=/path/to/chrome.')
}

async function startPreviewServer(): Promise<{ url: string, stop: () => Promise<void> }> {
  const proc = Bun.spawn(['pnpm', 'exec', 'vite', 'preview', '--host', '127.0.0.1', '--port', '0'], {
    cwd: siteDir,
    stdout: 'pipe',
    stderr: 'pipe',
  })

  const ANSI_RE = /\x1B\[[0-9;]*m/g
  const decoder = new TextDecoder()
  let buf = ''
  const url = await new Promise<string>((resolveUrl, rejectUrl) => {
    const timer = setTimeout(() => rejectUrl(new Error(`Timed out waiting for vite preview URL; output:\n${buf}`)), 15_000)

    const consume = async (stream: ReadableStream<Uint8Array>) => {
      const reader = stream.getReader()
      try {
        while (true) {
          const { done, value } = await reader.read()
          if (done)
            break
          buf += decoder.decode(value, { stream: true }).replace(ANSI_RE, '')
          const match = /https?:\/\/127\.0\.0\.1:\d+\/?/.exec(buf)
          if (match) {
            clearTimeout(timer)
            resolveUrl(match[0])
            return
          }
        }
      }
      catch {}
    }

    void consume(proc.stdout)
    void consume(proc.stderr)
    void proc.exited.then((code) => {
      clearTimeout(timer)
      rejectUrl(new Error(`vite preview exited early (${code}); output:\n${buf}`))
    })
  })

  return {
    url,
    async stop() {
      proc.kill('SIGTERM')
      await proc.exited.catch(() => {})
    },
  }
}

async function waitForScreen(
  page: import('playwright-core').Page,
  label: string,
  predicate: (text: string) => boolean,
  timeoutMs = 15_000,
): Promise<string> {
  const deadline = Date.now() + timeoutMs
  let last = ''
  while (Date.now() < deadline) {
    last = await page.evaluate(() => window.__ZSHIREKI_DEMO__?.screenText() ?? '')
    if (predicate(last))
      return last
    await Bun.sleep(60)
  }
  throw new Error(`Assertion timed out (${timeoutMs} ms) waiting for ${label}.\nScreen:\n${last}`)
}

async function typeHuman(page: import('playwright-core').Page, text: string, delayMs = 55): Promise<void> {
  await page.evaluate(
    async ({ input, delay }) => {
      await window.__ZSHIREKI_DEMO__!.type(input, delay)
    },
    { input: text, delay: delayMs },
  )
}

async function sendRaw(page: import('playwright-core').Page, seq: string): Promise<void> {
  await page.evaluate((data) => {
    window.__ZSHIREKI_DEMO__!.send(data)
  }, seq)
}

if (!existsSync(join(distDir, 'index.html')) || !existsSync(join(distDir, 'linux/manifest.json')))
  throw new Error('Missing built site in site/dist/ or guest image in site/dist/linux/. Run `task site:image && task site:build` first.')

const chromePath = findChrome()
log(`using Chrome: ${chromePath}`)

await rm(workDir, { recursive: true, force: true })
await mkdir(videoDir, { recursive: true })
await mkdir(shotsDir, { recursive: true })
await mkdir(resolve(outMp4, '..'), { recursive: true })

const preview = await startPreviewServer()
log(`preview server at ${preview.url}`)

const browser = await chromium.launch({
  executablePath: chromePath,
  headless: true,
  args: ['--disable-dev-shm-usage'],
})

let trimSec = 0
let videoPath = ''

try {
  const context = await browser.newContext({
    viewport: { width: 1120, height: 680 },
    deviceScaleFactor: 2,
    recordVideo: {
      dir: videoDir,
      size: { width: 1120, height: 680 },
    },
  })

  const recordStart = performance.now()
  const page = await context.newPage()
  page.on('pageerror', err => console.error('[pageerror]', err))

  await page.goto(preview.url, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-terminal-state="ready"]', { timeout: 60_000 })

  const envInfo = await page.evaluate(() => ({
    isolated: window.crossOriginIsolated,
    cpus: window.__ZSHIREKI_DEMO__?.cpus ?? 0,
    cols: window.__ZSHIREKI_DEMO__?.cols ?? 0,
    rows: window.__ZSHIREKI_DEMO__?.rows ?? 0,
  }))
  log(`terminal ready: isolated=${envInfo.isolated}, cpus=${envInfo.cpus}, grid=${envInfo.cols}x${envInfo.rows}`)
  if (!envInfo.isolated)
    throw new Error('Expected crossOriginIsolated=true on preview server')

  await Bun.sleep(350)
  // Mark trim start slightly before our first keystroke so cold-boot overlay is skipped cleanly.
  trimSec = Math.max(0, (performance.now() - recordStart) / 1000 - 0.15)
  log(`trim start set to ${trimSec.toFixed(2)}s`)

  // 1. Leave genuine shell context above, then open zshireki inline via Ctrl+R
  await typeHuman(page, 'ls', 55)
  await sendRaw(page, '\r')
  await waitForScreen(page, 'ls output above prompt', text => text.includes('compose.prod.yml') && text.includes('README.md'))
  await Bun.sleep(450)

  await sendRaw(page, '\x12')
  const inlineScreen = await waitForScreen(
    page,
    'Ctrl+R inline open preserving scrollback',
    text => text.includes('README.md') && text.includes('compose.prod.yml') && text.includes('▎') && text.includes('insert'),
  )
  if (!inlineScreen.includes('README.md'))
    throw new Error('Expected previous ls output to remain intact above inline zshireki widget')
  await page.screenshot({ path: join(shotsDir, '00-inline.png') })
  log('step 1 passed: inline Ctrl+R preserved shell context above')
  await Bun.sleep(750)

  // 2. Multi-word unordered AND search (`docker prod`), Ctrl+R step down, Enter insert & edit
  await typeHuman(page, 'docker prod', 55)
  const firstMatchScreen = await waitForScreen(
    page,
    'multi-word filter docker prod',
    text => text.includes('docker compose -f compose.prod.yml') && text.includes('logs -f'),
  )
  await Bun.sleep(550)

  await sendRaw(page, '\x12')
  await waitForScreen(
    page,
    'Ctrl+R step to next match',
    text => text !== firstMatchScreen && text.includes('▎') && text.includes('restart api-gateway'),
  )
  log('step 2a passed: multi-word docker prod + Ctrl+R stepping')
  await page.screenshot({ path: join(shotsDir, '01-multiword.png') })
  await Bun.sleep(650)

  await sendRaw(page, '\r')
  await waitForScreen(
    page,
    'Enter inserts command into buffer without executing',
    text => !text.includes('^R/↓ next') && text.includes('docker compose -f compose.prod.yml restart api-gateway'),
  )
  await Bun.sleep(400)
  await typeHuman(page, ' # edit before running', 50)
  await Bun.sleep(600)
  await sendRaw(page, '\x15')
  await Bun.sleep(250)
  log('step 2b passed: insert-without-execute and inline edit')

  // 3. Multiline command (`curl`) with continuous ▎ gutter -> Enter inserts all 3 lines intact
  await typeHuman(page, 'curl', 55)
  await Bun.sleep(200)
  await sendRaw(page, '\x12')
  await waitForScreen(
    page,
    '3-line curl|jq command with continuous gutter',
    text => text.includes('curl -sS') && text.includes('jq -r') && text.includes('column -t') && text.includes('▎'),
  )
  await page.screenshot({ path: join(shotsDir, '02-multiline.png') })
  log('step 3a passed: 3-line curl|jq multiline preview')
  await Bun.sleep(900)

  await sendRaw(page, '\r')
  await waitForScreen(
    page,
    '3-line command inserted into Zsh prompt',
    text => !text.includes('^R/↓ next') && text.includes('curl -sS') && text.includes('column -t'),
  )
  await Bun.sleep(750)
  // Ctrl+C cancels multiline ZLE buffer cleanly back to a fresh single-line prompt.
  await sendRaw(page, '\x03')
  await Bun.sleep(300)
  log('step 3b passed: full 3-line insert and clean break')

  // 4. Unicode / CJK search (`rg 超时`) + zero-latency lossless Esc cancel
  await typeHuman(page, 'rg 超时', 65)
  await Bun.sleep(220)
  await sendRaw(page, '\x12')
  await waitForScreen(
    page,
    'CJK match rendering',
    text => text.includes('数据库连接超时') && text.includes('支付回调超时') && text.includes('▎'),
  )
  await page.screenshot({ path: join(shotsDir, '03-cjk.png') })
  log('step 4a passed: CJK double-width alignment and highlight')
  await Bun.sleep(850)

  await sendRaw(page, '\x1B')
  await waitForScreen(
    page,
    'Esc lossless cancel preserving query',
    text => !text.includes('^R/↓ next') && !text.includes('数据库连接超时') && text.includes('zshireki') && text.includes('rg 超时'),
  )
  await page.screenshot({ path: join(shotsDir, '04-esc-preserved.png') })
  log('step 4b passed: Esc zero-residue cancel with prompt + query preserved')
  await Bun.sleep(1100)

  const recorded = page.video()
  await context.close()
  videoPath = recorded ? await recorded.path() : ''
}
finally {
  await browser.close()
  await preview.stop()
}

if (!videoPath || !existsSync(videoPath)) {
  const files = await readdir(videoDir)
  const webm = files.find(f => f.endsWith('.webm'))
  if (!webm)
    throw new Error(`Playwright produced no video in ${videoDir}`)
  videoPath = join(videoDir, webm)
}

const ffmpegBin = process.env.FFMPEG || 'ffmpeg'
const ffprobeBin = process.env.FFPROBE || 'ffprobe'

log(`transcoding ${videoPath} (trim ${trimSec.toFixed(2)}s) -> ${outMp4}`)
await $`${ffmpegBin} -y -ss ${trimSec.toFixed(3)} -i ${videoPath} -vf "scale=trunc(iw/2)*2:trunc(ih/2)*2" -c:v libx264 -pix_fmt yuv420p -crf 18 -preset slow -movflags +faststart -an ${outMp4}`.quiet()

const probeRaw = await $`${ffprobeBin} -v error -select_streams v:0 -show_entries stream=codec_name,pix_fmt,width,height,r_frame_rate -show_entries format=duration,size -of json ${outMp4}`.text()
const probe = JSON.parse(probeRaw) as {
  streams: Array<{ codec_name: string, pix_fmt: string, width: number, height: number, r_frame_rate: string }>
  format: { duration: string, size: string }
}
const stream = probe.streams[0]
const duration = Number(probe.format.duration)
const sizeKb = (Number(probe.format.size) / 1024).toFixed(1)

if (!stream || stream.codec_name !== 'h264' || stream.pix_fmt !== 'yuv420p' || duration < 4)
  throw new Error(`Unexpected MP4 probe result: ${probeRaw}`)

log(`PASS — ${outMp4} (${stream.width}x${stream.height}, ${stream.codec_name}/${stream.pix_fmt}, ${duration.toFixed(2)}s, ${sizeKb} KiB)`)
log(`inspection screenshots saved in ${shotsDir}`)
