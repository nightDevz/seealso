// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import type { ScratchNote } from '../api'
import { findLevel, folderLabel, noteCount, scratchTree } from './scratch'

const note = (id: string, title: string, folder: string) => ({ id, title, folder }) as ScratchNote

describe('scratchTree', () => {
  const tree = scratchTree(['Plans', 'Ideas', 'Plans/2026', 'Empty'], [note('1', 'b', 'Plans/2026'), note('2', 'A', 'Plans/2026'), note('3', 'top', ''), note('4', 'x', 'Lost/Deep')])
  it('nests folders, sorted, with their notes sorted by title', () => {
    expect(tree.folders.map(f => f.path)).toEqual(['Empty', 'Ideas', 'Lost', 'Plans'])
    expect(tree.notes.map(n => n.id)).toEqual(['3'])
    const y = findLevel(tree, 'Plans/2026')!
    expect(y.notes.map(n => n.title)).toEqual(['A', 'b'])
  })
  it('makes the folders a note is in even if not listed', () => {
    expect(findLevel(tree, 'Lost/Deep')?.notes.map(n => n.id)).toEqual(['4'])
  })
  it('counts notes in a folder and below', () => {
    expect(noteCount(findLevel(tree, 'Plans')!)).toBe(2)
    expect(noteCount(findLevel(tree, 'Empty')!)).toBe(0)
  })
  it('labels folders', () => {
    expect(folderLabel('Plans/2026')).toBe('Plans › 2026')
    expect(folderLabel('')).toBe('the top of the Scratchpad')
  })
})
