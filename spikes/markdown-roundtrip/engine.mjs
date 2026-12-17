// Loads Markdown into a real (unmounted) Tiptap editor and saves it back two ways:
//   naiveSave      - serialize the whole document (what Tiptap does out of the box)
//   preservingSave - copy the original source of every block the user did not
//                    change, and serialize only the blocks that did change
import { Editor } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
import { Markdown, extractAbsorbedBlankLines } from '@tiptap/markdown'
import { TaskList, TaskItem } from '@tiptap/extension-list'
import { TableKit } from '@tiptap/extension-table'
import { Image } from '@tiptap/extension-image'

const extensions = [StarterKit, TaskList, TaskItem.configure({ nested: true }), TableKit, Image, Markdown]

export function openEditor(markdown) {
  return new Editor({ element: null, extensions, content: markdown, contentType: 'markdown' })
}

const manager = editor => editor.storage.markdown.manager
const key = node => JSON.stringify(node)
const isEmptyParagraph = node => node.type === 'paragraph' && !(node.content && node.content.length)

// Top-level nodes of the document, without the empty paragraph Tiptap keeps at the end.
export function topLevelNodes(editor) {
  const nodes = [...(editor.getJSON().content ?? [])]
  while (nodes.length && isEmptyParagraph(nodes[nodes.length - 1])) nodes.pop()
  return nodes
}

// Split the source into top-level blocks, each with its exact source text and
// the editor nodes it produces. Mirrors MarkdownManager.parse, which does not
// expose the block-to-node mapping.
export function sourceBlocks(editor, markdown) {
  markdown = markdown.replace(/\r\n/g, '\n')
  const mm = manager(editor)
  const previous = mm.activeParseLexer
  const lexer = mm.createLexer()
  mm.activeParseLexer = lexer
  try {
    const tokens = extractAbsorbedBlankLines(lexer.lex(markdown))
    const nonSpace = tokens.map((t, i) => (t.type === 'space' ? -1 : i)).filter(i => i >= 0)
    return tokens.map((token, index) => {
      let nodes
      if (token.type === 'space') {
        const before = nonSpace.filter(i => i < index).pop() ?? -1
        const after = nonSpace.find(i => i > index) ?? -1
        nodes = mm.createImplicitEmptyParagraphsFromSpace(token, before, after)
      } else {
        const parsed = mm.parseToken(token, true)
        nodes = parsed === null ? [] : Array.isArray(parsed) ? parsed : [parsed]
      }
      // Run each node through the schema so it compares equal to editor.getJSON().
      nodes = nodes.map(n => editor.schema.nodeFromJSON(n).toJSON())
      return { type: token.type, raw: token.raw, nodes }
    })
  } finally {
    mm.activeParseLexer = previous
  }
}

// Tiptap drops the final newline; put it back so the comparison is about content.
export function naiveSave(editor, originalMarkdown) {
  const text = editor.getMarkdown()
  return originalMarkdown.endsWith('\n') ? text.replace(/\n*$/, '\n') : text
}

// Longest common subsequence over node keys: match[i] is the index in `current`
// that original node i lines up with, or -1.
function align(original, current) {
  const n = original.length
  const m = current.length
  const table = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      table[i][j] = original[i] === current[j] ? table[i + 1][j + 1] + 1 : Math.max(table[i + 1][j], table[i][j + 1])
    }
  }
  const match = new Array(n).fill(-1)
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (original[i] === current[j]) match[i++] = j++
    else if (table[i + 1][j] >= table[i][j + 1]) i++
    else j++
  }
  return match
}

const withBlankLine = text => (text === '' ? '' : text.replace(/\n*$/, '') + '\n\n')

export function preservingSave(editor, originalMarkdown, blocks) {
  const text = saveWithLf(editor, originalMarkdown.replace(/\r\n/g, '\n'), blocks)
  return originalMarkdown.includes('\r\n') ? text.replace(/\n/g, '\r\n') : text
}

function saveWithLf(editor, originalMarkdown, blocks) {
  const mm = manager(editor)
  // Not topLevelNodes(): empty paragraphs at the end may belong to the source.
  const current = editor.getJSON().content ?? []
  const match = align(blocks.flatMap(b => b.nodes.map(key)), current.map(key))

  let out = ''
  let next = 0 // next current node not yet written
  let pendingSpace = '' // blank lines seen since the last verbatim block
  let dirty = false // something other than verbatim source was written or skipped since then
  let offset = 0 // index of this block's first node among all original nodes

  const writeGenerated = upTo => {
    if (upTo <= next) return
    const text = mm.serialize({ type: 'doc', content: current.slice(next, upTo) }).replace(/\n+$/, '')
    next = upTo
    if (text === '') return // e.g. the empty paragraph Tiptap keeps at the end
    out = withBlankLine(out) + text
    dirty = true
    pendingSpace = ''
  }
  const writeVerbatim = raw => {
    out = dirty ? withBlankLine(out) : out + pendingSpace
    out += raw
    pendingSpace = ''
    dirty = false
  }

  for (const block of blocks) {
    const count = block.nodes.length
    const first = offset
    offset += count
    if (count === 0) {
      if (block.type === 'space') pendingSpace += block.raw
      else writeVerbatim(block.raw) // e.g. link definitions: no node, always kept
      continue
    }
    const start = match[first]
    const intact = start >= next && block.nodes.every((_, k) => match[first + k] === start + k)
    if (!intact) {
      dirty = true
      pendingSpace = ''
      continue
    }
    writeGenerated(start)
    writeVerbatim(block.raw)
    next = start + count
  }
  writeGenerated(current.length)

  if (!dirty) return out + pendingSpace
  return out.replace(/\n+$/, '') + (originalMarkdown.endsWith('\n') ? '\n' : '')
}
