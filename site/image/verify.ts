#!/usr/bin/env bun
/**
 * Runs offline headless verification against site/public/linux/manifest.json
 * using a Node >= 24 process with WebAssembly JSPI support.
 */
import { $ } from 'bun'
import { existsSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { resolveNodeForUnkernel } from './node'

const imageDir = import.meta.dir
const siteDir = resolve(imageDir, '..')
const manifestPath = join(siteDir, 'public/linux/manifest.json')

if (!existsSync(manifestPath))
  throw new Error(`Missing built image manifest at ${manifestPath}. Run 'pnpm run build:image' first.`)

const node = await resolveNodeForUnkernel()
console.log(`[verify] running offline VM verification via ${node.join(' ')}`)
const out = await $`${node} ${join(imageDir, 'vm/verify-vm.ts')} --manifest ${manifestPath}`.cwd(siteDir).text()
const report = JSON.parse(out.trim()) as {
  ok: boolean
  bootMs: number
  pluginsMs: number
  firstKeyMs: number
  ctrlRMs: number
}
console.log(
  `[verify] PASS — promptBoot=${report.bootMs}ms, deferredPlugins=${report.pluginsMs}ms, firstKeyEcho=${report.firstKeyMs}ms, ctrlROpen=${report.ctrlRMs}ms`,
)
