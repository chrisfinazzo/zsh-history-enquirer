/**
 * Provisions a fresh kwdata overlay disk over unkernel's Alpine aarch64 distro image
 * by booting with host networking, mounting /provision and /zshireki-bin via 9p,
 * executing /provision/setup.sh as root, and powering off cleanly.
 *
 * Requires Node >= 24.20 (WebAssembly JSPI).
 * Source: unkernel@0.3.0-261211-8c60aa6 dist/node.d.mts.
 */
import type { BlockDevice, Subprocess } from 'unkernel/node'
import { readFile, rm } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import {
  bundledBoot,
  createImageFromKwsparse,
  createKernel,
  directBackend,
  F_DISCARD,
  F_FLUSH,
  F_WRITE_ZEROES,
  FileDisk,
  nodeFs,
} from 'unkernel/node'

const { values: options } = parseArgs({
  options: {
    'disk': { type: 'string' },
    'distro': { type: 'string' },
    'guest': { type: 'string' },
    'bin-dir': { type: 'string' },
    'memory': { type: 'string', default: '2048' },
    'input-hash': { type: 'string', default: '' },
    'apk-mirror': { type: 'string', default: '' },
  },
})

if (!options.disk || !options.distro || !options.guest || !options['bin-dir']) {
  throw new Error(
    'usage: provision.ts --disk <file> --distro <alpine.erofs> --guest <dir> --bin-dir <dir> [--memory MiB]',
  )
}

const SLAB = 1 << 20

/** Turns guest discard/fstrim calls into explicit zeros so packImage skips free space. */
class ZeroingDisk implements BlockDevice {
  readonly size: number
  readonly flags: number
  readonly persistent = true
  readonly #file: FileDisk

  constructor(file: FileDisk) {
    this.#file = file
    this.size = file.size
    this.flags = F_FLUSH | F_DISCARD | F_WRITE_ZEROES
  }

  get flushSeq(): number { return this.#file.flushSeq }
  whenFlushed(after: number): Promise<void> { return this.#file.whenFlushed(after) }
  read(off: number, views: Uint8Array[]): void { this.#file.read(off, views) }
  write(off: number, views: Uint8Array[]): void { this.#file.write(off, views) }
  flush(): void { this.#file.flush() }
  discard(off: number, len: number): void { this.#zero(off, len) }
  writeZeroes(off: number, len: number): void { this.#zero(off, len) }

  #zero(off: number, len: number): void {
    const zeros = new Uint8Array(SLAB)
    for (let at = off; at < off + len; at += SLAB) {
      const slab = new Uint8Array(Math.min(SLAB, off + len - at))
      this.#file.read(at, [slab])
      if (slab.some(byte => byte !== 0))
        this.#file.write(at, [zeros.subarray(0, slab.length)])
    }
  }

  close(): void { this.#file.close() }
}

const t0 = performance.now()
const log = (message: string) => process.stderr.write(`[provision] ${message}\n`)

const kernelFile = fileURLToPath(import.meta.resolve('unkernel/unkernel.wasm'))
const unkernelVersion: string = JSON.parse(
  await readFile(fileURLToPath(import.meta.resolve('unkernel/package.json')), 'utf8'),
).version
const module = await WebAssembly.compile(await readFile(kernelFile))
const { datadisk } = bundledBoot(module)
if (!datadisk)
  throw new Error(`${kernelFile} is missing bundled datadisk template`)

await rm(options.disk, { force: true })
await rm(`${options.disk}.kwsnap`, { force: true })
const created = await createImageFromKwsparse(options.disk, datadisk)
log(`unkernel ${unkernelVersion}; data disk ${created.size / 2 ** 20} MiB`)
const disk = new ZeroingDisk(new FileDisk(options.disk))

const vm = await createKernel({
  kernel: module,
  memoryMiB: Number(options.memory),
  distro: options.distro,
  disks: [disk],
  net: directBackend(),
  mounts: {
    '/provision': { fs: nodeFs(options.guest), readOnly: true },
    '/zshireki-bin': { fs: nodeFs(options['bin-dir']), readOnly: true },
  },
})
vm.onOutput(bytes => process.stderr.write(bytes))

// Explicitly spawn as root: unkernel 0.2.0 defaults to uid 1000 (`user`).
const setup: Subprocess = await vm.spawn('/bin/sh', ['/provision/setup.sh'], {
  pty: false,
  user: 'root',
  timeout: 180_000,
  env: {
    IMAGE_INPUT_HASH: options['input-hash'],
    UNKERNEL_VERSION: unkernelVersion,
    APK_MIRROR: options['apk-mirror'],
  },
})

const forward = (stream: ReadableStream<Uint8Array>, out: NodeJS.WriteStream) =>
  stream.pipeTo(new WritableStream({ write: chunk => void out.write(chunk) }))

await Promise.all([forward(setup.stdout, process.stdout), forward(setup.stderr, process.stderr)])
const end = await setup.ended
log(`setup.sh ended: ${JSON.stringify(end)}`)

if (end.type !== 'exit' || end.code !== 0) {
  await vm.stop()
  disk.close()
  process.exit(1)
}

void vm.spawn('/sbin/poweroff', [], { pty: false, user: 'root' }).catch(() => {})
const exit = await vm.exited
disk.close()
log(`kernel exited (${exit.kind}, code ${exit.code}) in ${((performance.now() - t0) / 1000).toFixed(1)} s`)
process.exit(exit.code === 0 && exit.kind === 'halt' ? 0 : 1)
