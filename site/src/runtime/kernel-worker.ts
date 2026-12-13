/// <reference lib="webworker" />
import type { KernelInstance, Pty } from 'unkernel/web'
import type { FromWorker, ToWorker } from './kernel-worker-protocol'
import { createKernel } from 'unkernel/web'
import { decodeChunk, openImageDisks } from './disk'

/**
 * Dedicated Web Worker running unkernel 0.2.0 with 4-CPU SMP (2 CPUs on mobile)
 * and custom chunked + boot-bundled Alpine/kwdata disks.
 * Source: unkernel@0.2.0-261124-c08e977 dist/web.d.mts.
 */
const scope = self as unknown as DedicatedWorkerGlobalScope

function post(message: FromWorker, transfer: Transferable[] = []): void {
  scope.postMessage(message, transfer)
}

let disks: ReturnType<typeof openImageDisks> | undefined
let machine: Promise<KernelInstance> | undefined
const ptys = new Map<number, Pty>()
const outputs = new Map<number, ReadableStreamDefaultReader<Uint8Array>>()
const loads = new Map<number, { resolve: (bytes: Uint8Array<ArrayBuffer>) => void, reject: (error: Error) => void }>()
let nextLoad = 0

async function load(file: string, priority?: 'low'): Promise<Uint8Array> {
  const id = nextLoad++
  const published = await new Promise<Uint8Array<ArrayBuffer>>((resolve, reject) => {
    loads.set(id, { resolve, reject })
    post({ type: 'load', id, file, priority })
  })
  return decodeChunk(published)
}

async function spawn(id: number, cols: number, rows: number, user: string): Promise<void> {
  try {
    const pty = await (await machine!).spawn(undefined, undefined, { cols, rows, user })
    ptys.set(id, pty)
    outputs.set(id, pty.output.getReader())
    void pty.ended.then((end) => {
      ptys.delete(id)
      post({ type: 'ended', id, end })
    })
    post({ type: 'spawned', id, pid: pty.pid, pts: pty.pts })
  }
  catch (error) {
    post({ type: 'spawnFailed', id, message: String((error as Error)?.message ?? error) })
  }
}

async function pull(id: number): Promise<void> {
  const reader = outputs.get(id)
  const next = await reader?.read().catch(() => undefined)
  if (!next || next.done) {
    outputs.delete(id)
    post({ type: 'outputEnd', id })
    return
  }
  const chunk = next.value.slice()
  post({ type: 'output', id, chunk }, [chunk.buffer])
}

scope.onmessage = ({ data: message }: MessageEvent<ToWorker>) => {
  switch (message.type) {
    case 'images':
      disks = openImageDisks(message.manifest, load)
      void disks.bootData.then(() => post({ type: 'bootData' }))
      break
    case 'boot':
      machine = createKernel({
        kernel: message.kernel,
        distro: disks!.distro,
        disks: [disks!.disk],
        memoryMiB: message.memoryMiB,
        cpus: message.cpus,
      })
      machine.then(
        vm => post({ type: 'booted', cpus: vm.stats().cpus }),
        error => post({ type: 'bootFailed', message: String((error as Error)?.message ?? error) }),
      )
      break
    case 'file': {
      const pending = loads.get(message.id)
      loads.delete(message.id)
      if (message.bytes)
        pending?.resolve(message.bytes)
      else
        pending?.reject(new Error(message.error ?? 'missing chunk bytes'))
      break
    }
    case 'spawn':
      void spawn(message.id, message.cols, message.rows, message.user)
      break
    case 'write': {
      const { id, seq } = message
      const pty = ptys.get(id)
      if (!pty) {
        post({ type: 'written', id, seq, error: 'pty has ended' })
        break
      }
      pty.write(message.data).then(
        () => post({ type: 'written', id, seq }),
        error => post({ type: 'written', id, seq, error: String((error as Error)?.message ?? error) }),
      )
      break
    }
    case 'resize':
      ptys.get(message.id)?.resize(message.cols, message.rows)
      break
    case 'pull':
      void pull(message.id)
      break
    case 'cancel':
      void outputs.get(message.id)?.cancel().catch(() => {})
      outputs.delete(message.id)
      break
  }
}
