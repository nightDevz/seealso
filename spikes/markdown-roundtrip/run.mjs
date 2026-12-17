// Usage: node run.mjs [extra-markdown-files...]
import { readFileSync, readdirSync } from 'node:fs'
import { basename, join } from 'node:path'
import { diffLines } from 'diff'
import { Marked } from 'marked'
import { cases } from './cases.mjs'
import { openEditor, sourceBlocks, naiveSave, preservingSave, topLevelNodes } from './engine.mjs'

const key = value => JSON.stringify(value)
// A separate instance: Tiptap registers its own tokenizers on the shared one.
const renderer = new Marked()
const html = md => renderer.parse(md).replace(/\s+/g, ' ').replace(/> </g, '><').trim()
const linesTouched = (a, b) => diffLines(a, b).reduce((n, part) => n + (part.added || part.removed ? part.count : 0), 0)
const lineCount = text => text.split('\n').length - (text.endsWith('\n') ? 1 : 0)
const pad = (text, width) => String(text).padEnd(width)
const stripTrailingEmpty = nodes => {
  const copy = [...nodes]
  while (copy.length && copy[copy.length - 1].type === 'paragraph' && !copy[copy.length - 1].content?.length) copy.pop()
  return copy
}
const reloadsTo = (markdown, nodes) => key(topLevelNodes(openEditor(markdown))) === key(nodes)

// ---- 1. Constructs: what does a save do to a file nobody edited? -------------
console.log('\n1. UNEDITED SAVE, PER CONSTRUCT\n')
console.log(pad('construct', 32), pad('plain save', 18), 'block-preserving save')
const tally = { identical: 0, reformatted: 0, 'MEANING CHANGED': 0 }
let preservedAll = true
for (const [name, md] of cases) {
  const editor = openEditor(md)
  const blocks = sourceBlocks(editor, md)
  const naive = naiveSave(editor, md)
  const verdict = naive === md ? 'identical' : html(naive) === html(md) ? 'reformatted' : 'MEANING CHANGED'
  tally[verdict]++
  const preserved = preservingSave(editor, md, blocks)
  const same = preserved === md
  if (!same) preservedAll = false
  const mapped = key(stripTrailingEmpty(blocks.flatMap(b => b.nodes))) === key(topLevelNodes(editor))
  console.log(pad(name, 32), pad(verdict, 18), same ? 'identical' : 'DIFFERS', mapped ? '' : '(block mapping mismatch)')
}
console.log(`\nplain save: ${tally.identical} identical, ${tally.reformatted} reformatted, ${tally['MEANING CHANGED']} meaning changed, of ${cases.length}`)
console.log(`block-preserving save identical for all: ${preservedAll}`)

// ---- 2 and 3. Real documents -------------------------------------------------
const corpus = readdirSync('corpus').map(f => join('corpus', f)).concat(process.argv.slice(2))

const topLevel = editor => {
  const items = []
  editor.state.doc.forEach((node, offset) => items.push({ node, offset }))
  return items
}
const middle = items => items[Math.floor(items.length / 2)]
const textParagraphs = editor => topLevel(editor).filter(x => x.node.type.name === 'paragraph' && x.node.textContent)
const editInside = typeNames => editor => {
  const target = topLevel(editor).find(x => typeNames.includes(x.node.type.name))
  if (!target) return false
  let end = null
  target.node.descendants((child, pos) => {
    if (end === null && child.isText) end = target.offset + 1 + pos + child.nodeSize
  })
  if (end === null) return false
  return editor.commands.insertContentAt(end, { type: 'text', text: ' (edited)' })
}
const edits = [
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

console.log('\n2. UNEDITED SAVE, REAL DOCUMENTS (lines touched / lines in file)\n')
console.log(pad('document', 36), pad('plain save', 14), pad('meaning', 10), 'block-preserving')
for (const path of corpus) {
  const md = readFileSync(path, 'utf8')
  const editor = openEditor(md)
  const blocks = sourceBlocks(editor, md)
  const naive = naiveSave(editor, md)
  const preserved = preservingSave(editor, md, blocks)
  console.log(
    pad(basename(path), 36),
    pad(`${linesTouched(md, naive)} / ${lineCount(md)}`, 14),
    pad(html(naive) === html(md) ? 'same' : 'CHANGED', 10),
    preserved === md ? 'identical' : `${linesTouched(md, preserved)} lines touched`,
  )
}

console.log('\n3. ONE SMALL EDIT, REAL DOCUMENTS (lines touched in the saved file)\n')
console.log(pad('document', 36), pad('edit', 32), pad('plain', 7), pad('preserving', 12), 'saved file reloads to the edited document (plain / preserving)')
const totals = { naive: 0, preserving: 0, runs: 0, reloadFailures: 0, naiveReloadFailures: 0 }
for (const path of corpus) {
  const md = readFileSync(path, 'utf8')
  for (const [name, apply] of edits) {
    const editor = openEditor(md)
    const blocks = sourceBlocks(editor, md)
    if (!apply(editor)) continue
    const edited = topLevelNodes(editor)
    const naive = naiveSave(editor, md)
    const preserved = preservingSave(editor, md, blocks)
    const ok = reloadsTo(preserved, edited)
    const okNaive = reloadsTo(naive, edited)
    if (!okNaive) totals.naiveReloadFailures++
    totals.naive += linesTouched(md, naive)
    totals.preserving += linesTouched(md, preserved)
    totals.runs++
    if (!ok) totals.reloadFailures++
    console.log(pad(basename(path), 36), pad(name, 32), pad(linesTouched(md, naive), 7), pad(linesTouched(md, preserved), 12), `${okNaive ? 'yes' : 'NO'} / ${ok ? 'yes' : 'NO'}`)
  }
}
console.log(`\n${totals.runs} edits: plain save touched ${totals.naive} lines in total, block-preserving ${totals.preserving}; reload mismatches: plain ${totals.naiveReloadFailures}, block-preserving ${totals.reloadFailures}`)
