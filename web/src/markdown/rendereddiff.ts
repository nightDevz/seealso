// A change shown as readers see it: the page rendered, with what was added
// and removed marked in place, rather than lines of Markdown.
//
// Both versions are rendered to HTML. The blocks at the top level (paragraphs,
// headings, lists, tables…) are compared as whole units; a block that is the
// same in both is shown once, unchanged. Where a block was replaced by one of
// the same kind, the words inside are compared, and the new block is shown
// with insertions marked and the removed words put back, struck through, where
// they were. A block with no counterpart is shown whole, as removed or added.
import { diffArrays, diffWordsWithSpace } from 'diff'

export interface BlockChange {
  kind: 'same' | 'added' | 'removed' | 'changed'
  /** The block to show, as HTML. For 'changed' it is the new block with <ins> and <del> inside. */
  html: string
}

/** A block's identity for comparing: its tag and its text, whitespace folded. */
const signature = (el: Element) => `${el.tagName}:${(el.textContent ?? '').replace(/\s+/g, ' ').trim()}`

/**
 * Lays out the top-level blocks of two rendered documents side by side.
 * `oldHtml` and `newHtml` must already be safe to put in the page.
 */
export function diffRendered(oldHtml: string, newHtml: string): BlockChange[] {
  const oldBlocks = blocksOf(oldHtml)
  const newBlocks = blocksOf(newHtml)
  const out: BlockChange[] = []
  const parts = diffArrays(oldBlocks.map(signature), newBlocks.map(signature))
  let o = 0
  let n = 0
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i]
    if (!part.added && !part.removed) {
      for (let k = 0; k < part.value.length; k++) out.push({ kind: 'same', html: newBlocks[n + k].outerHTML })
      o += part.value.length
      n += part.value.length
      continue
    }
    // A removed run followed by an added run: pair the blocks up as replacements.
    const next = parts[i + 1]
    if (part.removed && next?.added) {
      const removed = oldBlocks.slice(o, o + part.value.length)
      const added = newBlocks.slice(n, n + next.value.length)
      out.push(...pairUp(removed, added))
      o += removed.length
      n += added.length
      i++
      continue
    }
    if (part.removed) {
      for (let k = 0; k < part.value.length; k++) out.push({ kind: 'removed', html: oldBlocks[o + k].outerHTML })
      o += part.value.length
    } else {
      for (let k = 0; k < part.value.length; k++) out.push({ kind: 'added', html: newBlocks[n + k].outerHTML })
      n += part.value.length
    }
  }
  return out
}

function blocksOf(html: string): Element[] {
  const tpl = document.createElement('template')
  tpl.innerHTML = html
  return [...tpl.content.children]
}

/** Matches removed blocks with added ones of the same kind, in order; the rest stand alone. */
function pairUp(removed: Element[], added: Element[]): BlockChange[] {
  const out: BlockChange[] = []
  let a = 0
  for (const old of removed) {
    // The next added block of the same tag, if there is one not too far ahead.
    let match = -1
    for (let k = a; k < added.length && k < a + 2; k++) {
      if (added[k].tagName === old.tagName && similar(old, added[k])) {
        match = k
        break
      }
    }
    if (match === -1) {
      out.push({ kind: 'removed', html: old.outerHTML })
      continue
    }
    for (; a < match; a++) out.push({ kind: 'added', html: added[a].outerHTML })
    out.push({ kind: 'changed', html: markWords(old, added[a]) })
    a++
  }
  for (; a < added.length; a++) out.push({ kind: 'added', html: added[a].outerHTML })
  return out
}

/** Whether two blocks share enough words to be shown as one changed block rather than two. */
function similar(a: Element, b: Element): boolean {
  const wa = words(a.textContent ?? '')
  const wb = words(b.textContent ?? '')
  if (wa.length === 0 || wb.length === 0) return true
  const set = new Set(wa)
  let common = 0
  for (const w of wb) if (set.has(w)) common++
  return common / Math.max(wa.length, wb.length) >= 0.3
}
const words = (text: string) => text.toLowerCase().split(/\s+/).filter(Boolean)

/**
 * The new block, with the words that changed since the old one marked: added
 * words wrapped in <ins>, removed words put back where they were in <del>.
 * The new block's own markup (links, bold, list items) is kept.
 */
export function markWords(oldEl: Element, newEl: Element): string {
  const el = newEl.cloneNode(true) as Element
  const parts = diffWordsWithSpace(oldEl.textContent ?? '', newEl.textContent ?? '')
  // Positions are into the new text as it is now; edits are applied from the
  // end backwards so that earlier positions stay right.
  const edits: { at: number; end?: number; text?: string }[] = []
  let pos = 0
  for (const part of parts) {
    if (part.added) {
      edits.push({ at: pos, end: pos + part.value.length })
      pos += part.value.length
    } else if (part.removed) {
      edits.push({ at: pos, text: part.value })
    } else {
      pos += part.value.length
    }
  }
  for (const edit of edits.reverse()) {
    if (edit.text !== undefined) {
      if (!edit.text.trim()) continue // whitespace-only removals say nothing to a reader
      const del = document.createElement('del')
      del.textContent = edit.text
      insertAt(el, edit.at, del)
    } else if (edit.end !== undefined && edit.end > edit.at) {
      wrapRange(el, edit.at, edit.end, 'ins')
    }
  }
  return el.outerHTML
}

function textNodes(root: Node): Text[] {
  const out: Text[] = []
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let n = walker.nextNode(); n; n = walker.nextNode()) out.push(n as Text)
  return out
}

/** Wraps the text between two offsets of root's text in `tag`, piece by piece across elements. */
function wrapRange(root: Element, start: number, end: number, tag: string) {
  let pos = 0
  for (const node of textNodes(root)) {
    const next = pos + node.data.length
    if (next > start && pos < end) {
      const from = Math.max(start, pos) - pos
      const to = Math.min(end, next) - pos
      const middle = from > 0 ? node.splitText(from) : node
      if (to - from < middle.data.length) middle.splitText(to - from)
      const wrap = document.createElement(tag)
      middle.replaceWith(wrap)
      wrap.append(middle)
    }
    pos = next
    if (pos >= end) break
  }
}

/** Puts `el` into root at an offset of its text. */
function insertAt(root: Element, at: number, el: Element) {
  let pos = 0
  const nodes = textNodes(root)
  for (const node of nodes) {
    const next = pos + node.data.length
    if (at <= next) {
      const rest = node.splitText(at - pos)
      rest.before(el)
      return
    }
    pos = next
  }
  root.append(el)
}
