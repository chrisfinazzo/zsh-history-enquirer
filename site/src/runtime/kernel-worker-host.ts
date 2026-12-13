import type { PtyEnd } from 'unkernel/web'
import type { ImageSource } from './image-source'
import type { FromWorker, ToWorker } from './kernel-worker-protocol'

export interface ShellPty {
  readonly pid: number
  readonly pts: number
  readonly output: ReadableStream<Uint8Array>
  readonly ended: Promise<PtyEnd>
  write: (data: Uint8Array | string) => Promise<void>
  resize: (cols: number, rows: number) => void
}

export interface SpawnOptions {
  cols: number
  rows: number
  user: string
}

export interface LinuxVm {
  spawn: (file: undefined, args: undefined, options: SpawnOptions) => Promise<ShellPty>
}

export class KernelWorkerHost {
  readonly bootData: Promise<void>
  readonly #worker: Worker
  readonly #source: ImageSource
  readonly #onCrash?: (error: Error) => void
  readonly #spawning = new Map<number, { resolve: (pty: ShellPty) => void, reject: (error: Error) => void, ended: Promise<PtyEnd> }>()
  readonly #ending = new Map<number, (end: PtyEnd) => void>()
  readonly #writes = new Map<string, { resolve: () => void, reject: (error: Error) => void }>()
  readonly #streams = new Map<number, ReadableStreamDefaultController<Uint8Array>>()
  readonly #pulls = new Map<number, { controller: ReadableStreamDefaultController<Uint8Array>, done: () => void }>()
  #booted: { resolve: (cpus: number) => void, reject: (error: Error) => void } | undefined
  #nextPty = 0
  #nextWrite = 0
  #bootDataDone: (() => void) | undefined
  #bootDataFail: ((error: Error) => void) | undefined
  #failed = false
  #failure: Error | undefined

  constructor(source: ImageSource, onCrash?: (error: Error) => void) {
    this.#source = source
    this.#onCrash = onCrash
    this.bootData = new Promise((resolve, reject) => {
      this.#bootDataDone = resolve
      this.#bootDataFail = reject
    })
    this.#worker = new Worker(new URL('./kernel-worker.ts', import.meta.url), {
      type: 'module',
      name: 'zshireki-linux',
    })
    this.#worker.onmessage = ({ data }: MessageEvent<FromWorker>) => this.#receive(data)
    this.#worker.onerror = (event) => {
      event.preventDefault()
      this.#fail(new Error(`Linux kernel worker failed: ${event.message || 'unknown error'}`))
    }
    this.#worker.onmessageerror = () => {
      this.#fail(new Error('Linux kernel worker message deserialization failed.'))
    }
    this.#post({ type: 'images', manifest: source.manifest })
  }

  boot(kernel: WebAssembly.Module, memoryMiB: number, cpus: number): Promise<number> {
    if (this.#failed)
      return Promise.reject(this.#failure ?? new Error('Linux kernel worker terminated.'))
    return new Promise((resolve, reject) => {
      this.#booted = { resolve, reject }
      this.#post({ type: 'boot', kernel, memoryMiB, cpus })
    })
  }

  terminate(): void {
    if (this.#failed)
      return
    this.#failed = true
    this.#worker.terminate()
  }

  readonly vm: LinuxVm = {
    spawn: (_file, _args, { cols, rows, user }) => {
      if (this.#failed)
        return Promise.reject(this.#failure ?? new Error('Linux kernel worker terminated.'))
      return new Promise<ShellPty>((resolve, reject) => {
        const id = this.#nextPty++
        const ended = new Promise<PtyEnd>(end => this.#ending.set(id, end))
        this.#spawning.set(id, { resolve, reject, ended })
        this.#post({ type: 'spawn', id, cols, rows, user })
      })
    },
  }

  #receive(message: FromWorker): void {
    switch (message.type) {
      case 'load': {
        const { id, file, priority } = message
        this.#source.files.published(file, priority).then(
          (bytes) => {
            if (this.#failed)
              return
            const copy = bytes.slice()
            this.#post({ type: 'file', id, bytes: copy }, [copy.buffer])
          },
          (error) => {
            if (this.#failed)
              return
            this.#post({ type: 'file', id, error: String((error as Error)?.message ?? error) })
          },
        )
        break
      }
      case 'bootData':
        this.#bootDataDone?.()
        this.#bootDataDone = undefined
        this.#bootDataFail = undefined
        break
      case 'booted':
        this.#booted?.resolve(message.cpus)
        this.#booted = undefined
        break
      case 'bootFailed':
        this.#booted?.reject(new Error(message.message))
        this.#booted = undefined
        break
      case 'spawned': {
        const pending = this.#spawning.get(message.id)
        this.#spawning.delete(message.id)
        if (pending)
          pending.resolve(this.#pty(message.id, message.pid, message.pts, pending.ended))
        break
      }
      case 'spawnFailed': {
        const pending = this.#spawning.get(message.id)
        this.#spawning.delete(message.id)
        this.#ending.delete(message.id)
        pending?.reject(new Error(message.message))
        break
      }
      case 'written': {
        const key = `${message.id}:${message.seq}`
        const pending = this.#writes.get(key)
        this.#writes.delete(key)
        if (message.error)
          pending?.reject(new Error(message.error))
        else
          pending?.resolve()
        break
      }
      case 'output':
      case 'outputEnd': {
        const pulling = this.#pulls.get(message.id)
        this.#pulls.delete(message.id)
        if (message.type === 'output') {
          pulling?.controller.enqueue(message.chunk)
        }
        else {
          this.#streams.delete(message.id)
          pulling?.controller.close()
        }
        pulling?.done()
        break
      }
      case 'ended':
        this.#ending.get(message.id)?.(message.end)
        this.#ending.delete(message.id)
        break
    }
  }

  #pty(id: number, pid: number, pts: number, ended: Promise<PtyEnd>): ShellPty {
    const output = new ReadableStream<Uint8Array>({
      start: (controller) => {
        this.#streams.set(id, controller)
      },
      pull: (controller) => {
        if (this.#failed) {
          controller.error(this.#failure ?? new Error('Linux kernel worker terminated.'))
          return
        }
        return new Promise<void>((done) => {
          this.#pulls.set(id, { controller, done })
          this.#post({ type: 'pull', id })
        })
      },
      cancel: () => {
        this.#streams.delete(id)
        this.#pulls.delete(id)
        if (!this.#failed)
          this.#post({ type: 'cancel', id })
      },
    })
    return {
      pid,
      pts,
      output,
      ended,
      write: (data) => {
        if (this.#failed)
          return Promise.reject(this.#failure ?? new Error('Linux kernel worker terminated.'))
        return new Promise<void>((resolve, reject) => {
          const seq = this.#nextWrite++
          this.#writes.set(`${id}:${seq}`, { resolve, reject })
          this.#post({ type: 'write', id, seq, data })
        })
      },
      resize: (cols, rows) => {
        if (!this.#failed)
          this.#post({ type: 'resize', id, cols, rows })
      },
    }
  }

  #fail(error: Error): void {
    if (this.#failed)
      return
    this.#failed = true
    this.#failure = error
    this.#worker.terminate()
    this.#bootDataFail?.(error)
    this.#bootDataDone = undefined
    this.#bootDataFail = undefined

    const errored = new Set<ReadableStreamDefaultController<Uint8Array>>()
    for (const { controller, done } of this.#pulls.values()) {
      errored.add(controller)
      try {
        controller.error(error)
      }
      catch {}
      done()
    }
    this.#pulls.clear()
    for (const controller of this.#streams.values()) {
      if (errored.has(controller))
        continue
      try {
        controller.error(error)
      }
      catch {}
    }
    this.#streams.clear()

    this.#booted?.reject(error)
    this.#booted = undefined
    for (const { reject } of this.#spawning.values())
      reject(error)
    this.#spawning.clear()
    for (const { reject } of this.#writes.values())
      reject(error)
    this.#writes.clear()
    for (const ended of this.#ending.values())
      ended({ type: 'lost' })
    this.#ending.clear()
    this.#onCrash?.(error)
  }

  #post(message: ToWorker, transfer: Transferable[] = []): void {
    this.#worker.postMessage(message, transfer)
  }
}
