/**
 * Boots the published images offline (no network) and records every byte range read
 * from both the distro image and data disk until Zsh emits BOTH OSC 777 `zshireki-ready`
 * (first Jovial prompt) and `zshireki-plugins-ready` (deferred FSH + autosuggestions).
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
    'timeout-ms': { type: 'string', default: '60000' },
  },
})
if (!options.manifest)
  throw new Error('usage: trace-boot.ts --manifest <public/linux/manifest.json>')

const manifest: DiskManifest = JSON.parse(await readFile(options.manifest, 'utf8'))
const dir = dirname(options.manifest)
const log = (message: string) => process.stderr.write(`[trace-boot] ${message}\n`)

class TracedImage implements DiskBase {
  readonly size: number
  readonly identity: string
  readonly order: number[] = []
  readonly reads: Array<[number, number]> = []
  readBytes = 0
  readonly #image: PackedImage
  readonly #loaded = new Map<number, Uint8Array>()

  constructor(image: PackedImage, identity: string) {
    this.#image = image
    this.size = image.size
    this.identity = identity
  }

  async read(offset: number, length: number): Promise<Uint8Array> {
    this.readBytes += length
    this.reads.push([offset, length])
    const { chunkSize, chunks } = this.#image
    const out = new Uint8Array(length)
    for (let at = offset; at < offset + length;) {
      const index = Math.floor(at / chunkSize)
      if (chunks[index] && !this.order.includes(index))
        this.order.push(index)
      const start = at - index * chunkSize
      const count = Math.min(chunkSize - start, offset + length - at)
      out.set((await this.#chunk(index)).subarray(start, start + count), at - offset)
      at += count
    }
    return out
  }

  async #chunk(index: number): Promise<Uint8Array> {
    let bytes = this.#loaded.get(index)
    if (!bytes) {
      const file = this.#image.chunks[index]
      bytes = file
        ? new Uint8Array(gunzipSync(await readFile(join(dir, file))))
        : new Uint8Array(this.#image.chunkSize)
      this.#loaded.set(index, bytes)
    }
    return bytes
  }
}

const data = new TracedImage(manifest, `trace:${manifest.inputHash}`)
const distro = new TracedImage(manifest.distro, `trace:${manifest.distro.sha256}`)

const t0 = performance.now()
const vm = await createKernel({ distro: new BaseDisk(distro), disks: [new CowDisk(data)] })
const pty = await vm.spawn(undefined, undefined, { cols: 112, rows: 28, user: 'root' })

const decoder = new TextDecoder()
let output = ''
let promptReadyAt = 0
let pluginsReadyAt = 0
const READY_OSC = '\x1B]777;zshireki-ready\x07'
const PLUGINS_OSC = '\x1B]777;zshireki-plugins-ready\x07'

void pty.output.pipeTo(new WritableStream({
  write(bytes) {
    const text = decoder.decode(bytes, { stream: true })
    output += text
    if (text.includes('\x1B]11;?'))
      void pty.write('\x1B]11;rgb:1e1e/2020/2c2c\x1B\\')
    if (text.includes('\x1B]10;?'))
      void pty.write('\x1B]10;rgb:f2f2/f4f4/f8f8\x1B\\')
    if (/\x1B\[0?c/.test(text))
      void pty.write('\x1B[?62;22c')
    if (text.includes('\x1B[6n'))
      void pty.write('\x1B[1;1R')
    if (!promptReadyAt && output.includes(READY_OSC))
      promptReadyAt = performance.now()
    if (!pluginsReadyAt && output.includes(PLUGINS_OSC))
      pluginsReadyAt = performance.now()
  },
})).catch(() => {})

const deadline = Date.now() + Number(options['timeout-ms'])
while ((!promptReadyAt || !pluginsReadyAt) && Date.now() < deadline)
  await new Promise(resolve => setTimeout(resolve, 20))

if (!promptReadyAt || !pluginsReadyAt) {
  log(
    `timeout waiting for prompt(${Boolean(promptReadyAt)}) and plugins(${Boolean(pluginsReadyAt)}) after ${options['timeout-ms']} ms; tail: ${JSON.stringify(output.slice(-400))}`,
  )
  await vm.stop()
  process.exit(1)
}

// Drive one real Ctrl+R -> Esc cycle so the static zshireki binary and preloaded
// .zsh_history chunks are packed directly into the parallel boot bundle, eliminating
// sequential HTTP demand-paging stalls on the user's first Ctrl+R press.
const beforeCtrlR = output.length
await pty.write('\x12')
while (!output.slice(beforeCtrlR).includes('▎') && Date.now() < deadline)
  await new Promise(resolve => setTimeout(resolve, 20))
if (!output.slice(beforeCtrlR).includes('▎')) {
  log(`timeout waiting for traced Ctrl+R open; tail: ${JSON.stringify(output.slice(-400))}`)
  await vm.stop()
  process.exit(1)
}
const ctrlRReadyAt = performance.now()
const beforeEsc = output.length
await pty.write('\x1B')
while (!output.slice(beforeEsc).includes('╭─') && Date.now() < deadline)
  await new Promise(resolve => setTimeout(resolve, 20))

await new Promise(resolve => setTimeout(resolve, 120))

const fmt = (img: TracedImage) => `${img.order.length} chunks, ${(img.readBytes / 2 ** 20).toFixed(2)} MiB`
log(
  `prompt ready in ${((promptReadyAt - t0) / 1000).toFixed(2)} s, plugins ready in ${((pluginsReadyAt - t0) / 1000).toFixed(2)} s, first Ctrl+R warmed in ${((ctrlRReadyAt - pluginsReadyAt)).toFixed(0)} ms; distro ${fmt(distro)}, data ${fmt(data)}`,
)

const trace = (img: TracedImage) => ({ boot: img.order, reads: img.reads })
process.stdout.write(`${JSON.stringify({ data: trace(data), distro: trace(distro) })}\n`)
await vm.stop()
process.exit(0)
