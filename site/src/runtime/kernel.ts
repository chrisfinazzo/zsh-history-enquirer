import type { SupportReport } from 'unkernel/web'
import type { ImageDisks } from './disk'
import type { ImageSource } from './image-source'
import type { LinuxVm } from './kernel-worker-host'
import kernelUrl from 'unkernel/unkernel.wasm?url'
import { checkSupport, createKernel, isMobile, loadKernelModule, webCpuBlocker } from 'unkernel/web'
import { openImageDisks } from './disk'
import { AHEAD_PRIORITY, fetchWithStallTimeout, resetDownloads, summarizeDownloads, trackDownload } from './downloads'
import { openImageSource } from './image-source'
import { KernelWorkerHost } from './kernel-worker-host'

export const KERNEL_DOWNLOAD = 'unkernel.wasm'
const GUEST_MEMORY_MIB = 512
const SMP_CPUS = 4
const SMP_CPUS_MOBILE = 2
const REST_AFTER_BOOT_MS = 4000

export class UnsupportedBrowserError extends Error {
  readonly problems: readonly string[]

  constructor(problems: readonly string[]) {
    super(
      problems.length
        ? `WebAssembly JSPI is unavailable in this browser: ${problems.join('; ')}`
        : 'WebAssembly JSPI is unavailable in this browser.',
    )
    this.name = 'UnsupportedBrowserError'
    this.problems = problems
  }
}

export interface BootStage {
  state: 'waiting' | 'active' | 'done' | 'failed'
  cpus?: number
  bytes?: number
}

export interface LinuxBootSnapshot {
  kernel: BootStage
  disk: BootStage
  boot: BootStage
  shell: BootStage
}

export interface LinuxMachine {
  vm: LinuxVm
  cpus: number
  notice?: string
}

interface Downloads {
  cpus: number
  smp: boolean
  kernel: Promise<WebAssembly.Module>
  source: Promise<ImageSource | undefined>
  disks: Promise<ImageDisks | KernelWorkerHost | undefined>
}

const bootState: LinuxBootSnapshot = {
  kernel: { state: 'waiting' },
  disk: { state: 'waiting' },
  boot: { state: 'waiting' },
  shell: { state: 'waiting' },
}

type BootListener = (snapshot: LinuxBootSnapshot) => void
const bootListeners = new Set<BootListener>()

function notifyBoot(): void {
  const snapshot: LinuxBootSnapshot = {
    kernel: { ...bootState.kernel },
    disk: { ...bootState.disk },
    boot: { ...bootState.boot },
    shell: { ...bootState.shell },
  }
  for (const listener of bootListeners)
    listener(snapshot)
}

export function setBootStage(name: keyof LinuxBootSnapshot, change: Partial<BootStage>): void {
  bootState[name] = { ...bootState[name], ...change }
  notifyBoot()
}

export function resetBootStages(): void {
  bootState.kernel = { state: 'waiting' }
  bootState.disk = { state: 'waiting' }
  bootState.boot = { state: 'waiting' }
  bootState.shell = { state: 'waiting' }
  notifyBoot()
}

export function subscribeBoot(listener: BootListener): () => void {
  bootListeners.add(listener)
  listener({
    kernel: { ...bootState.kernel },
    disk: { ...bootState.disk },
    boot: { ...bootState.boot },
    shell: { ...bootState.shell },
  })
  return () => bootListeners.delete(listener)
}

function guestCpus(): number {
  if (!globalThis.crossOriginIsolated || webCpuBlocker({ worker: true }) !== undefined)
    return 1
  return isMobile() ? SMP_CPUS_MOBILE : SMP_CPUS
}

function manifestUrl(): URL {
  return new URL('linux/manifest.json', new URL(import.meta.env.BASE_URL, location.href))
}

let supportCheck: Promise<SupportReport> | undefined
let downloads: Downloads | undefined
let booting: Promise<LinuxMachine> | undefined
let liveMachine: LinuxMachine | undefined
let restStarted = false

// Cache compiled WebAssembly.Module keyed by `smp` boolean so SMP-patched and single-CPU builds never collide.
const compiledKernelCache = new Map<boolean, Promise<WebAssembly.Module>>()

function getSupport(): Promise<SupportReport> {
  supportCheck ??= checkSupport()
  return supportCheck
}

function startDownloads(): void {
  if (downloads)
    return

  const cpus = guestCpus()
  const smp = cpus > 1
  const kernelProgress = trackDownload(KERNEL_DOWNLOAD, __KERNEL_WASM_BYTES__)
  setBootStage('kernel', { state: 'active' })
  setBootStage('disk', { state: 'active' })

  let kernelPromise = compiledKernelCache.get(smp)
  if (!kernelPromise) {
    const kernelResponse = fetchWithStallTimeout(new URL(kernelUrl, location.href), {
      priority: AHEAD_PRIORITY,
    }).then((response) => {
      if (!response.ok)
        throw new Error(`${response.url}: HTTP ${response.status}`)
      return response
    })
    kernelPromise = kernelResponse.then(response =>
      loadKernelModule(response, {
        smp,
        onProgress: ({ loaded, done }) => kernelProgress(loaded, done),
      }),
    )
    compiledKernelCache.set(smp, kernelPromise)
    kernelPromise.catch(() => compiledKernelCache.delete(smp))
  }
  else {
    kernelProgress(__KERNEL_WASM_BYTES__, true)
  }

  const source = openImageSource(manifestUrl())
  const activeDownloads: Downloads = {
    cpus,
    smp,
    kernel: kernelPromise,
    source,
    disks: source.then(
      images =>
        images && (smp
          ? new KernelWorkerHost(images, () => {
              if (downloads === activeDownloads)
                invalidateLinux()
            })
          : openImageDisks(images.manifest, images.files.load)),
    ),
  }
  downloads = activeDownloads

  activeDownloads.kernel.then(
    () => {
      if (downloads === activeDownloads)
        setBootStage('kernel', { state: 'done', bytes: __KERNEL_WASM_BYTES__ })
    },
    () => {
      kernelProgress(0, true)
      if (downloads === activeDownloads)
        setBootStage('kernel', { state: 'failed' })
    },
  )

  activeDownloads.disks
    .then(disks => disks?.bootData)
    .then(
      () => {
        if (downloads === activeDownloads)
          setBootStage('disk', { state: 'done', bytes: summarizeDownloads(name => name !== KERNEL_DOWNLOAD).loaded })
      },
      () => {
        if (downloads === activeDownloads)
          setBootStage('disk', { state: 'failed' })
      },
    )
}

/**
 * Prefetches kernel and boot bundles only after confirming WebAssembly JSPI support
 * so unsupported browsers (e.g. Safari < 27) issue zero image/kernel fetch requests.
 */
export function prefetchLinux(): Promise<void> {
  return getSupport().then((support) => {
    if (!support.ok)
      return
    startDownloads()
  })
}

export function downloadRestOfDisk(): void {
  if (restStarted || !downloads)
    return
  restStarted = true
  void downloads.source
    .then(images => images && whenIdle().then(images.downloadRest))
    .catch(() => {})
}

function whenIdle(): Promise<void> {
  return new Promise((resolve) => {
    if (typeof requestIdleCallback === 'function')
      requestIdleCallback(() => resolve(), { timeout: 1500 })
    else
      setTimeout(resolve, 150)
  })
}

export function isMachineAlive(machine: LinuxMachine | undefined): boolean {
  return Boolean(machine && liveMachine === machine && booting)
}

/**
 * Clears cached VM state and terminates any stale/crashed kernel worker so the next
 * `useLinux()` call boots a brand-new Worker. Retains `compiledKernelCache`.
 */
export function invalidateLinux(): void {
  booting = undefined
  liveMachine = undefined
  restStarted = false
  const staleDownloads = downloads
  downloads = undefined
  resetDownloads()
  if (staleDownloads) {
    void staleDownloads.disks
      .then((disks) => {
        if (disks instanceof KernelWorkerHost)
          disks.terminate()
      })
      .catch(() => {})
  }
}

export function useLinux(): Promise<LinuxMachine> {
  booting ??= bootLinux().catch((error) => {
    invalidateLinux()
    throw error
  })
  return booting
}

async function bootLinux(): Promise<LinuxMachine> {
  const support = await getSupport()
  if (!support.ok)
    throw new UnsupportedBrowserError(support.problems)

  startDownloads()
  const activeDownloads = downloads!
  const [kernel, source, disks] = await Promise.all([
    activeDownloads.kernel,
    activeDownloads.source,
    activeDownloads.disks,
  ])
  if (downloads !== activeDownloads)
    throw new Error('Linux kernel boot was interrupted; please try again.')

  setBootStage('boot', { state: 'active' })

  let vm: LinuxVm
  let actualCpus = 1
  try {
    if (disks instanceof KernelWorkerHost) {
      actualCpus = await disks.boot(kernel, GUEST_MEMORY_MIB, activeDownloads.cpus)
      vm = disks.vm
    }
    else {
      vm = await createKernel({
        kernel,
        distro: disks?.distro,
        disks: disks ? [disks.disk] : [],
        memoryMiB: GUEST_MEMORY_MIB,
      })
      actualCpus = 1
    }
    setBootStage('boot', { state: 'done', cpus: actualCpus })
  }
  catch (error) {
    setBootStage('boot', { state: 'failed' })
    throw error
  }

  setTimeout(downloadRestOfDisk, REST_AFTER_BOOT_MS)

  let machine: LinuxMachine
  if (!source) {
    machine = {
      vm,
      cpus: actualCpus,
      notice: `Offline image not found at ${manifestUrl().pathname}. Run 'task site:image' to build the Alpine + zshireki disk.`,
    }
  }
  else if (source.manifest.unkernel !== __UNKERNEL_VERSION__) {
    machine = {
      vm,
      cpus: actualCpus,
      notice: `Image built with unkernel ${source.manifest.unkernel}, page expects ${__UNKERNEL_VERSION__}. Rebuild with 'task site:image'.`,
    }
  }
  else {
    machine = { vm, cpus: actualCpus }
  }

  if (downloads === activeDownloads)
    liveMachine = machine
  return machine
}
