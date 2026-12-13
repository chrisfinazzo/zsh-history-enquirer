import { $ } from 'bun'
import { existsSync } from 'node:fs'

const HOMEBREW_NODE_CANDIDATES = [
  '/opt/homebrew/opt/node@26/bin/node',
  '/opt/homebrew/opt/node/bin/node',
  '/usr/local/opt/node@26/bin/node',
  '/usr/local/opt/node/bin/node',
]

async function supportsJspi(nodeBin: string): Promise<boolean> {
  const version = await $`${nodeBin} --version`.quiet().nothrow().text()
  const major = Number(/^v(\d+)/.exec(version.trim())?.[1] ?? 0)
  if (major < 24)
    return false
  const check = await $`${nodeBin} -e ${"process.exit(typeof WebAssembly.Suspending === 'function' ? 0 : 1)"}`
    .quiet()
    .nothrow()
  return check.exitCode === 0
}

/**
 * Resolves a Node >= 24 executable with WebAssembly JSPI support for driving unkernel VMs.
 * Priority: UNKERNEL_NODE env -> PATH `node` (if major >= 24) -> Homebrew Node -> npx fallback.
 */
export async function resolveNodeForUnkernel(): Promise<string[]> {
  const explicit = process.env.UNKERNEL_NODE?.trim()
  if (explicit) {
    if (await supportsJspi(explicit))
      return [explicit]
    throw new Error(`UNKERNEL_NODE=${explicit} does not provide Node >= 24 with WebAssembly JSPI`)
  }

  const pathNode = Bun.which('node')
  if (pathNode && await supportsJspi(pathNode))
    return [pathNode]

  for (const candidate of HOMEBREW_NODE_CANDIDATES) {
    if (existsSync(candidate) && await supportsJspi(candidate))
      return [candidate]
  }

  return ['npx', '-y', 'node@24']
}
