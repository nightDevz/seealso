// How a Markdown file goes into the rich editor and comes back out.
//
// The rich editor cannot represent every Markdown construct, and its own
// serializer reformats what it can represent. So a save does not serialize the
// whole document. It copies the original source of every top-level block the
// user did not change and serializes only the blocks that did change. A file
// nobody edited is saved byte for byte, and a one-word change touches one
// paragraph of the file.
//
// Three more rules keep content safe:
//   - front matter never enters the editor; it is kept beside it, verbatim
//   - raw HTML and HTML comments become opaque blocks that hold their source
//   - before saving, the new text is parsed again and compared with what the
//     editor shows (see `verify`), so a block that would not come back the
//     same is reported instead of saved silently
import { Editor, Node, mergeAttributes, type AnyExtension, type Extensions, type JSONContent } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
import { Markdown, extractAbsorbedBlankLines } from '@tiptap/markdown'
import { TaskList, TaskItem } from '@tiptap/extension-list'
import { TableKit } from '@tiptap/extension-table'
import { Image } from '@tiptap/extension-image'
import { frontMatterPrefix, splitFrontMatter } from './frontmatter'

export { frontMatterPrefix, splitFrontMatter }

// ---- raw HTML -----------------------------------------------------------------

// A block of HTML (or an HTML comment) exactly as written in the file.
export const RawHtml = Node.create({
  name: 'rawHtml',
  group: 'block',
  atom: true,
  selectable: true,
  defining: true,
  addAttributes() {
    return {
      source: {
        default: '',
        parseHTML: el => el.getAttribute('data-source') ?? '',
        renderHTML: attrs => ({ 'data-source': attrs.source }),
      },
    }
  },
  parseHTML() {
    return [{ tag: 'div[data-raw-html]' }]
  },
  renderHTML({ node, HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-raw-html': '' }), ['pre', {}, node.attrs.source]]
  },
  renderMarkdown: (node: JSONContent) => String(node.attrs?.source ?? ''),
})

// HTML inside a line of text, such as <kbd>Ctrl</kbd> or <br>.
export const RawInline = Node.create({
  name: 'rawInline',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return {
      source: {
        default: '',
        parseHTML: el => el.getAttribute('data-source') ?? '',
        renderHTML: attrs => ({ 'data-source': attrs.source }),
      },
    }
  },
  parseHTML() {
    return [{ tag: 'span[data-raw-inline]' }]
  },
  renderHTML({ node, HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-raw-inline': '' }), node.attrs.source]
  },
  renderMarkdown: (node: JSONContent) => String(node.attrs?.source ?? ''),
})

/** Extensions that replace a default one to add a view in the web editor. The document model stays the same. */
export interface Views {
  codeBlock?: AnyExtension
  image?: AnyExtension
  rawHtml?: AnyExtension
}

/** The extensions every editor uses. A shared document brings its own undo, so `undoRedo` is left out then. */
export function baseExtensions(views: Views = {}, extra: Extensions = [], options: { undoRedo?: boolean } = {}): Extensions {
  return [
    StarterKit.configure({
      link: { openOnClick: false, autolink: true },
      ...(views.codeBlock ? { codeBlock: false } : {}),
      ...(options.undoRedo === false ? { undoRedo: false } : {}),
    }),
    ...(views.codeBlock ? [views.codeBlock] : []),
    TaskList,
    TaskItem.configure({ nested: true }),
    TableKit,
    views.image ?? Image,
    views.rawHtml ?? RawHtml,
    RawInline,
    Markdown,
    ...extra,
  ]
}

// The parts of Tiptap's MarkdownManager this file relies on. sourceBlocks
// mirrors MarkdownManager.parse, which does not expose which source text
// produced which node.
interface Token {
  type: string
  raw: string
  text?: string
  block?: boolean
}
interface Manager {
  parse(markdown: string): JSONContent
  serialize(doc: JSONContent): string
  createLexer(): { lex(src: string): Token[] }
  activeParseLexer: unknown
  parseToken(token: Token, parseImplicitEmptyParagraphs?: boolean): JSONContent | JSONContent[] | null
  createImplicitEmptyParagraphsFromSpace(token: Token, before: number, after: number): JSONContent[]
  parseHTMLToken(token: Token): JSONContent | JSONContent[] | null
}

const manager = (editor: Editor) => (editor as unknown as { markdown: Manager }).markdown

/** Creates an editor. Content is loaded afterwards with `load`. */
export function createEditor(options: { element?: HTMLElement | null; extensions?: Extensions; editable?: boolean } = {}): Editor {
  const editor = new Editor({
    element: options.element ?? null,
    extensions: options.extensions ?? baseExtensions(),
    editable: options.editable ?? true,
    content: { type: 'doc', content: [{ type: 'paragraph' }] }, // JSON, so that no DOM is needed
  })
  keepHtmlVerbatim(editor)
  return editor
}

/**
 * Tiptap turns HTML it recognises into its own nodes and writes them back as
 * Markdown, which loses attributes and anything it does not know. Keep every
 * piece of HTML as written instead.
 */
export function keepHtmlVerbatim(editor: Editor) {
  manager(editor).parseHTMLToken = token => {
    const raw = String(token.raw ?? token.text ?? '')
    if (!raw.trim()) return null
    return token.block
      ? { type: 'rawHtml', attrs: { source: raw.replace(/\n+$/, '') } }
      : { type: 'rawInline', attrs: { source: raw } }
  }
}

// ---- loading ------------------------------------------------------------------

interface SourceBlock {
  type: string
  raw: string
  nodes: JSONContent[]
}

/** A file as it was loaded into an editor: what `save` needs to write it back. */
export interface Loaded {
  source: string
  prefix: string // front matter and the blank lines after it, verbatim
  yaml: string
  body: string
  blocks: SourceBlock[]
}

const key = (node: JSONContent) => JSON.stringify(node)
const isEmptyParagraph = (node: JSONContent) => node.type === 'paragraph' && !node.content?.length

function sourceBlocks(editor: Editor, markdown: string): SourceBlock[] {
  markdown = markdown.replace(/\r\n/g, '\n')
  const mm = manager(editor)
  const previous = mm.activeParseLexer
  const lexer = mm.createLexer()
  mm.activeParseLexer = lexer
  try {
    const tokens = extractAbsorbedBlankLines(lexer.lex(markdown) as never) as unknown as Token[]
    const nonSpace = tokens.map((t, i) => (t.type === 'space' ? -1 : i)).filter(i => i >= 0)
    return tokens.map((token, index) => {
      let nodes: JSONContent[]
      if (token.type === 'space') {
        const before = nonSpace.filter(i => i < index).pop() ?? -1
        const after = nonSpace.find(i => i > index) ?? -1
        nodes = mm.createImplicitEmptyParagraphsFromSpace(token, before, after)
      } else {
        const parsed = mm.parseToken(token, true)
        nodes = parsed === null ? [] : Array.isArray(parsed) ? parsed : [parsed]
      }
      // Through the schema, so that nodes compare equal to editor.getJSON().
      return { type: token.type, raw: token.raw, nodes: nodes.map(n => normalise(editor, n)) }
    })
  } finally {
    mm.activeParseLexer = previous
  }
}

function normalise(editor: Editor, node: JSONContent): JSONContent {
  return editor.schema.nodeFromJSON(node).toJSON()
}

/** Parses Markdown the way loading does, without touching the editor. */
function parseBody(editor: Editor, body: string): JSONContent[] {
  const doc = manager(editor).parse(body.replace(/\r\n/g, '\n'))
  return (doc.content ?? []).map(n => normalise(editor, n))
}

/** Puts a file into the editor and returns what is needed to save it later. */
export function load(editor: Editor, source: string): Loaded {
  const { body } = splitFrontMatter(source)
  const content = parseBody(editor, body)
  editor.commands.setContent({ type: 'doc', content: content.length ? content : [{ type: 'paragraph' }] }, { emitUpdate: false })
  return prepare(editor, source)
}

/**
 * What `save` needs to write a file back, without putting the file into the
 * editor: for an editor that got its content from the shared document, which
 * someone else loaded from this same text.
 */
export function prepare(editor: Editor, source: string): Loaded {
  const { prefix, yaml, body } = splitFrontMatter(source)
  return { source, prefix, yaml, body, blocks: sourceBlocks(editor, body) }
}

// ---- saving -------------------------------------------------------------------

// Longest common subsequence over node keys: match[i] is the index in
// `current` that original node i lines up with, or -1.
function align(original: string[], current: string[]): number[] {
  const n = original.length
  const m = current.length
  const table = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      table[i][j] = original[i] === current[j] ? table[i + 1][j + 1] + 1 : Math.max(table[i + 1][j], table[i][j + 1])
    }
  }
  const match = new Array<number>(n).fill(-1)
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (original[i] === current[j]) match[i++] = j++
    else if (table[i + 1][j] >= table[i][j + 1]) i++
    else j++
  }
  return match
}

const withBlankLine = (text: string) => (text === '' ? '' : text.replace(/\n*$/, '') + '\n\n')

/** The Markdown body for what the editor holds now. */
export function saveBody(editor: Editor, loaded: Loaded): string {
  const text = saveWithLf(editor, loaded.body.replace(/\r\n/g, '\n'), loaded.blocks)
  return loaded.body.includes('\r\n') ? text.replace(/\n/g, '\r\n') : text
}

/** The whole file for what the editor holds now. `yaml` replaces the front matter if it was edited. */
export function save(editor: Editor, loaded: Loaded, yaml?: string): string {
  const prefix = yaml === undefined || yaml === loaded.yaml ? loaded.prefix : frontMatterPrefix(yaml, loaded.source.includes('\r\n'))
  return prefix + saveBody(editor, loaded)
}

function saveWithLf(editor: Editor, original: string, blocks: SourceBlock[]): string {
  const mm = manager(editor)
  // Empty paragraphs at the end are kept here: they may belong to the source.
  const current = editor.getJSON().content ?? []
  const match = align(blocks.flatMap(b => b.nodes.map(key)), current.map(key))

  let out = ''
  let next = 0 // next current node not yet written
  let pendingSpace = '' // blank lines seen since the last verbatim block
  let dirty = false // something other than verbatim source was written or skipped since then
  let offset = 0 // index of this block's first node among all original nodes

  const writeGenerated = (upTo: number) => {
    if (upTo <= next) return
    const text = mm.serialize({ type: 'doc', content: current.slice(next, upTo) }).replace(/\n+$/, '')
    next = upTo
    if (text === '') return // e.g. the empty paragraph Tiptap keeps at the end
    out = withBlankLine(out) + text
    dirty = true
    pendingSpace = ''
  }
  const writeVerbatim = (raw: string) => {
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
  const body = out.replace(/\n+$/, '')
  return body === '' ? '' : body + (original === '' || original.endsWith('\n') ? '\n' : '')
}

// ---- checking -----------------------------------------------------------------

function withoutTrailingEmpty(nodes: JSONContent[]): JSONContent[] {
  const copy = [...nodes]
  while (copy.length && isEmptyParagraph(copy[copy.length - 1])) copy.pop()
  return copy
}

export interface Verdict {
  ok: boolean
  /** Positions (top-level blocks of the editor) that would look different after the file is loaded again. */
  changed: number[]
}

/**
 * Parses the text about to be saved and compares it with what the editor
 * shows. When they differ, the editor's serializer has written something that
 * does not read back the same, and the person should be told before saving.
 */
export function verify(editor: Editor, body: string): Verdict {
  const shown = withoutTrailingEmpty((editor.getJSON().content ?? []).map(n => normalise(editor, n))).map(key)
  const reloaded = withoutTrailingEmpty(parseBody(editor, body)).map(key)
  if (shown.length === reloaded.length && shown.every((k, i) => k === reloaded[i])) return { ok: true, changed: [] }
  const match = align(shown, reloaded)
  const changed = match.flatMap((m, i) => (m === -1 ? [i] : []))
  // Everything shown was found, so the saved text has blocks the editor does not: point at the end.
  return { ok: false, changed: changed.length ? changed : [Math.max(shown.length - 1, 0)] }
}

/** Lines that mark a conflict left by a merge. */
export function countConflicts(text: string): number {
  return (text.match(/^<{7}( |$)/gm) ?? []).length
}

// ---- conflicts ------------------------------------------------------------------
//
// A merge that could not decide leaves both texts in the draft between marker
// lines. The resolver shows each clash as a choice; these take the text apart
// and put it back together.

export type Clash = { kind: 'text'; text: string } | { kind: 'clash'; mine: string; theirs: string }

/** Splits a draft into its plain parts and its clashes, in order. */
export function splitConflicts(text: string): Clash[] {
  const out: Clash[] = []
  const lines = text.split('\n')
  let plain: string[] = []
  for (let i = 0; i < lines.length; i++) {
    if (!/^<{7}( |$)/.test(lines[i])) {
      plain.push(lines[i])
      continue
    }
    const mid = lines.findIndex((l, k) => k > i && /^={7}$/.test(l))
    const end = lines.findIndex((l, k) => k > mid && /^>{7}( |$)/.test(l))
    if (mid === -1 || end === -1) {
      plain.push(lines[i]) // a marker without its partners: leave it as text
      continue
    }
    if (plain.length) out.push({ kind: 'text', text: plain.join('\n') })
    plain = []
    out.push({ kind: 'clash', mine: lines.slice(i + 1, mid).join('\n'), theirs: lines.slice(mid + 1, end).join('\n') })
    i = end
  }
  if (plain.length) out.push({ kind: 'text', text: plain.join('\n') })
  return out
}

export type Choice = 'mine' | 'theirs' | 'both'

/** The draft with the n-th clash (counting from 0) settled. */
export function resolveConflict(text: string, n: number, choice: Choice): string {
  let seen = -1
  return joinClashes(
    splitConflicts(text).map(part => {
      if (part.kind !== 'clash' || ++seen !== n) return part
      const chosen = choice === 'mine' ? part.mine : choice === 'theirs' ? part.theirs : [part.mine, part.theirs].filter(s => s !== '').join('\n')
      return { kind: 'text', text: chosen }
    }),
  )
}

/** The text back as one draft, clashes still marked. */
export function joinClashes(parts: Clash[]): string {
  // A side with nothing in it has no lines at all, as git writes it.
  const side = (text: string) => (text === '' ? '' : text + '\n')
  return parts.map(p => (p.kind === 'text' ? p.text : `<<<<<<< your draft\n${side(p.mine)}=======\n${side(p.theirs)}>>>>>>> saved elsewhere`)).join('\n')
}
