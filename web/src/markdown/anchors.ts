// Finding a commented passage in a page again.
//
// A comment remembers its passage as text, with a little text before and
// after it, not as a position: positions break with the first edit above
// the passage. To find it, the page's text is searched for the passage. If
// it occurs more than once, the occurrence whose surroundings match best
// wins. Whitespace is ignored, because the same text can be laid out with
// different line breaks and spaces. If the passage is no longer there, the
// comment is shown as being about text that has changed.

export interface Anchor {
  quote: string
  prefix: string
  suffix: string
}

/** Text without whitespace, and for each character kept, where it was. */
function squeeze(text: string): { s: string; at: number[] } {
  let s = ''
  const at: number[] = []
  for (let i = 0; i < text.length; i++) {
    if (!/\s/.test(text[i])) {
      s += text[i]
      at.push(i)
    }
  }
  return { s, at }
}

const strip = (t: string) => t.replace(/\s+/g, '')

function commonSuffix(a: string, b: string) {
  let n = 0
  while (n < a.length && n < b.length && a[a.length - 1 - n] === b[b.length - 1 - n]) n++
  return n
}

function commonPrefix(a: string, b: string) {
  let n = 0
  while (n < a.length && n < b.length && a[n] === b[n]) n++
  return n
}

/**
 * Where the passage is in text, as [start, end) offsets into text, or null
 * if it is not there.
 */
export function findAnchor(text: string, anchor: Anchor): { start: number; end: number } | null {
  const quote = strip(anchor.quote)
  if (!quote) return null
  const { s, at } = squeeze(text)
  const prefix = strip(anchor.prefix)
  const suffix = strip(anchor.suffix)
  let best = -1
  let bestScore = -1
  for (let i = s.indexOf(quote); i >= 0; i = s.indexOf(quote, i + 1)) {
    const score = commonSuffix(s.slice(Math.max(0, i - prefix.length), i), prefix) + commonPrefix(s.slice(i + quote.length, i + quote.length + suffix.length), suffix)
    if (score > bestScore) {
      best = i
      bestScore = score
    }
  }
  if (best < 0) return null
  return { start: at[best], end: at[best + quote.length - 1] + 1 }
}

/** The passage a selection covers, and the text around it, for a new comment. */
export function anchorAt(text: string, start: number, end: number, context = 48): Anchor {
  return { quote: text.slice(start, end), prefix: text.slice(Math.max(0, start - context), start), suffix: text.slice(end, end + context) }
}

// ---- the DOM side ----------------------------------------------------------------------

function textNodes(root: Node): Text[] {
  const out: Text[] = []
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let n = walker.nextNode(); n; n = walker.nextNode()) out.push(n as Text)
  return out
}

/** The text of an element, the same way Range.toString counts it. */
export const textOf = (root: Node) => textNodes(root).map(n => n.data).join('')

/** The offset in textOf(root) of a point in the DOM. */
export function offsetOf(root: Node, node: Node, offset: number): number {
  const range = document.createRange()
  range.setStart(root, 0)
  range.setEnd(node, offset)
  return range.toString().length
}

/** A DOM range over [start, end) of textOf(root). */
export function rangeOf(root: Node, start: number, end: number): Range | null {
  const range = document.createRange()
  let pos = 0
  let started = false
  for (const n of textNodes(root)) {
    const next = pos + n.data.length
    if (!started && start < next) {
      range.setStart(n, start - pos)
      started = true
    }
    if (started && end <= next) {
      range.setEnd(n, end - pos)
      return range
    }
    pos = next
  }
  return null
}
