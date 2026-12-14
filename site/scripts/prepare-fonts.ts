#!/usr/bin/env bun
/**
 * Downloads, SHA-256 verifies, caches, and unpacks self-hosted web fonts into site/public/fonts/.
 * - Hack Nerd Font Mono (Regular/Bold/Italic/BoldItalic) for pixel-exact Jovial box drawing
 * - Plus Jakarta Sans Variable (latin woff2) for crisp editorial typography
 *
 * Usage:
 *   bun scripts/prepare-fonts.ts
 */
import { $ } from 'bun'
import { createHash } from 'node:crypto'
import { existsSync } from 'node:fs'
import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises'
import { join, resolve } from 'node:path'

interface FontSources {
  hackNerdFontMono: {
    version: string
    url: string
    sha256: string
    files: string[]
  }
  plusJakartaSans: {
    version: string
    woff2Url: string
    woff2Sha256: string
    woff2File: string
    licenseUrl: string
    licenseSha256: string
    licenseFile: string
  }
}

const site = resolve(import.meta.dir, '..')
const sources = JSON.parse(await readFile(join(site, 'fonts/sources.json'), 'utf8')) as FontSources
const cache = join(site, '.cache/fonts')
const output = join(site, 'public/fonts')
const sha256 = (bytes: Uint8Array) => createHash('sha256').update(bytes).digest('hex')

async function ensureVerifiedFile(url: string, cachePath: string, expectedSha256: string, label: string): Promise<Uint8Array> {
  let bytes = await readFile(cachePath).catch(() => undefined)
  if (!bytes || sha256(bytes) !== expectedSha256) {
    console.log(`[fonts] downloading ${label}`)
    const response = await fetch(url, { signal: AbortSignal.timeout(60_000) })
    if (!response.ok)
      throw new Error(`Could not download ${label}: HTTP ${response.status}`)
    bytes = Buffer.from(await response.arrayBuffer())
    if (sha256(bytes) !== expectedSha256)
      throw new Error(`${label} checksum mismatch (got ${sha256(bytes)}, expected ${expectedSha256})`)
    await writeFile(cachePath, bytes)
  }
  return bytes
}

await mkdir(cache, { recursive: true })
await mkdir(output, { recursive: true })

// 1. Hack Nerd Font Mono
const hack = sources.hackNerdFontMono
const hackArchive = join(cache, `Hack-v${hack.version}.tar.xz`)
await ensureVerifiedFile(hack.url, hackArchive, hack.sha256, `Hack Nerd Font Mono ${hack.version}`)
const hackMissing = hack.files.some(file => !existsSync(join(output, file)))
if (hackMissing)
  await $`tar -xJf ${hackArchive} -C ${output} ${hack.files}`.quiet()

// 2. Plus Jakarta Sans Variable
const pjs = sources.plusJakartaSans
const pjsCacheWoff2 = join(cache, `plus-jakarta-sans-v${pjs.version}.woff2`)
const pjsCacheLicense = join(cache, `plus-jakarta-sans-v${pjs.version}-LICENSE`)
await ensureVerifiedFile(pjs.woff2Url, pjsCacheWoff2, pjs.woff2Sha256, `Plus Jakarta Sans ${pjs.version}`)
await ensureVerifiedFile(pjs.licenseUrl, pjsCacheLicense, pjs.licenseSha256, `Plus Jakarta Sans license`)
await copyFile(pjsCacheWoff2, join(output, pjs.woff2File))
await copyFile(pjsCacheLicense, join(output, pjs.licenseFile))

await writeFile(
  join(output, 'NOTICE.txt'),
  [
    `Self-hosted fonts for zshireki interactive site`,
    ``,
    `1. Hack Nerd Font Mono ${hack.version}`,
    `   Source: ${hack.url}`,
    `   Archive SHA-256: ${hack.sha256}`,
    `   License: ./LICENSE.md`,
    ``,
    `2. Plus Jakarta Sans Variable ${pjs.version}`,
    `   Source: ${pjs.woff2Url}`,
    `   SHA-256: ${pjs.woff2Sha256}`,
    `   License: ./${pjs.licenseFile}`,
    ``,
  ].join('\n'),
)

console.log(`[fonts] ready: Hack Nerd Font Mono ${hack.version} + Plus Jakarta Sans ${pjs.version}`)
