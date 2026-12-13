import type { DiskManifest, FileFetcher } from './disk'
import { BACKGROUND_CONCURRENCY, imageChunkFiles, ImageFiles, MANIFEST_FORMAT } from './disk'
import { AHEAD_PRIORITY, fetchWithStallTimeout, readCounted } from './downloads'

export interface ImageSource {
  manifest: DiskManifest
  files: ImageFiles
  bootFiles: Promise<void>
  downloadRest: () => Promise<void>
}

export async function openImageSource(manifestUrl: URL): Promise<ImageSource | undefined> {
  const response = await fetchWithStallTimeout(manifestUrl, { priority: AHEAD_PRIORITY })
  if (response.status === 404)
    return undefined
  if (!response.ok)
    throw new Error(`${manifestUrl}: HTTP ${response.status}`)
  if (!response.headers.get('content-type')?.includes('json'))
    return undefined

  const manifest = await response.json() as DiskManifest
  if (manifest.format !== MANIFEST_FORMAT) {
    throw new Error(
      `${manifestUrl}: unknown disk format ${JSON.stringify(manifest.format)}, expected ${MANIFEST_FORMAT}`,
    )
  }

  const files = new ImageFiles(createFileFetcher(manifestUrl))
  const bundles = [manifest.bootBundle, manifest.distro.bootBundle].flatMap(b => (b ? [b.file] : []))
  const bootFiles = Promise.all(bundles.map(file => files.published(file, 'low'))).then(() => {}, () => {})
  const chunks = imageChunkFiles(manifest)
  return {
    manifest,
    files,
    bootFiles,
    downloadRest: () => files.downloadAll(chunks, BACKGROUND_CONCURRENCY),
  }
}

function createFileFetcher(manifestUrl: URL): FileFetcher {
  return async (file, reason) => {
    const url = new URL(file, manifestUrl)
    const response = await fetchWithStallTimeout(url, reason === 'need' ? {} : { priority: AHEAD_PRIORITY })
    if (!response.ok)
      throw new Error(`disk chunk ${url}: HTTP ${response.status}`)
    return reason === 'background' ? new Uint8Array(await response.arrayBuffer()) : readCounted(response, file)
  }
}
