// @mentions in comments. A comment's text keeps a mention as @[Name](user id);
// the comment box shows only @Name and remembers who each name is.
import type { Mentionable } from '../api'

export const mentionPattern = /@\[([^[\]\n]{1,200})\]\(([0-9a-fA-F-]{36})\)/g

/** Picked names in the box, and who they are. */
export type Picked = Map<string, string>

/** The stored text as the box shows it, and who its names are. */
export function fromTokens(body: string): { text: string; picked: Picked } {
  const picked: Picked = new Map()
  const text = body.replace(mentionPattern, (_, name: string, id: string) => {
    picked.set(name, id)
    return `@${name}`
  })
  return { text, picked }
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** The box's text with its picked names made mentions again. Longer names first, so "Ana Cruz" wins over "Ana". */
export function toTokens(text: string, picked: Picked): string {
  let out = text
  for (const [name, id] of [...picked].sort((a, b) => b[0].length - a[0].length)) {
    out = out.replace(new RegExp(`(^|[^\\p{L}\\p{N}_\\]])@${escape(name)}(?![\\p{L}\\p{N}_])`, 'gu'), `$1@[${name}](${id})`)
  }
  return out
}

/** What is typed after an @ just before the caret, if the caret is in a mention being written. */
export function mentionQuery(text: string, caret: number): { start: number; query: string } | null {
  const m = /(^|\s)@([^\s@]{0,40})$/.exec(text.slice(0, caret))
  return m ? { start: caret - m[2].length - 1, query: m[2] } : null
}

/** The people whose name or email matches what was typed after @. */
export function suggest(people: Mentionable[], query: string, self: string, limit = 6): Mentionable[] {
  const q = query.toLowerCase()
  return people
    .filter(p => p.id !== self)
    .filter(p => !q || p.email.toLowerCase().startsWith(q) || p.name.toLowerCase().split(/\s+/).some(w => w.startsWith(q)) || p.name.toLowerCase().startsWith(q))
    .slice(0, limit)
}

/** The name as it can stand in a mention. */
export const mentionName = (p: Mentionable) => p.name.replace(/[[\]\n\r]/g, '').trim() || p.email

// Who can be mentioned, fetched once per workspace while the page is open.
const cache = new Map<string, Promise<Mentionable[]>>()
export function loadMentionable(slug: string, fetch: () => Promise<{ people: Mentionable[] }>): Promise<Mentionable[]> {
  let p = cache.get(slug)
  if (!p) {
    p = fetch().then(
      r => r.people,
      e => {
        cache.delete(slug)
        throw e
      },
    )
    cache.set(slug, p)
  }
  return p
}
