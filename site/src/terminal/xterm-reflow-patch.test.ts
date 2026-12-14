import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { describe, expect, it } from 'bun:test'
import { patchXtermReflowSource } from './xterm-reflow-patch.ts'

const require = createRequire(import.meta.url)

describe('patchXtermReflowSource', () => {
  it('patches the installed @xterm/xterm@6.0.0 lib/xterm.mjs cleanly', () => {
    const xtermPath = require.resolve('@xterm/xterm/lib/xterm.mjs')
    const original = readFileSync(xtermPath, 'utf8')
    const patched = patchXtermReflowSource(original)

    expect(patched).not.toBe(original)
    expect(patched).toContain('zAddedAboveCur')
    expect(patched).toContain('zNewYbase>zNewCur')
    expect(patched).toContain('zAboveCur=0,zAboveSaved=0')
  })

  it('throws loudly if upstream @xterm/xterm reflow block changes', () => {
    expect(() => patchXtermReflowSource('export class Terminal {}')).toThrow(/xterm-reflow-patch/)
  })
})
