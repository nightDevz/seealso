// Jump to a page by name: Cmd+K (Ctrl+K) anywhere in a workspace. Typing
// matches page titles and paths at once, from the list the navigation already
// has, and a moment later adds pages whose text matches, from the server.
// With nothing typed, the pages opened most recently are offered.
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { FileText, Search } from 'lucide-react'
import type { SearchHit, TreeEntry } from '../api'
import { titleFromPath } from '../paths'
import { navigate, routes, useLocation } from '../router'
import { useWorkspace } from '../workspace'
import { Snippet } from './Shell'

const recentKey = (slug: string) => `seealso.recent.${slug}`
const recentMax = 8

function readRecent(slug: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(recentKey(slug)) ?? '[]')
    return Array.isArray(v) ? v.filter(x => typeof x === 'string') : []
  } catch {
    return []
  }
}

/** Remembers the pages this person opens, for the switcher's empty state. */
export function useRecentPages(slug: string) {
  const { pathname } = useLocation()
  useEffect(() => {
    const m = /^\/w\/[^/]+\/doc\/(.+)$/.exec(pathname)
    if (!m) return
    const path = m[1]
    const next = [path, ...readRecent(slug).filter(p => p !== path)].slice(0, recentMax)
    localStorage.setItem(recentKey(slug), JSON.stringify(next))
  }, [pathname, slug])
}

interface Row {
  path: string
  title: string
  why?: string // a snippet, for a match in the text
}

/** How well a page matches the words typed: higher is better, 0 is no match. */
function score(entry: TreeEntry, words: string[]): number {
  const title = (entry.title || titleFromPath(entry.path)).toLowerCase()
  const path = entry.path.toLowerCase()
  let total = 0
  for (const w of words) {
    if (title.startsWith(w)) total += 4
    else if (title.split(/[\s/-]+/).some(part => part.startsWith(w))) total += 3
    else if (title.includes(w)) total += 2
    else if (path.includes(w)) total += 1
    else if (subsequence(title, w)) total += 0.5
    else return 0
  }
  return total + (entry.kind === 'markdown' ? 0.25 : 0) - entry.path.length / 1000
}

function subsequence(text: string, word: string) {
  let i = 0
  for (const ch of text) if (ch === word[i] && ++i === word.length) return true
  return false
}

export function QuickSwitcher({ onClose }: { onClose(): void }) {
  const { slug, api, entries } = useWorkspace()
  const [q, setQ] = useState('')
  const [textHits, setTextHits] = useState<SearchHit[]>([])
  const [selected, setSelected] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const byPath = useMemo(() => new Map(entries.map(e => [e.path, e])), [entries])
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean)

  const pages: Row[] = useMemo(() => {
    if (words.length === 0) {
      return readRecent(slug)
        .filter(p => byPath.has(p))
        .map(p => ({ path: p, title: byPath.get(p)!.title || titleFromPath(p) }))
    }
    return entries
      .map(e => ({ e, s: score(e, words) }))
      .filter(x => x.s > 0)
      .sort((a, b) => b.s - a.s)
      .slice(0, 8)
      .map(({ e }) => ({ path: e.path, title: e.title || titleFromPath(e.path) }))
    // words is derived from q
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q, entries, slug, byPath])

  useEffect(() => {
    const text = q.trim()
    if (!text) return setTextHits([])
    let cancelled = false
    const timer = setTimeout(() => {
      api.search(text, 6).then(
        r => !cancelled && setTextHits(r.hits ?? []),
        () => !cancelled && setTextHits([]),
      )
    }, 150)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [q, api])

  const inText: Row[] = textHits.filter(h => !pages.some(p => p.path === h.path)).map(h => ({ path: h.path, title: h.title, why: h.snippet }))
  const rows = [...pages, ...inText]
  const searchRow = q.trim() ? 1 : 0 // "Search everywhere" at the end
  const count = rows.length + searchRow

  useEffect(() => setSelected(0), [q])
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' })
  }, [selected])

  const go = (i: number) => {
    onClose()
    if (i < rows.length) navigate(routes.doc(slug, rows[i].path))
    else navigate(routes.search(slug, q.trim()))
  }
  const keyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') onClose()
    else if (e.key === 'ArrowDown' && count) {
      e.preventDefault()
      setSelected((selected + 1) % count)
    } else if (e.key === 'ArrowUp' && count) {
      e.preventDefault()
      setSelected((selected - 1 + count) % count)
    } else if (e.key === 'Enter' && count) {
      e.preventDefault()
      go(selected)
    }
  }

  const item = (i: number, content: React.ReactNode, key: string) => (
    <div
      key={key}
      role="option"
      aria-selected={i === selected}
      className={`switcher-item${i === selected ? ' selected' : ''}`}
      onMouseEnter={() => setSelected(i)}
      onMouseDown={e => {
        e.preventDefault()
        go(i)
      }}
    >
      {content}
    </div>
  )

  return (
    <div className="switcher-backdrop" onMouseDown={e => e.target === e.currentTarget && onClose()}>
      <div className="switcher" role="dialog" aria-label="Go to a page">
        <div className="switcher-input">
          <Search size={17} />
          <input
            ref={input}
            value={q}
            onChange={e => setQ(e.target.value)}
            onKeyDown={keyDown}
            placeholder="Go to a page…"
            aria-label="Go to a page"
            aria-controls="switcher-list"
            autoFocus
            autoComplete="off"
            spellCheck={false}
          />
          <kbd>esc</kbd>
        </div>
        <div className="switcher-list" id="switcher-list" role="listbox" ref={list}>
          {words.length === 0 && pages.length > 0 && <h3>Recent</h3>}
          {words.length === 0 && pages.length === 0 && <p className="muted switcher-hint">Type part of a page’s name. Pages you open appear here.</p>}
          {words.length > 0 && pages.length === 0 && inText.length === 0 && <p className="muted switcher-hint">No page is called that.</p>}
          {pages.map((p, i) =>
            item(
              i,
              <>
                <FileText size={15} />
                <span>
                  <strong>{p.title}</strong>
                  <small>{p.path}</small>
                </span>
              </>,
              p.path,
            ),
          )}
          {inText.length > 0 && <h3>In the text</h3>}
          {inText.map((p, k) =>
            item(
              pages.length + k,
              <>
                <FileText size={15} />
                <span>
                  <strong>{p.title}</strong>
                  <small>
                    <Snippet text={p.why ?? ''} />
                  </small>
                </span>
              </>,
              `text-${p.path}`,
            ),
          )}
          {searchRow > 0 &&
            item(
              rows.length,
              <>
                <Search size={15} />
                <span>
                  <strong>Search everywhere for “{q.trim()}”</strong>
                </span>
              </>,
              'search',
            )}
        </div>
      </div>
    </div>
  )
}
