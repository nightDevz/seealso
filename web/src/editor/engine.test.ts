import { readFileSync, readdirSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import type { Editor, JSONContent } from '@tiptap/core'
import { diffLines } from 'diff'
import { cases } from './testdata/cases'
import { countConflicts, createEditor, joinClashes, load, resolveConflict, save, saveBody, splitConflicts, splitFrontMatter, verify } from './engine'

const corpusDir = join(import.meta.dirname, 'testdata/corpus')
const corpus = readdirSync(corpusDir).map(name => [name, readFileSync(join(corpusDir, name), 'utf8')] as const)

const open = (source: string) => {
  const editor = createEditor()
  return { editor, loaded: load(editor, source) }
}
const linesTouched = (a: string, b: string) => diffLines(a, b).reduce((n, part) => n + (part.added || part.removed ? (part.count ?? 0) : 0), 0)
const types = (editor: Editor) => (editor.getJSON().content ?? []).map(n => n.type)
const find = (node: JSONContent, type: string): JSONContent[] => [
  ...(node.type === type ? [node] : []),
  ...(node.content ?? []).flatMap(child => find(child, type)),
]

describe('a file nobody edited', () => {
  it.each(cases)('is saved byte for byte: %s', (_name, source) => {
    const { editor, loaded } = open(source)
    expect(save(editor, loaded)).toBe(source)
    expect(verify(editor, saveBody(editor, loaded)).ok).toBe(true)
  })

  it.each(corpus)('is saved byte for byte: %s', (_name, source) => {
    const { editor, loaded } = open(source)
    expect(save(editor, loaded)).toBe(source)
  })
})

describe('HTML is kept as written', () => {
  it('holds an HTML block as one opaque block, with the Markdown inside it editable', () => {
    const source = '<details>\n<summary>More</summary>\n\nHidden text.\n\n</details>\n'
    const { editor } = open(source)
    expect(types(editor)).toEqual(['rawHtml', 'paragraph', 'rawHtml'])
    expect(editor.getJSON().content![0].attrs!.source).toBe('<details>\n<summary>More</summary>')
  })

  it('holds inline HTML and comments', () => {
    const { editor } = open('Press <kbd>Ctrl</kbd> + <kbd>C</kbd>.<br>Next line.\n\n<!-- reviewer note -->\n')
    const inline = find(editor.getJSON(), 'rawInline').map(n => n.attrs!.source)
    expect(inline).toEqual(['<kbd>Ctrl</kbd>', '<kbd>C</kbd>', '<br>'])
    expect(find(editor.getJSON(), 'rawHtml').map(n => n.attrs!.source)).toEqual(['<!-- reviewer note -->'])
  })

  it('writes HTML back unchanged when the text around it is edited', () => {
    const source = 'Press <kbd>Ctrl</kbd> + <kbd>C</kbd>.<br>Next line.\n\n<div align="center">\n  <img src="a.png" width="200">\n</div>\n\nLast paragraph.\n'
    const { editor, loaded } = open(source)
    // Type at the end of the first paragraph, the one that holds the inline HTML.
    const first = editor.state.doc.firstChild!
    editor.commands.insertContentAt(first.nodeSize - 1, { type: 'text', text: ' Edited.' })
    const saved = save(editor, loaded)
    expect(saved).toBe(source.replace('Next line.', 'Next line. Edited.'))
    expect(verify(editor, saveBody(editor, loaded)).ok).toBe(true)
  })
})

describe('front matter', () => {
  const source = '---\ntitle: Onboarding\norder: 2\n---\n\n# Onboarding\n\nWelcome.\n'

  it('stays out of the editor and is written back verbatim', () => {
    const { editor, loaded } = open(source)
    expect(loaded.yaml).toBe('title: Onboarding\norder: 2')
    expect(types(editor)).toEqual(['heading', 'paragraph'])
    editor.commands.insertContentAt(editor.state.doc.content.size - 1, { type: 'text', text: ' Hello.' })
    expect(save(editor, loaded)).toBe(source.replace('Welcome.', 'Welcome. Hello.'))
  })

  it('can be edited, added and removed', () => {
    const { editor, loaded } = open(source)
    expect(save(editor, loaded, 'title: Welcome')).toBe('---\ntitle: Welcome\n---\n\n# Onboarding\n\nWelcome.\n')
    expect(save(editor, loaded, '')).toBe('# Onboarding\n\nWelcome.\n')
    const plain = open('# Plain\n')
    expect(save(plain.editor, plain.loaded, 'order: 1')).toBe('---\norder: 1\n---\n\n# Plain\n')
  })

  it('is not confused with a horizontal rule', () => {
    expect(splitFrontMatter('---\n\nSome text\n\n---\n').prefix).toBe('')
  })
})

describe('a new document', () => {
  it('starts empty and ends with a newline once it has text', () => {
    const { editor, loaded } = open('')
    expect(save(editor, loaded)).toBe('')
    editor.commands.insertContentAt(1, { type: 'text', text: 'First words.' })
    expect(save(editor, loaded)).toBe('First words.\n')
  })
})

// The edits from the Phase 0 spike, on real documents.
const topLevel = (editor: Editor) => {
  const items: { node: import('@tiptap/pm/model').Node; offset: number }[] = []
  editor.state.doc.forEach((node, offset) => items.push({ node, offset }))
  return items
}
const middle = <T,>(items: T[]) => items[Math.floor(items.length / 2)]
const textParagraphs = (editor: Editor) => topLevel(editor).filter(x => x.node.type.name === 'paragraph' && x.node.textContent)
const editInside = (typeNames: string[]) => (editor: Editor) => {
  const target = topLevel(editor).find(x => typeNames.includes(x.node.type.name))
  if (!target) return false
  let end: number | null = null
  target.node.descendants((child, pos) => {
    if (end === null && child.isText) end = target.offset + 1 + pos + child.nodeSize
  })
  return end === null ? false : editor.commands.insertContentAt(end, { type: 'text', text: ' (edited)' })
}
const edits: [string, (editor: Editor) => boolean][] = [
  ['change a word in one paragraph', editor => {
    const t = middle(textParagraphs(editor))
    return t ? editor.commands.insertContentAt(t.offset + 1 + t.node.content.size, { type: 'text', text: ' (edited)' }) : false
  }],
  ['add a paragraph', editor => {
    const t = middle(topLevel(editor))
    return editor.commands.insertContentAt(t.offset + t.node.nodeSize, { type: 'paragraph', content: [{ type: 'text', text: 'A new paragraph.' }] })
  }],
  ['delete a paragraph', editor => {
    const t = middle(textParagraphs(editor))
    return t ? editor.commands.deleteRange({ from: t.offset, to: t.offset + t.node.nodeSize }) : false
  }],
  ['change one list item', editInside(['bulletList', 'orderedList', 'taskList'])],
  ['change one table cell', editInside(['table'])],
]

describe('one small edit to a real document', () => {
  const results: { name: string; touched: number; ok: boolean }[] = []
  for (const [file, source] of corpus) {
    for (const [name, apply] of edits) {
      const { editor, loaded } = open(source)
      if (!apply(editor)) continue
      const saved = save(editor, loaded)
      results.push({ name: `${file}: ${name}`, touched: linesTouched(source, saved), ok: verify(editor, saveBody(editor, loaded)).ok })
    }
  }

  it('touches only the lines around the edit', () => {
    // A whole-file serialization touched 3,660 lines for these edits in the spike; this touched 229.
    // The largest single case is a long list, which is one block.
    expect(results.length).toBeGreaterThan(10)
    expect(results.reduce((n, r) => n + r.touched, 0)).toBeLessThan(300)
  })

  it('reads back as the edited document, or says that it does not', () => {
    // The only known failures come from one Tiptap serializer bug (bold code
    // directly followed by code). verify is what reports them to the person saving.
    const failed = results.filter(r => !r.ok).map(r => r.name)
    expect(failed.length, failed.join('\n')).toBeLessThanOrEqual(2)
  })
})

describe('conflict markers', () => {
  it('are counted', () => {
    expect(countConflicts('a\n<<<<<<< ours\nb\n=======\nc\n>>>>>>> theirs\n')).toBe(1)
    expect(countConflicts('no markers <<<<<<< here\n')).toBe(0)
  })
})

describe('resolving conflicts', () => {
  const draft = ['# Title', '', '<<<<<<< your draft', 'Mine.', '=======', 'Theirs.', '>>>>>>> saved elsewhere', '', 'Same.', '<<<<<<< your draft', 'A', 'B', '=======', '>>>>>>> saved elsewhere', ''].join('\n')

  it('takes a draft apart into text and clashes, and puts it back the same', () => {
    const parts = splitConflicts(draft)
    expect(parts.map(p => p.kind)).toEqual(['text', 'clash', 'text', 'clash', 'text'])
    expect(parts[1]).toEqual({ kind: 'clash', mine: 'Mine.', theirs: 'Theirs.' })
    expect(parts[3]).toEqual({ kind: 'clash', mine: 'A\nB', theirs: '' })
    expect(joinClashes(parts)).toBe(draft)
    expect(countConflicts(draft)).toBe(2)
  })

  it('settles one clash at a time, leaving the others marked', () => {
    const once = resolveConflict(draft, 0, 'theirs')
    expect(countConflicts(once)).toBe(1)
    expect(once.startsWith('# Title\n\nTheirs.\n\nSame.\n<<<<<<<')).toBe(true)
    const both = resolveConflict(draft, 0, 'both')
    expect(both.startsWith('# Title\n\nMine.\nTheirs.\n\nSame.')).toBe(true)
    const done = resolveConflict(once, 0, 'mine')
    expect(countConflicts(done)).toBe(0)
    expect(done).toBe('# Title\n\nTheirs.\n\nSame.\nA\nB\n')
  })

  it('leaves a stray marker alone', () => {
    expect(splitConflicts('a\n<<<<<<< x\nb')).toEqual([{ kind: 'text', text: 'a\n<<<<<<< x\nb' }])
  })
})
