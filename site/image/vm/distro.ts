/**
 * Downloads unkernel's pinned Alpine aarch64 distro image (alpine.erofs) into --cache,
 * verifies its distro header and SHA-256, and prints JSON metadata to stdout.
 *
 * Requires Node >= 24.20 (WebAssembly JSPI).
 * Source: unkernel@0.3.0-261211-8c60aa6 dist/node.d.mts (fetchDistro, openDistroDisk).
 */
import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { parseArgs } from 'node:util'
import { fetchDistro, openDistroDisk } from 'unkernel/node'

const DISTRO = 'alpine'

const { values: options } = parseArgs({
  options: { cache: { type: 'string' } },
})
if (!options.cache)
  throw new Error('usage: distro.ts --cache <dir>')

const log = (message: string) => process.stderr.write(`[distro] ${message}\n`)
let reported = 0
const path = await fetchDistro(DISTRO, {
  cacheDir: options.cache,
  onProgress: ({ stage, loaded = 0, total = 0, url, cached }) => {
    if (stage === 'download' && (loaded === total || loaded - reported >= 1 << 20)) {
      reported = loaded
      log(`${url ?? ''} ${(loaded / 2 ** 20).toFixed(1)} / ${(total / 2 ** 20).toFixed(1)} MiB`)
    }
    if (stage === 'done')
      log(cached ? 'using cached alpine.erofs' : 'downloaded alpine.erofs')
  },
})

const disk = await openDistroDisk(path, { prefetch: false })
const { distro: name, image, size } = disk.info
disk.close()
if (name !== DISTRO || !image)
  throw new Error(`${path}: unexpected distro header ${JSON.stringify(name)} / ${JSON.stringify(image)}`)

const sha256 = createHash('sha256').update(await readFile(path)).digest('hex')
process.stdout.write(`${JSON.stringify({ path, size, sha256, name, image })}\n`)
