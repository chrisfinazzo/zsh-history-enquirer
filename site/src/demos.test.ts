import { describe, expect, test } from 'bun:test'
import { isCleanPrompt, PRESET_DEMOS } from './demos'

describe('PRESET_DEMOS', () => {
  test('exposes exactly five zshireki-only presets in numbered order', () => {
    expect(PRESET_DEMOS.map(d => [d.index, d.id])).toEqual([
      ['01', 'inline'],
      ['02', 'multiword'],
      ['03', 'long-wrap'],
      ['04', 'multiline-scroll'],
      ['05', 'multiline-esc'],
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

describe('isCleanPrompt', () => {
  test('recognizes clean Jovial prompts with empty input', () => {
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace on (main)\n╰─(๑˃̵ᴗ˂̵)و')).toBe(true)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace on (main)✗✗✗\n╰─(ﾉ˚Д˚)ﾉ')).toBe(true)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace\n╰─➤')).toBe(false)
    expect(isCleanPrompt('╭─[alpine] as dev in ~/workspace\n╰──➤')).toBe(true)
  })

  test('rejects active zshireki widget screens and non-empty prompts', () => {
    expect(isCleanPrompt('╰─(ﾉ˚Д˚)ﾉ git status')).toBe(false)
    expect(isCleanPrompt('╰─(ﾉ˚Д˚)ﾉ\n▎ git status -sb\n1/57  ^R/↓ next')).toBe(false)
  })
})
