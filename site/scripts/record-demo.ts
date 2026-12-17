#!/usr/bin/env bun
/**
 * Records a deterministic, razor-sharp, terminal-only interactive demo of zshireki running
 * inside the real offline unkernel Alpine Linux VM (with Jovial theme + Fast Syntax Highlighting).
 *
 * Captures direct 2x Retina RGB PNG keyframes of the terminal viewport (avoiding VP9/YUV420p
 * chroma-subsampling blur) and assembles:
 *   - site/public/images/demo.webp (lossless 2x Animated WebP for crisp GitHub README playback)
 *   - site/public/images/demo.mp4 + docs/assets/demo.mp4 (H.264 MP4)
 *
 * Usage:
 *   bun scripts/record-demo.ts
 *   CHROME="/path/to/chrome" FFMPEG="/path/to/ffmpeg" FFPROBE="/path/to/ffprobe" IMG2WEBP="/path/to/img2webp" bun scripts/record-demo.ts
 */
import { $ } from 'bun'
import { existsSync } from 'node:fs'
import { mkdir, rm, writeFile } from 'node:fs/promises'
import { join, resolve } from 'node:path'
import { chromium } from 'playwright-core'

const siteDir = resolve(import.meta.dir, '..')
const repoDir = resolve(siteDir, '..')
const distDir = join(siteDir, 'dist')
const outMp4 = join(repoDir, 'docs/assets/demo.mp4')
const outSiteMp4 = join(siteDir, 'public/images/demo.mp4')
const outSiteWebp = join(siteDir, 'public/images/demo.webp')
const workDir = join(siteDir, '.cache/demo-record')
const framesDir = join(workDir, 'frames')
const shotsDir = join(workDir, 'shots')

const log = (msg: string) => console.log(`[record-demo] ${msg}`)

interface CapturedFrame {
  path: string
  durationMs: number
}

function findChrome(): string {
  const candidates = [
    process.env.CHROME,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/Chromium',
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
    await Bun.sleep(40)
  }
  throw new Error(`Assertion timed out (${timeoutMs} ms) waiting for ${label}.\nScreen:\n${last}`)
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
await mkdir(framesDir, { recursive: true })
await mkdir(shotsDir, { recursive: true })
await mkdir(resolve(outMp4, '..'), { recursive: true })
await mkdir(resolve(outSiteMp4, '..'), { recursive: true })

const preview = await startPreviewServer()
log(`preview server at ${preview.url}`)

const browser = await chromium.launch({
  executablePath: chromePath,
  headless: true,
  args: ['--disable-dev-shm-usage'],
})

const frames: CapturedFrame[] = []

try {
  const context = await browser.newContext({
    viewport: { width: 1020, height: 760 },
    deviceScaleFactor: 2,
  })

  const page = await context.newPage()
  page.on('pageerror', err => console.error('[pageerror]', err))

  await page.goto(`${preview.url}?auto=0`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('[data-terminal-state="ready"]', { timeout: 60_000 })

  // Hide xterm scrollbar so the terminal-only capture has clean edges on all 4 sides.
  await page.addStyleTag({
    content: `
      .terminal-panel .xterm .xterm-viewport { scrollbar-width: none !important; overflow: hidden !important; }
      .terminal-panel .xterm .xterm-viewport::-webkit-scrollbar { display: none !important; }
    `,
  })

  await page.evaluate(() => {
    const body = document.querySelector<HTMLElement>('.terminal-body')
    body?.scrollIntoView({ block: 'center', behavior: 'instant' })
  })
  await Bun.sleep(150)

  const termLocator = page.locator('.terminal-body')
  const rawBox = await termLocator.boundingBox()
  if (!rawBox)
    throw new Error('Could not locate .terminal-body bounding box')
  const clip = {
    x: Math.floor(rawBox.x),
    y: Math.floor(rawBox.y),
    width: Math.floor(rawBox.width / 2) * 2,
    height: Math.floor(rawBox.height / 2) * 2,
  }
  log(`terminal-only capture clip: ${clip.width}x${clip.height} (@2x = ${clip.width * 2}x${clip.height * 2})`)

  const envInfo = await page.evaluate(() => ({
    isolated: window.crossOriginIsolated,
    cpus: window.__ZSHIREKI_DEMO__?.cpus ?? 0,
    cols: window.__ZSHIREKI_DEMO__?.cols ?? 0,
    rows: window.__ZSHIREKI_DEMO__?.rows ?? 0,
  }))
  log(`terminal ready: isolated=${envInfo.isolated}, cpus=${envInfo.cpus}, grid=${envInfo.cols}x${envInfo.rows}`)
  if (!envInfo.isolated)
    throw new Error('Expected crossOriginIsolated=true on preview server')

  await waitForScreen(page, 'Jovial two-line prompt', text => text.includes('╭─') && text.includes('╰─'))
  await Bun.sleep(220)

  const snap = async (durationMs: number, saveShot?: string): Promise<void> => {
    const idx = String(frames.length).padStart(4, '0')
    const file = join(framesDir, `frame_${idx}.png`)
    await page.screenshot({ path: file, clip })
    frames.push({ path: file, durationMs })
    if (saveShot)
      await Bun.write(join(shotsDir, saveShot), Bun.file(file))
  }

  const typeSnapped = async (text: string, charMs = 85): Promise<void> => {
    for (const ch of text) {
      await sendRaw(page, ch)
      await Bun.sleep(55)
      await snap(charMs)
    }
  }

  // Initial clean Jovial prompt
  await snap(600)

  // 1. Run `git status -sb`, then open zshireki inline preserving Jovial prompt & scrollback
  await typeSnapped('git status -sb', 75)
  await sendRaw(page, '\r')
  await waitForScreen(page, 'git status output above prompt', text => text.includes('## main') && text.includes('╰─'))
  await Bun.sleep(100)
  await snap(650)

  await sendRaw(page, '\x12')
  const inlineScreen = await waitForScreen(
    page,
    'Ctrl+R inline open preserving Jovial prompt and scrollback',
    text => text.includes('## main') && text.includes('╭─') && text.includes('▎') && text.includes('insert'),
  )
  if (!inlineScreen.includes('## main') || !inlineScreen.includes('╭─'))
    throw new Error('Expected previous git status output and Jovial prompt to remain intact above inline zshireki widget')
  await Bun.sleep(80)
  await snap(1350, '00-inline-jovial.png')
  log('step 1 passed: inline Ctrl+R preserved Jovial two-line prompt & scrollback')

  // 2. Unordered multi-word search (`prod docker`), Ctrl+R step down, Enter insert & inline edit
  await typeSnapped('prod docker', 90)
  const firstMatchScreen = await waitForScreen(
    page,
    'multi-word filter prod docker',
    text => text.includes('docker compose -f compose.prod.yml') && text.includes('logs -f'),
  )
  await Bun.sleep(80)
  await snap(850)

  await sendRaw(page, '\x12')
  await waitForScreen(
    page,
    'Ctrl+R step to next match',
    text => text !== firstMatchScreen && text.includes('▎') && text.includes('restart api-gateway'),
  )
  await Bun.sleep(80)
  await snap(1150, '01-multiword.png')
  log('step 2a passed: multi-word prod docker + Ctrl+R stepping')

  await sendRaw(page, '\r')
  await waitForScreen(
    page,
    'Enter inserts command into buffer without executing',
    text => !text.includes('^R/↓ next') && text.includes('docker compose -f compose.prod.yml restart api-gateway'),
  )
  await Bun.sleep(80)
  await snap(750)
  await typeSnapped(' # edit before running', 65)
  await snap(750)
  await sendRaw(page, '\x03')
  await Bun.sleep(140)
  await snap(320)
  log('step 2b passed: insert-without-execute and inline edit')

  // 3. 28-line YAML auto-expand + intra-item PageDown scrolling + full Enter insert
  await sendRaw(page, '\x12')
  await waitForScreen(page, 'zshireki open for multiline scroll', text => text.includes('▎'))
  await typeSnapped('cat compose.prod.yml', 70)
  await waitForScreen(
    page,
    '28-line compose.prod.yml YAML auto-expanded with scroll indicator',
    text => text.includes('cat <<\'YAML\' > compose.prod.yml') && /L1-\d+\/28/.test(text),
  )
  await Bun.sleep(80)
  await snap(1200, '02-multiline-20.png')

  await sendRaw(page, '\x1B[6~')
  await waitForScreen(page, 'intra-item PageDown reached bottom of 28-line YAML', text => text.includes('↑ (+') && text.includes('redis:7.4-alpine'))
  await Bun.sleep(80)
  await snap(1150)

  await sendRaw(page, '\r')
  await waitForScreen(
    page,
    '28-line YAML inserted into Zsh prompt',
    text => !text.includes('^R/↓ next') && text.includes('redis:7.4-alpine') && text.includes('YAML'),
  )
  await Bun.sleep(80)
  await snap(1050)
  await sendRaw(page, '\x03')
  await Bun.sleep(140)
  await snap(320)
  log('step 3 passed: 28-line auto-expand, intra-item PageDown scroll, and full Enter insert')

  // 4. Multiline input (`curl\n  jq`) + Ctrl+R + lossless Esc preserving both lines and Jovial prompt
  await typeSnapped('curl', 80)
  await sendRaw(page, '\x1B\r')
  await Bun.sleep(80)
  await typeSnapped('  jq', 80)
  await waitForScreen(page, '2-line curl / jq typed in ZLE', text => text.includes('curl') && text.includes('jq'))
  await snap(550)

  await sendRaw(page, '\x12')
  await waitForScreen(page, 'Ctrl+R from 2-line input', text => text.includes('▎') && text.includes('v1/deployments'))
  await Bun.sleep(80)
  await snap(1100)

  await sendRaw(page, '\x1B')
  await waitForScreen(
    page,
    'Esc preserves 2-line input and Jovial prompt',
    text => !text.includes('^R/↓ next') && text.includes('╭─') && text.includes('curl') && text.includes('jq'),
  )
  await Bun.sleep(80)
  await snap(1050, '03-multiline-esc.png')
  await sendRaw(page, '\x03')
  await Bun.sleep(140)
  await snap(320)
  log('step 4 passed: 2-line buffer + Esc lossless preservation')

  // 5. Keyword search (`rg timeout`) + lossless Esc cancel
  await typeSnapped('rg timeout', 100)
  await Bun.sleep(100)
  await snap(420)
  await sendRaw(page, '\x12')
  await waitForScreen(
    page,
    'keyword match rendering',
    text => text.includes('database connection timeout') && text.includes('payment callback timeout') && text.includes('▎'),
  )
  await Bun.sleep(80)
  await snap(1250, '04-keyword.png')
  log('step 5a passed: keyword match and highlight')

  await sendRaw(page, '\x1B')
  await waitForScreen(
    page,
    'Esc lossless cancel preserving the query',
    text => !text.includes('^R/↓ next') && !text.includes('database connection timeout') && text.includes('╭─') && text.includes('rg timeout'),
  )
  await Bun.sleep(80)
  await snap(1300, '05-esc-preserved.png')
  log('step 5b passed: Esc zero-residue cancel with Jovial prompt + query preserved')

  await context.close()
}
finally {
  await browser.close()
  await preview.stop()
}

const ffmpegBin = process.env.FFMPEG || 'ffmpeg'
const ffprobeBin = process.env.FFPROBE || 'ffprobe'
const img2webpBin = process.env.IMG2WEBP || 'img2webp'

// 1. Assemble 100% lossless 2x Retina Animated WebP via img2webp (exact PNG pixel sharpness!)
log(`assembling lossless 2x Retina animated WebP from ${frames.length} keyframes -> ${outSiteWebp}`)
const webpArgs: string[] = ['-loop', '0']
for (const frame of frames)
  webpArgs.push('-d', String(frame.durationMs), '-lossless', '-q', '80', '-m', '4', frame.path)
webpArgs.push('-o', outSiteWebp)
await $`${img2webpBin} ${webpArgs}`.quiet()

const webpBytes = Bun.file(outSiteWebp).size
const webpSizeKb = (webpBytes / 1024).toFixed(1)
if (webpBytes >= 4.5 * 1024 * 1024)
  throw new Error(`Animated WebP ${outSiteWebp} is ${webpSizeKb} KiB (too close to GitHub Camo 5 MiB limit)`)

// 2. Assemble crisp H.264 MP4 from the same Retina PNG keyframes using ffmpeg concat demuxer
const concatLines: string[] = []
for (const frame of frames) {
  concatLines.push(`file '${frame.path.replaceAll('\'', '\'\\\'\'')}'`)
  concatLines.push(`duration ${(frame.durationMs / 1000).toFixed(3)}`)
}
if (frames.length > 0)
  concatLines.push(`file '${frames[frames.length - 1].path.replaceAll('\'', '\'\\\'\'')}'`)
const concatFile = join(workDir, 'frames.ffconcat')
await writeFile(concatFile, `${concatLines.join('\n')}\n`)

log(`encoding crisp MP4 -> ${outMp4}`)
await $`${ffmpegBin} -y -v error -f concat -safe 0 -i ${concatFile} -vf "scale=trunc(iw/2)*2:trunc(ih/2)*2" -fps_mode vfr -c:v libx264 -pix_fmt yuv420p -crf 16 -preset slow -movflags +faststart -an ${outMp4}`.quiet()
await Bun.write(outSiteMp4, Bun.file(outMp4))

const probeRaw = await $`${ffprobeBin} -v error -select_streams v:0 -show_entries stream=codec_name,pix_fmt,width,height -show_entries format=duration,size -of json ${outMp4}`.text()
const probe = JSON.parse(probeRaw) as {
  streams: Array<{ codec_name: string, pix_fmt: string, width: number, height: number }>
  format: { duration: string, size: string }
}
const stream = probe.streams[0]
const duration = Number(probe.format.duration)
const sizeKb = (Number(probe.format.size) / 1024).toFixed(1)

if (!stream || stream.codec_name !== 'h264' || stream.pix_fmt !== 'yuv420p' || duration < 4)
  throw new Error(`Unexpected MP4 probe result: ${probeRaw}`)

log(`PASS — ${outMp4} (${stream.width}x${stream.height}, ${stream.codec_name}/${stream.pix_fmt}, ${duration.toFixed(2)}s, ${sizeKb} KiB)`)
log(`PASS — ${outSiteWebp} (${webpSizeKb} KiB, lossless 2x Retina animated WebP)`)
log(`inspection screenshots saved in ${shotsDir}`)
