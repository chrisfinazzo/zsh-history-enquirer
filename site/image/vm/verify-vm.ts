/**
 * Offline headless verification of the published zshireki unkernel image.
 * Boots with NO network backend, validates shell readiness, first-key echo latency (< 200ms),
 * architecture, zshireki init hook, interactive Ctrl+R inline launch, multi-word filtering,
 * Enter insert-without-execute, and CJK search + Esc cancel.
 *
 * Requires Node >= 24 (WebAssembly JSPI).
 * Source: unkernel@0.2.0-261124-c08e977 dist/node.d.mts.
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

const pty = await vm.spawn(undefined, undefined, { cols: 100, rows: 28, user: 'root' })

const decoder = new TextDecoder()
let rawOutput = ''
const listeners: Array<() => void> = []

void pty.output.pipeTo(new WritableStream({
  write(bytes) {
    const chunk = decoder.decode(bytes, { stream: true })
    rawOutput += chunk
    if (chunk.includes('\x1B]11;?'))
      void pty.write('\x1B]11;rgb:0d0d/0f0f/1212\x1B\\')
    if (chunk.includes('\x1B]10;?'))
      void pty.write('\x1B]10;rgb:e6e6/eded/f3f3\x1B\\')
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
  // 1. Wait for OSC 777 zshireki-ready
  await waitFor('zshireki-ready OSC', raw => raw.includes('\x1B]777;zshireki-ready\x07'), 30_000)
  const bootMs = performance.now() - t0
  log(`prompt ready offline in ${bootMs.toFixed(0)} ms`)

  // Small settle so prompt bytes flush before timing first keystroke
  await new Promise(resolve => setTimeout(resolve, 60))

  // 2. First-key echo latency (guards against FSH/network 5s stall)
  const beforeKeyLen = stripAnsi(rawOutput).length
  const keyStart = performance.now()
  await pty.write('e')
  await waitFor('first-key echo', (_raw, plain) => plain.slice(beforeKeyLen).includes('e'), 8_000)
  const firstKeyMs = performance.now() - keyStart
  log(`first-key echo latency: ${firstKeyMs.toFixed(1)} ms (limit ${maxFirstKeyMs} ms)`)
  if (firstKeyMs > maxFirstKeyMs)
    throw new Error(`first-key echo latency ${firstKeyMs.toFixed(1)} ms exceeded ${maxFirstKeyMs} ms`)

  // 3. Complete command checking arch, version, and Ctrl+R widget binding
  const beforeInfo = stripAnsi(rawOutput).length
  await pty.write('cho "ARCH=$(uname -m)|VER=$(zshireki --version)|BIND=$(bindkey \'^R\')"\r')
  await waitFor(
    'version and bindkey output',
    (_raw, plain) => {
      const seg = plain.slice(beforeInfo)
      return seg.includes('ARCH=aarch64') && seg.includes('VER=zshireki') && seg.includes('_zshireki_widget')
    },
    10_000,
  )
  log('verified aarch64, zshireki --version, and ^R -> _zshireki_widget')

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

  // 5. Type multi-word query `docker prod` and wait for the footer line to ensure the full frame flushed
  const beforeFilter = stripAnsi(rawOutput).length
  await pty.write('docker prod')
  await waitFor(
    'multi-word filter docker prod',
    (_raw, plain) => {
      const seg = plain.slice(beforeFilter)
      return seg.includes('compose.prod.yml') && seg.includes('1/4')
    },
    8_000,
  )
  log('verified multi-word filtering: docker prod -> compose.prod.yml')

  // 6. Press Enter -> wait for ZLE prompt repaint (proving zshireki exited cleanly back to Zsh)
  const beforeInsert = stripAnsi(rawOutput).length
  await pty.write('\r')
  await waitFor(
    'Enter inserts command into ZLE prompt',
    (_raw, plain) => plain.slice(beforeInsert).includes('❯ docker compose -f compose.prod.yml'),
    10_000,
  )
  await new Promise(resolve => setTimeout(resolve, 100))
  await pty.write('\x15')
  await new Promise(resolve => setTimeout(resolve, 100))

  // 7. CJK pre-fill + wait for echo in Zsh before opening picker + Esc lossless cancel
  const beforeCjkType = stripAnsi(rawOutput).length
  await pty.write('rg 超时')
  await waitFor('CJK pre-fill echo in Zsh', (_raw, plain) => plain.slice(beforeCjkType).includes('超时'), 8_000)
  const beforeCjk = stripAnsi(rawOutput).length
  await pty.write('\x12')
  await waitFor(
    'CJK history filter (including Zsh Metafied 0x83 UTF-8 bytes)',
    (_raw, plain) => {
      const seg = plain.slice(beforeCjk)
      return seg.includes('数据库连接超时') && seg.includes('支付回调超时') && !seg.includes('\uFFFD')
    },
    10_000,
  )
  log('verified CJK + Metafication filtering: rg 超时 -> 数据库连接超时 & 支付回调超时')

  // Esc exits cleanly and preserves query
  const beforeEsc = stripAnsi(rawOutput).length
  await pty.write('\x1B')
  await waitFor('Esc restores prompt with preserved CJK query', (_raw, plain) => plain.slice(beforeEsc).includes('❯ rg 超时'), 8_000)
  await pty.write('\x03')
  await new Promise(resolve => setTimeout(resolve, 80))
  const beforeFinal = stripAnsi(rawOutput).length
  await pty.write('echo VERIFY_OK\r')
  await waitFor('final shell health check', (_raw, plain) => plain.slice(beforeFinal).includes('VERIFY_OK'), 8_000)

  const summary = {
    ok: true,
    bootMs: Math.round(bootMs),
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
