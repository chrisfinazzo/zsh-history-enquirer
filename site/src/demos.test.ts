import { describe, expect, test } from 'bun:test'
import {
  HISTORY_TOOLS,
  isBuiltinSearchOpen,
  isCleanPrompt,
  isFzfOpen,
  isToolSearchOpen,
  isZshirekiOpen,
  PRESET_DEMOS,
} from './demos'

describe('PRESET_DEMOS', () => {
  test('exposes five presets with intuitive human-readable labels in numbered order', () => {
    expect(PRESET_DEMOS.map(d => [d.index, d.id, d.label])).toEqual([
      ['01', 'inline', 'Ctrl+R (trigger search)'],
      ['02', 'multiword', 'Multi word match'],
      ['03', 'long-wrap', 'Long command wrap (250+ char)'],
      ['04', 'multiline-scroll', 'Multi line command expand'],
      ['05', 'multiline-esc', 'Lossless Cancel'],
    ])
  })

  test('every preset has concise non-empty metadata and runnable handler', () => {
    expect(PRESET_DEMOS).toHaveLength(5)
    for (const demo of PRESET_DEMOS) {
      expect(demo.label.length).toBeGreaterThan(0)
      expect(demo.detail.length).toBeGreaterThan(0)
      expect(typeof demo.run).toBe('function')
    }
  })
})

describe('HISTORY_TOOLS', () => {
  test('exposes zshireki, fzf, and zsh built-in in radio order with distinct switch sequences', () => {
    expect(HISTORY_TOOLS.map(t => [t.id, t.label])).toEqual([
      ['zshireki', 'zshireki'],
      ['fzf', 'fzf'],
      ['builtin', 'zsh built-in'],
    ])
    const seqs = new Set(HISTORY_TOOLS.map(t => t.switchSeq))
    expect(seqs.size).toBe(3)
  })
})

describe('screen state detectors', () => {
  test('recognizes clean Jovial prompts with empty input', () => {
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace on (main)\n╰─(๑˃̵ᴗ˂̵)و')).toBe(true)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace on (main)✗✗✗\n╰─(ﾉ˚Д˚)ﾉ')).toBe(true)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace\n╰─➤')).toBe(false)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace\n╰──➤')).toBe(true)
  })

  test('detects zshireki, fzf, and zsh built-in active search screens and rejects them as clean prompts', () => {
    const zshirekiScreen = '╰─(ﾉ˚Д˚)ﾉ\n▎ git status -sb\n1/57  ^R/↓ next'
    const fzfScreen = '▌   57  git status -sb\n  57/57 (0) +S ────────────────────\n> '
    const builtinScreen = '╰─(๑˃̵ᴗ˂̵)و git status -sb\nbck-i-search: git_'
    const builtinFailScreen = '╰─(๑˃̵ᴗ˂̵)و \nfailing bck-i-search: prod docker_'

    expect(isZshirekiOpen(zshirekiScreen)).toBe(true)
    expect(isToolSearchOpen('zshireki', zshirekiScreen)).toBe(true)
    expect(isCleanPrompt(zshirekiScreen)).toBe(false)

    expect(isFzfOpen(fzfScreen)).toBe(true)
    expect(isToolSearchOpen('fzf', fzfScreen)).toBe(true)
    expect(isCleanPrompt(fzfScreen)).toBe(false)

    expect(isBuiltinSearchOpen(builtinScreen)).toBe(true)
    expect(isBuiltinSearchOpen(builtinFailScreen)).toBe(true)
    expect(isToolSearchOpen('builtin', builtinScreen)).toBe(true)
    expect(isCleanPrompt(builtinScreen)).toBe(false)

    expect(isCleanPrompt('╰─(ﾉ˚Д˚)ﾉ git status')).toBe(false)
  })
})
