#!/usr/bin/env bun
/**
 * Builds the offline Alpine aarch64 + Zsh + Jovial + FSH + zshireki guest image for unkernel.
 *
 * Usage:
 *   bun image/build.ts [--force] [--timeout-min 5]
 *   ZSHIREKI_BIN=../bin/zshireki-linux-arm64 bun image/build.ts
 *   ALPINE_MIRROR=https://mirrors.aliyun.com bun image/build.ts
 */
import type { DiskManifest, PackedImage } from './pack'
import { $, Glob } from 'bun'
import { existsSync } from 'node:fs'
import { copyFile, cp, mkdir, readFile, rm } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { dirname, join, relative, resolve } from 'node:path'
import { parseArgs } from 'node:util'
import { resolveNodeForUnkernel } from './node'
import { MANIFEST_FORMAT, packImage, writeBootBundle, writeManifest } from './pack'

interface PluginSource {
  name: string
  repository: string
  revision: string
  sha256: string
  keepFiles?: string[]
  stripPaths?: string[]
}

interface SourcesLock {
  plugins: PluginSource[]
}

$.env({ ...process.env, FORCE_COLOR: '1' })

const { values: options } = parseArgs({
  args: Bun.argv.slice(2),
  options: {
    'force': { type: 'boolean', default: false },
    'timeout-min': { type: 'string', default: '5' },
  },
})

const ALPINE_INDEX = 'alpine/v3.24/main/aarch64/APKINDEX.tar.gz'
const ALPINE_MIRRORS = [
  'https://dl-cdn.alpinelinux.org',
  'https://mirrors.aliyun.com',
  'https://mirrors.tuna.tsinghua.edu.cn',
  'https://mirrors.ustc.edu.cn',
  'https://mirror.sjtu.edu.cn',
]

const imageDir = import.meta.dir
const siteDir = resolve(imageDir, '..')
const outDir = join(siteDir, 'public/linux')
const cacheDir = join(siteDir, '.cache/image')
const sourceCacheDir = join(siteDir, '.cache/sources')
const stageBinDir = join(cacheDir, 'bin')
const diskPath = join(cacheDir, 'kwdata.img')
const distroCacheDir = join(siteDir, '.cache/unkernel')
const zshirekiBin = resolve(siteDir, process.env.ZSHIREKI_BIN || '../bin/zshireki-linux-arm64')

const log = (message: string) => console.log(`[image] ${message}`)

const timeoutMs = Number(options['timeout-min']) * 60_000
const deadline = setTimeout(() => {
  console.error(`[image] exceeded ${options['timeout-min']} min timeout; aborting.`)
  Bun.spawnSync(['pkill', '-f', join(imageDir, 'vm/')])
  process.exit(1)
}, timeoutMs)
deadline.unref()

// Validate linux/arm64 static binary before booting any VM.
if (!existsSync(zshirekiBin))
  throw new Error(`Missing linux/arm64 zshireki binary at ${zshirekiBin}. Run 'task build:linux ARCH=arm64' first.`)

const binHeader = new Uint8Array(await Bun.file(zshirekiBin).slice(0, 20).arrayBuffer())
const isElf = binHeader[0] === 0x7F && binHeader[1] === 0x45 && binHeader[2] === 0x4C && binHeader[3] === 0x46
const eMachine = binHeader[18] | (binHeader[19] << 8)
if (!isElf || eMachine !== 183) {
  throw new Error(
    `Expected ELF aarch64 binary (e_machine=183) at ${zshirekiBin}, got isElf=${isElf} e_machine=${eMachine}`,
  )
}

const require = createRequire(import.meta.url)
const unkernelPkgPath = require.resolve('unkernel/package.json')
const unkernelDir = dirname(unkernelPkgPath)
const unkernelVersion: string = JSON.parse(await readFile(unkernelPkgPath, 'utf8')).version
const sourcesLock: SourcesLock = JSON.parse(await readFile(join(imageDir, 'sources.json'), 'utf8'))
const inputHash = await hashInputs()

await mkdir(outDir, { recursive: true })
await copyUnkernelLicenses()

const previous = await Bun.file(join(outDir, 'manifest.json')).json().catch(() => undefined) as DiskManifest | undefined
if (!options.force && previous?.format === MANIFEST_FORMAT && previous.inputHash === inputHash) {
  if (!previous.bootBundle || !previous.distro.bootBundle)
    await traceBoot(previous, await resolveNodeForUnkernel())
  log(`up to date (inputs ${inputHash.slice(0, 12)}): ${relative(process.cwd(), outDir)}/manifest.json`)
  process.exit(0)
}

log(`building for unkernel ${unkernelVersion}, inputs ${inputHash.slice(0, 12)}`)
await mkdir(cacheDir, { recursive: true })
await mkdir(sourceCacheDir, { recursive: true })
await rm(stageBinDir, { recursive: true, force: true })
await mkdir(stageBinDir, { recursive: true })
await copyFile(zshirekiBin, join(stageBinDir, 'zshireki'))
await writeMetafiedHistory(
  join(imageDir, 'guest/rootfs/root/.zsh_history'),
  join(stageBinDir, '.zsh_history'),
)
await stageZshPlugins(sourcesLock.plugins, join(stageBinDir, 'plugins'))

const started = performance.now()
const node = await resolveNodeForUnkernel()
log(`VM driver: ${node.join(' ')}`)

const distro = JSON.parse(
  await $`${node} ${join(imageDir, 'vm/distro.ts')} --cache ${distroCacheDir}`.cwd(siteDir).text(),
) as { path: string, size: number, sha256: string, name: string, image: string }
log(`distro ${distro.image} (${mib(distro.size)})`)

const mirror = process.env.ALPINE_MIRROR || await fastestMirror()
log(`Alpine mirror: ${mirror}`)

await $`${node} ${join(imageDir, 'vm/provision.ts')} --disk ${diskPath} --distro ${distro.path} --guest ${join(imageDir, 'guest')} --bin-dir ${stageBinDir} --input-hash ${inputHash} --apk-mirror ${mirror}`
  .cwd(siteDir)
const provisioned = performance.now()

const manifest: DiskManifest = {
  format: MANIFEST_FORMAT,
  label: 'kwdata',
  unkernel: unkernelVersion,
  inputHash,
  ...await packImage(diskPath, outDir, 'chunks'),
  distro: {
    name: distro.name,
    image: distro.image,
    sha256: distro.sha256,
    ...await packImage(distro.path, outDir, 'distro/chunks'),
  },
}
await writeManifest(outDir, manifest)
const packed = performance.now()

await traceBoot(manifest, node)
await copyUnkernelLicenses()

log(
  `done: provisioned in ${seconds(provisioned - started)}, packed in ${seconds(packed - provisioned)}, traced in ${seconds(performance.now() - packed)}`,
)
log(`data disk ${mib(manifest.size)}: ${sizes(manifest)}`)
log(`distro    ${mib(manifest.distro.size)}: ${sizes(manifest.distro)}`)

async function stageZshPlugins(plugins: PluginSource[], pluginsDir: string): Promise<void> {
  await mkdir(pluginsDir, { recursive: true })
  const scratchDir = join(cacheDir, 'plugin-extract')
  await rm(scratchDir, { recursive: true, force: true })

  for (const plugin of plugins) {
    const archivePath = join(sourceCacheDir, `${plugin.name}-${plugin.revision.slice(0, 12)}.tgz`)
    let archiveBytes = await readFile(archivePath).catch(() => undefined)
    if (!archiveBytes || sha256(archiveBytes) !== plugin.sha256) {
      log(`downloading ${plugin.repository}@${plugin.revision.slice(0, 12)}`)
      const url = `https://codeload.github.com/${plugin.repository}/tar.gz/${plugin.revision}`
      const res = await fetch(url, { signal: AbortSignal.timeout(60_000) })
      if (!res.ok)
        throw new Error(`Failed to fetch ${url}: HTTP ${res.status}`)
      archiveBytes = Buffer.from(await res.arrayBuffer())
      if (sha256(archiveBytes) !== plugin.sha256)
        throw new Error(`SHA-256 mismatch for ${plugin.repository}@${plugin.revision}`)
      await Bun.write(archivePath, archiveBytes)
    }

    const extractDir = join(scratchDir, plugin.name)
    const targetDir = join(pluginsDir, plugin.name)
    await mkdir(extractDir, { recursive: true })
    await mkdir(targetDir, { recursive: true })
    await $`tar -xzf ${archivePath} --strip-components=1 -C ${extractDir}`.quiet()

    if (plugin.keepFiles?.length) {
      for (const file of plugin.keepFiles)
        await cp(join(extractDir, file), join(targetDir, file), { recursive: true })
    }
    else {
      await cp(extractDir, targetDir, { recursive: true })
      for (const strip of plugin.stripPaths ?? [])
        await rm(join(targetDir, strip), { recursive: true, force: true })
    }
    log(`staged plugin ${plugin.name} (${plugin.repository}@${plugin.revision.slice(0, 7)})`)
  }
  await rm(scratchDir, { recursive: true, force: true })
}

async function traceBoot(published: DiskManifest, nodeCmd: string[]): Promise<void> {
  const manifestPath = join(outDir, 'manifest.json')
  const output = await $`${nodeCmd} ${join(imageDir, 'vm/trace-boot.ts')} --manifest ${manifestPath}`
    .cwd(siteDir)
    .text()
  interface Trace { boot: number[], reads: Array<[number, number]> }
  const traced = JSON.parse(output) as { data: Trace, distro: Trace }
  for (const [name, image, trace, dir] of [
    ['data disk', published, traced.data, 'boot'],
    ['distro image', published.distro, traced.distro, 'distro/boot'],
  ] as const) {
    image.boot = trace.boot
    image.bootBundle = await writeBootBundle(outDir, image, trace.reads, dir)
    const bundleBytes = Bun.file(join(outDir, image.bootBundle.file)).size
    log(`boot bundle (${name}): ${trace.boot.length} touched chunks -> ${mib(bundleBytes)} gzip`)
  }
  await writeManifest(outDir, published)
}

async function copyUnkernelLicenses(): Promise<void> {
  for (const file of ['LICENSE', 'LICENSE-MIT', 'THIRD-PARTY.md', 'NOTICE.txt']) {
    const src = join(unkernelDir, file)
    if (existsSync(src))
      await copyFile(src, join(outDir, file))
  }
}

async function fastestMirror(): Promise<string> {
  const timed = await Promise.all(
    ALPINE_MIRRORS.map(async (mirror) => {
      const t0 = performance.now()
      try {
        const res = await fetch(`${mirror}/${ALPINE_INDEX}`, { signal: AbortSignal.timeout(10_000) })
        await res.arrayBuffer()
        return { mirror, ms: res.ok ? performance.now() - t0 : Infinity }
      }
      catch {
        return { mirror, ms: Infinity }
      }
    }),
  )
  timed.sort((a, b) => a.ms - b.ms)
  if (!Number.isFinite(timed[0].ms))
    return ALPINE_MIRRORS[0]
  log(
    `mirror probe: ${timed
      .map(({ mirror, ms }) => `${new URL(mirror).host} ${Number.isFinite(ms) ? `${(ms / 1000).toFixed(2)}s` : 'fail'}`)
      .join(', ')}`,
  )
  return timed[0].mirror
}

async function hashInputs(): Promise<string> {
  const hasher = new Bun.CryptoHasher('sha256')
  hasher.update(`unkernel@${unkernelVersion}\n`)
  hasher.update('zshireki-bin\n')
  hasher.update(new Uint8Array(await Bun.file(zshirekiBin).arrayBuffer()))
  const files = [...new Glob('**/*').scanSync({ cwd: imageDir, dot: true })].sort()
  for (const file of files) {
    hasher.update(`${file}\n`)
    hasher.update(new Uint8Array(await Bun.file(join(imageDir, file)).arrayBuffer()))
  }
  return hasher.digest('hex')
}

function sha256(bytes: Uint8Array): string {
  return new Bun.CryptoHasher('sha256').update(bytes).digest('hex')
}

function sizes({ stats }: PackedImage): string {
  return `${stats.nonZeroChunks} non-zero chunks (${mib(stats.rawBytes)} raw), ${stats.uniqueChunks} unique, ${mib(stats.compressedBytes)} gzip`
}

function mib(bytes: number): string {
  return `${(bytes / 2 ** 20).toFixed(2)} MiB`
}

function seconds(ms: number): string {
  return `${(ms / 1000).toFixed(1)}s`
}

/**
 * Encodes UTF-8 bytes in Zsh's Metafication range (0x83..0x9e) as [0x83, byte ^ 0x20],
 * matching Zsh Src/utils.c so both Zsh and zshireki decode CJK entries byte-identically.
 */
async function writeMetafiedHistory(srcPath: string, dstPath: string): Promise<void> {
  const raw = new Uint8Array(await Bun.file(srcPath).arrayBuffer())
  const encoded: number[] = []
  for (const byte of raw) {
    if (byte >= 0x83 && byte <= 0x9E)
      encoded.push(0x83, byte ^ 0x20)
    else
      encoded.push(byte)
  }
  await Bun.write(dstPath, new Uint8Array(encoded))
}
