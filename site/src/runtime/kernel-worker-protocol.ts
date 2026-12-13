import type { PtyEnd } from 'unkernel/web'
import type { DiskManifest } from './disk'

/**
 * Typed protocol between main thread (`kernel-worker-host.ts`) and dedicated SMP kernel worker
 * (`kernel-worker.ts`). PTY output uses one-chunk-per-pull postMessage transfer so Safari
 * (which cannot transfer ReadableStreams across threads) works reliably with backpressure.
 */
export type ToWorker =
  | { type: 'images', manifest: DiskManifest }
  | { type: 'boot', kernel: WebAssembly.Module, memoryMiB: number, cpus: number }
  | { type: 'file', id: number, bytes?: Uint8Array<ArrayBuffer>, error?: string }
  | { type: 'spawn', id: number, cols: number, rows: number, user: string }
  | { type: 'write', id: number, seq: number, data: string | Uint8Array }
  | { type: 'resize', id: number, cols: number, rows: number }
  | { type: 'pull', id: number }
  | { type: 'cancel', id: number }

export type FromWorker =
  | { type: 'load', id: number, file: string, priority?: 'low' }
  | { type: 'bootData' }
  | { type: 'booted', cpus: number }
  | { type: 'bootFailed', message: string }
  | { type: 'spawned', id: number, pid: number, pts: number }
  | { type: 'output', id: number, chunk: Uint8Array<ArrayBuffer> }
  | { type: 'outputEnd', id: number }
  | { type: 'spawnFailed', id: number, message: string }
  | { type: 'written', id: number, seq: number, error?: string }
  | { type: 'ended', id: number, end: PtyEnd }
