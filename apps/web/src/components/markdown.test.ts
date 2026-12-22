import { describe, expect, it } from 'vitest'
import { parseBlocks } from './markdown'

describe('markdown parsing', () => {
  it('keeps a plain paragraph and its line breaks', () => {
    const blocks = parseBlocks('Halo! Ringkasan 8 hari terakhir.\nCatatan: belum ada goal.')
    expect(blocks).toEqual([
      { kind: 'paragraph', text: 'Halo! Ringkasan 8 hari terakhir.\nCatatan: belum ada goal.' },
    ])
  })

  it('reads bold labels the model writes', () => {
    // The exact shape from a real answer: **Lari:** 1 sesi, 21,46 km
    const blocks = parseBlocks('**Lari:** 1 sesi, 21,46 km\n**Strength:** tidak ada sesi')
    expect(blocks).toHaveLength(1)
    expect(blocks[0]).toEqual({
      kind: 'paragraph',
      text: '**Lari:** 1 sesi, 21,46 km\n**Strength:** tidak ada sesi',
    })
  })

  it('groups consecutive bullets and numbered items', () => {
    const blocks = parseBlocks('- satu\n- dua\n\n1. pertama\n2. kedua')
    expect(blocks).toEqual([
      { kind: 'bullets', items: ['satu', 'dua'] },
      { kind: 'ordered', items: ['pertama', 'kedua'] },
    ])
  })

  it('accepts the bullet characters models actually emit', () => {
    expect(parseBlocks('• a\n* b\n- c')).toEqual([{ kind: 'bullets', items: ['a', 'b', 'c'] }])
  })

  it('reads headings at every level', () => {
    const blocks = parseBlocks('# Satu\n## Dua\n### Tiga')
    expect(blocks).toEqual([
      { kind: 'heading', level: 1, text: 'Satu' },
      { kind: 'heading', level: 2, text: 'Dua' },
      { kind: 'heading', level: 3, text: 'Tiga' },
    ])
  })

  it('keeps fenced code literal, including asterisks', () => {
    const blocks = parseBlocks('```\n**not bold**\n- not a list\n```')
    expect(blocks).toEqual([{ kind: 'code', text: '**not bold**\n- not a list' }])
  })

  it('reads a horizontal rule but not a bullet', () => {
    expect(parseBlocks('---')).toEqual([{ kind: 'rule' }])
    expect(parseBlocks('- ---')).toEqual([{ kind: 'bullets', items: ['---'] }])
  })

  it('separates blocks on blank lines', () => {
    const blocks = parseBlocks('satu\n\ndua')
    expect(blocks).toHaveLength(2)
  })

  it('never produces markup from the text', () => {
    // HTML in model output must stay text. React escapes it; nothing here
    // interprets it, and the block model has no html kind.
    const blocks = parseBlocks('<script>alert(1)</script>')
    expect(blocks).toEqual([{ kind: 'paragraph', text: '<script>alert(1)</script>' }])
  })
})
