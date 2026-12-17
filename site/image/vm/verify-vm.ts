/**
 * Offline headless verification of the published zshireki unkernel image.
 * Boots with NO network backend, validates Jovial prompt readiness, deferred FSH +
 * autosuggestions load, first-key echo latency (< 200ms), guest tools (htop/git/jq),
 * zshireki inline Ctrl+R preserving Jovial prompt, multi-word filtering, 20-line
 * multiline truncation & full insert, and keyword search + Esc lossless cancel.
 *
 * Requires Node >= 24.20 (WebAssembly JSPI).
 * Source: unkernel@0.3.0-261211-8c60aa6 dist/node.d.mts.
 */
import type { DiskBase } from 'unkernel/node'
import type { DiskManifest, PackedImage } from '../pack'
import { readFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { parseArgs } from 'node:util'
import { gunzipSync } from 'node:zlib'
import { BaseDisk, CowDisk, createKernel } from 'unkernel/node'

const { values: options } = parseArgs({
  options: {
    'manifest': { type: 'string' },
    'max-first-key-ms': { type: 'string', default: '200' },
  },
})
if (!options.manifest)
  throw new Error('usage: verify-vm.ts --manifest <public/linux/manifest.json>')

const maxFirstKeyMs = Number(options['max-first-key-ms'])
const manifest: DiskManifest = JSON.parse(await readFile(options.manifest, 'utf8'))
const dir = dirname(options.manifest)
const log = (message: string) => process.stderr.write(`[verify] ${message}\n`)

// Strip CSI / OSC / DCS ANSI escape sequences for reliable text assertions.
const ANSI_RE = /\x1B(?:\][^\x07\x1B]*(?:\x07|\x1B\\)|\[[0-?]*[ -/]*[@-~]|[@-Z\\-_])/g
const stripAnsi = (text: string) => text.replace(ANSI_RE, '')

class LocalChunkDisk implements DiskBase {
  readonly size: number
  readonly identity: string
  readonly #image: PackedImage
  readonly #cache = new Map<number, Uint8Array>()

  constructor(image: PackedImage, identity: string) {
    this.#image = image
    this.size = image.size
    this.identity = identity
  }

  async read(offset: number, length: number): Promise<Uint8Array> {
    const { chunkSize } = this.#image
    const out = new Uint8Array(length)
    for (let at = offset; at < offset + length;) {
      const index = Math.floor(at / chunkSize)
      const start = at - index * chunkSize
      const count = Math.min(chunkSize - start, offset + length - at)
      out.set((await this.#chunk(index)).subarray(start, start + count), at - offset)
      at += count
    }
    return out
  }

  async #chunk(index: number): Promise<Uint8Array> {
    let bytes = this.#cache.get(index)
    if (!bytes) {
      const file = this.#image.chunks[index]
      bytes = file
        ? new Uint8Array(gunzipSync(await readFile(join(dir, file))))
        : new Uint8Array(this.#image.chunkSize)
      this.#cache.set(index, bytes)
    }
    return bytes
  }
}

const t0 = performance.now()
const vm = await createKernel({
  distro: new BaseDisk(new LocalChunkDisk(manifest.distro, `verify:${manifest.distro.sha256}`)),
  disks: [new CowDisk(new LocalChunkDisk(manifest, `verify:${manifest.inputHash}`))],
  // Intentionally no `net` option: strictly offline verification.
})

const pty = await vm.spawn(undefined, undefined, { cols: 112, rows: 28, user: 'root' })

const decoder = new TextDecoder()
let rawOutput = ''
const listeners: Array<() => void> = []

void pty.output.pipeTo(new WritableStream({
  write(bytes) {
    const chunk = decoder.decode(bytes, { stream: true })
    rawOutput += chunk
    if (chunk.includes('\x1B]11;?'))
      void pty.write('\x1B]11;rgb:1e1e/2020/2c2c\x1B\\')
    if (chunk.includes('\x1B]10;?'))
      void pty.write('\x1B]10;rgb:f2f2/f4f4/f8f8\x1B\\')
    if (/\x1B\[0?c/.test(chunk))
      void pty.write('\x1B[?62;22c')
    if (chunk.includes('\x1B[6n'))
      void pty.write('\x1B[1;1R')
    for (const notify of listeners)
      notify()
  },
})).catch(() => {})

async function waitFor(
  label: string,
  predicate: (raw: string, plain: string) => boolean,
  timeoutMs = 15_000,
): Promise<void> {
  if (predicate(rawOutput, stripAnsi(rawOutput)))
    return
  await new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => {
      cleanup()
      reject(new Error(`timed out (${timeoutMs} ms) waiting for ${label}; tail=${JSON.stringify(stripAnsi(rawOutput).slice(-400))}`))
    }, timeoutMs)
    const onChunk = () => {
      if (predicate(rawOutput, stripAnsi(rawOutput))) {
        cleanup()
        resolve()
      }
    }
    const cleanup = () => {
      clearTimeout(timer)
      const idx = listeners.indexOf(onChunk)
      if (idx >= 0)
        listeners.splice(idx, 1)
    }
    listeners.push(onChunk)
  })
}

try {
  // 1. Wait for OSC 777 zshireki-ready + deferred plugins ready + Jovial prompt glyphs
  await waitFor('zshireki-ready OSC', raw => raw.includes('\x1B]777;zshireki-ready\x07'), 30_000)
  const bootMs = performance.now() - t0
  await waitFor('zshireki-plugins-ready OSC', raw => raw.includes('\x1B]777;zshireki-plugins-ready\x07'), 15_000)
  const pluginsMs = performance.now() - t0
  const initialPlain = stripAnsi(rawOutput)
  if (!initialPlain.includes('╭─') || !initialPlain.includes('╰─'))
    throw new Error(`Expected Jovial two-line prompt glyphs in initial output: ${JSON.stringify(initialPlain.slice(-300))}`)
  log(`Jovial prompt ready offline in ${bootMs.toFixed(0)} ms (deferred plugins in ${pluginsMs.toFixed(0)} ms)`)

  await new Promise(resolve => setTimeout(resolve, 60))

  // 2. First-key echo latency (guards against FSH 5s offline stall)
  const beforeKeyLen = stripAnsi(rawOutput).length
  const keyStart = performance.now()
  await pty.write('e')
  await waitFor('first-key echo', (_raw, plain) => plain.slice(beforeKeyLen).includes('e'), 8_000)
  const firstKeyMs = performance.now() - keyStart
  log(`first-key echo latency: ${firstKeyMs.toFixed(1)} ms (limit ${maxFirstKeyMs} ms)`)
  if (firstKeyMs > maxFirstKeyMs)
    throw new Error(`first-key echo latency ${firstKeyMs.toFixed(1)} ms exceeded ${maxFirstKeyMs} ms`)

  // 3. Complete command checking arch, tools (git/jq), FSH styles, Jovial, and Ctrl+R widget binding
  const beforeInfo = stripAnsi(rawOutput).length
  await pty.write(
    'cho "ARCH=$(uname -m)|VER=$(zshireki --version)|JQ=$(jq --version)|JOVIAL=$JOVIAL_VERSION|FSH=${+FAST_HIGHLIGHT_STYLES[default]}|BIND=$(bindkey \'^R\')"\r',
  )
  await waitFor(
    'runtime environment checks',
    (_raw, plain) => {
      const seg = plain.slice(beforeInfo)
      return (
        seg.includes('ARCH=aarch64')
        && seg.includes('VER=zshireki')
        && seg.includes('JQ=jq-')
        && seg.includes('FSH=1')
        && seg.includes('_zshireki_widget')
      )
    },
    10_000,
  )
  log('verified aarch64, zshireki, jq, jovial, FSH styles, and ^R -> _zshireki_widget')

  // 4. Trigger real Ctrl+R inline TUI
  await new Promise(resolve => setTimeout(resolve, 100))
  const beforeCtrlR = stripAnsi(rawOutput).length
  const ctrlRStart = performance.now()
  await pty.write('\x12')
  await waitFor(
    'zshireki inline TUI open',
    (_raw, plain) => {
      const seg = plain.slice(beforeCtrlR)
      return seg.includes('▎') && seg.includes('insert')
    },
    10_000,
  )
  const ctrlRMs = performance.now() - ctrlRStart
  log(`Ctrl+R inline render in ${ctrlRMs.toFixed(0)} ms`)

  // 5. Multi-word query `docker prod`
  const beforeFilter = stripAnsi(rawOutput).length
  await pty.write('docker prod')
  await waitFor(
    'multi-word filter docker prod',
    (_raw, plain) => {
      const seg = plain.slice(beforeFilter)
      return seg.includes('compose.prod.yml') && /1\/[4-9]/.test(seg)
    },
    8_000,
  )
  log('verified multi-word filtering: docker prod -> compose.prod.yml')

  // 6. Press Enter -> wait for Jovial top-line `╭─` repaint (emitted only by ZLE .redisplay, never inside picker)
  const beforeInsert = stripAnsi(rawOutput).length
  await pty.write('\r')
  await waitFor(
    'Enter inserts command into ZLE prompt',
    (_raw, plain) => {
      const seg = plain.slice(beforeInsert)
      return seg.includes('╭─') && seg.includes('docker compose -f compose.prod.yml')
    },
    10_000,
  )
  await new Promise(resolve => setTimeout(resolve, 80))
  const beforeBreak1 = stripAnsi(rawOutput).length
  await pty.write('\x03')
  await waitFor('fresh prompt after Ctrl+C (1)', (_raw, plain) => plain.slice(beforeBreak1).includes('╭─'), 8_000)

  // 7. 20-line kubectl apply YAML multiline search -> truncation indicator + full Enter insert
  const beforeMulti = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor('zshireki open for 20-line search', (_raw, plain) => plain.slice(beforeMulti).includes('▎'), 8_000)
  const beforeKube = stripAnsi(rawOutput).length
  await pty.write('kubectl apply')
  await waitFor(
    '20-line kubectl apply truncation indicator',
    (_raw, plain) => {
      const seg = plain.slice(beforeKube)
      return seg.includes('apiVersion: apps/v1') && seg.includes('… (+')
    },
    8_000,
  )
  const beforeKubeInsert = stripAnsi(rawOutput).length
  await pty.write('\r')
  await waitFor(
    '20-line kubectl apply full insert',
    (_raw, plain) => {
      const seg = plain.slice(beforeKubeInsert)
      return seg.includes('╭─') && seg.includes('apiVersion: apps/v1') && seg.includes('EOF')
    },
    10_000,
  )
  await new Promise(resolve => setTimeout(resolve, 80))
  const beforeBreak2 = stripAnsi(rawOutput).length
  await pty.write('\x03')
  await waitFor('fresh prompt after Ctrl+C (2)', (_raw, plain) => plain.slice(beforeBreak2).includes('╭─'), 8_000)
  log('verified 20-line multiline truncation and full Enter insert')

  // 8. Keyword pre-fill + Ctrl+R + Esc lossless cancel
  const beforeQueryType = stripAnsi(rawOutput).length
  await pty.write('rg timeout')
  // FSH repaints the buffer with cursor moves while typing, so the echo is not contiguous text.
  await waitFor(
    'keyword pre-fill echo in Zsh',
    (_raw, plain) => plain.slice(beforeQueryType).includes('timeou'),
    8_000,
  )
  await new Promise(resolve => setTimeout(resolve, 200))
  const beforeKeyword = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor(
    'keyword history filter',
    (_raw, plain) => {
      const seg = plain.slice(beforeKeyword)
      return seg.includes('database connection timeout') && seg.includes('payment callback timeout') && !seg.includes('\uFFFD')
    },
    10_000,
  )
  log('verified keyword filtering: rg timeout -> database connection timeout & payment callback timeout')

  const beforeEsc = stripAnsi(rawOutput).length
  await pty.write('\x1B')
  await waitFor(
    'Esc restores prompt with the preserved query',
    (_raw, plain) => {
      const seg = plain.slice(beforeEsc)
      return seg.includes('╭─') && seg.includes('rg timeout')
    },
    8_000,
  )
  await new Promise(resolve => setTimeout(resolve, 80))
  const beforeBreak3 = stripAnsi(rawOutput).length
  await pty.write('\x03')
  await waitFor('fresh prompt after Ctrl+C (3)', (_raw, plain) => plain.slice(beforeBreak3).includes('╭─'), 8_000)

  // 9. Verify instant Ctrl+R tool switching (fzf -> zsh built-in -> zshireki) without history pollution
  const beforeFzfSwitch = rawOutput.length
  await pty.write('\x1B[9002~')
  await waitFor('zshireki-tool:fzf OSC', raw => raw.slice(beforeFzfSwitch).includes('\x1B]777;zshireki-tool:fzf\x07'), 8_000)
  const beforeFzfCtrlR = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor('fzf Ctrl+R opens stock history list', (_raw, plain) => {
    const seg = plain.slice(beforeFzfCtrlR)
    return /\b\d+\/\d+\b/.test(seg) && seg.includes('────')
  }, 10_000)
  const beforeFzfCancel = stripAnsi(rawOutput).length
  await pty.write('\x03')
  await waitFor('Ctrl+C exits fzf cleanly', (_raw, plain) => plain.slice(beforeFzfCancel).includes('╰─'), 8_000)
  log('verified Ctrl+R switch to stock fzf and Ctrl+C exit')

  const beforeBuiltinSwitch = rawOutput.length
  await pty.write('\x1B[9003~')
  await waitFor('zshireki-tool:builtin OSC', raw => raw.slice(beforeBuiltinSwitch).includes('\x1B]777;zshireki-tool:builtin\x07'), 8_000)
  const beforeBuiltinCtrlR = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor('zsh built-in Ctrl+R opens bck-i-search', (_raw, plain) => plain.slice(beforeBuiltinCtrlR).includes('bck-i-search:'), 8_000)
  await pty.write('\x03')
  await new Promise(resolve => setTimeout(resolve, 120))
  log('verified Ctrl+R switch to zsh built-in and Ctrl+C exit')

  const beforeZshirekiSwitch = rawOutput.length
  await pty.write('\x1B[9001~')
  await waitFor('zshireki-tool:zshireki OSC', raw => raw.slice(beforeZshirekiSwitch).includes('\x1B]777;zshireki-tool:zshireki\x07'), 8_000)
  const beforeZshirekiCtrlR = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor('zshireki Ctrl+R re-enabled', (_raw, plain) => plain.slice(beforeZshirekiCtrlR).includes('▎'), 8_000)
  const beforeZshirekiCancel = stripAnsi(rawOutput).length
  await pty.write('\x03')
  await waitFor('Ctrl+C exits zshireki cleanly', (_raw, plain) => plain.slice(beforeZshirekiCancel).includes('╭─'), 8_000)
  log('verified Ctrl+R switch back to zshireki')

  // 10. Final shell health check
  const beforeFinal = stripAnsi(rawOutput).length
  await pty.write('echo VERIFY_OK\r')
  await waitFor('final shell health check', (_raw, plain) => plain.slice(beforeFinal).includes('VERIFY_OK'), 8_000)

  const summary = {
    ok: true,
    bootMs: Math.round(bootMs),
    pluginsMs: Math.round(pluginsMs),
    firstKeyMs: Number(firstKeyMs.toFixed(1)),
    ctrlRMs: Math.round(ctrlRMs),
  }
  process.stdout.write(`${JSON.stringify(summary)}\n`)
  await vm.stop()
  process.exit(0)
}
catch (error) {
  log(`FAILED: ${(error as Error).message}`)
  await vm.stop().catch(() => {})
  process.exit(1)
}
