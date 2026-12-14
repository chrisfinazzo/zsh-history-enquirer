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
  const match = /^v(\d+)\.(\d+)/.exec(version.trim())
  const major = Number(match?.[1] ?? 0)
  const minor = Number(match?.[2] ?? 0)
  // unkernel@0.3.0-261211-8c60aa6 declares engines.node >=24.20.
  if (major < 24 || (major === 24 && minor < 20))
    return false
  const check = await $`${nodeBin} -e ${"process.exit(typeof WebAssembly.Suspending === 'function' ? 0 : 1)"}`
    .quiet()
    .nothrow()
  return check.exitCode === 0
}

/**
 * Resolves a Node >= 24.20 executable with WebAssembly JSPI support for driving unkernel VMs.
 * Priority: UNKERNEL_NODE env -> PATH `node` (if >= 24.20) -> Homebrew Node -> npx fallback.
 */
export async function resolveNodeForUnkernel(): Promise<string[]> {
  const explicit = process.env.UNKERNEL_NODE?.trim()
  if (explicit) {
    if (await supportsJspi(explicit))
      return [explicit]
    throw new Error(`UNKERNEL_NODE=${explicit} does not provide Node >= 24.20 with WebAssembly JSPI`)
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
