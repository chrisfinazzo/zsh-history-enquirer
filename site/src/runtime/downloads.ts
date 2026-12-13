/**
 * Streaming download progress tracker and 60-second continuous-stall timeout guard.
 * Slow networks that keep making forward progress are never killed by a fixed total timeout;
 * requests only abort when zero bytes arrive for STALL_TIMEOUT_MS continuously.
 */
export const STALL_TIMEOUT_MS = 60_000

export const AHEAD_PRIORITY: RequestPriority = import.meta.env?.PROD ? 'low' : 'auto'

export interface DownloadEntry {
  loaded: number
  total: number
  done: boolean
}

export interface DownloadSummary {
  files: number
  filesDone: number
  loaded: number
  total: number
  active: boolean
}

type Listener = (summary: DownloadSummary) => void

const entries = new Map<string, DownloadEntry>()
const listeners = new Set<Listener>()

function emit(): void {
  const summary = summarizeDownloads()
  for (const listener of listeners)
    listener(summary)
}

export function subscribeDownloads(listener: Listener): () => void {
  listeners.add(listener)
  listener(summarizeDownloads())
  return () => listeners.delete(listener)
}

export function resetDownloads(): void {
  entries.clear()
  emit()
}

export function trackDownload(name: string, total = 0): (loaded: number, done?: boolean) => void {
  if (![...entries.values()].some(item => !item.done))
    entries.clear()
  entries.set(name, { loaded: 0, total, done: false })
  emit()
  return (loaded, done = false) => {
    entries.set(name, { loaded, total: Math.max(total, done ? loaded : 0), done })
    emit()
  }
}

export function summarizeDownloads(include: (name: string) => boolean = () => true): DownloadSummary {
  const all = [...entries].filter(([name]) => include(name)).map(([, item]) => item)
  return {
    files: all.length,
    filesDone: all.filter(item => item.done).length,
    loaded: all.reduce((sum, item) => sum + item.loaded, 0),
    total: all.reduce((sum, item) => sum + Math.max(item.total, item.loaded), 0),
    active: all.some(item => !item.done),
  }
}

/**
 * Fetches a resource whose body stream aborts only if no bytes arrive for `stallMs` continuously.
 * Preserves streaming so WebAssembly.compileStreaming / loadKernelModule can compile on the fly.
 */
export async function fetchWithStallTimeout(
  url: URL | string,
  init: RequestInit = {},
  stallMs = STALL_TIMEOUT_MS,
): Promise<Response> {
  const controller = new AbortController()
  const upstreamSignal = init.signal
  const onUpstreamAbort = () => controller.abort(upstreamSignal?.reason)
  upstreamSignal?.addEventListener('abort', onUpstreamAbort, { once: true })

  let timer: ReturnType<typeof setTimeout> | undefined
  const resetStall = () => {
    clearTimeout(timer)
    timer = setTimeout(() => {
      controller.abort(new Error(`Download stalled for ${Math.round(stallMs / 1000)}s with no new bytes: ${url}`))
    }, stallMs)
  }
  const clearStall = () => {
    clearTimeout(timer)
    upstreamSignal?.removeEventListener('abort', onUpstreamAbort)
  }

  resetStall()
  let response: Response
  try {
    response = await fetch(url, { ...init, signal: controller.signal })
  }
  catch (error) {
    clearStall()
    throw error
  }

  if (!response.body) {
    clearStall()
    return response
  }

  const reader = response.body.getReader()
  const guarded = new ReadableStream<Uint8Array>({
    async pull(streamController) {
      resetStall()
      try {
        const { done, value } = await reader.read()
        if (done) {
          clearStall()
          streamController.close()
          return
        }
        resetStall()
        streamController.enqueue(value)
      }
      catch (error) {
        clearStall()
        streamController.error(error)
      }
    },
    async cancel(reason) {
      clearStall()
      await reader.cancel(reason).catch(() => {})
    },
  })

  return new Response(guarded, {
    status: response.status,
    statusText: response.statusText,
    headers: response.headers,
  })
}

export async function readCounted(response: Response, name: string): Promise<Uint8Array<ArrayBuffer>> {
  const update = trackDownload(name, Number(response.headers.get('content-length')) || 0)
  if (!response.body) {
    const bytes = new Uint8Array(await response.arrayBuffer())
    update(bytes.length, true)
    return bytes
  }
  const parts: Uint8Array[] = []
  let loaded = 0
  const reader = response.body.getReader()
  try {
    for (let next = await reader.read(); !next.done; next = await reader.read()) {
      parts.push(next.value)
      loaded += next.value.length
      update(loaded)
    }
  }
  finally {
    update(loaded, true)
  }
  const bytes = new Uint8Array(loaded)
  let offset = 0
  for (const part of parts) {
    bytes.set(part, offset)
    offset += part.length
  }
  return bytes
}
