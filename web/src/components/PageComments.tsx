// Comments on a page while reading it. Select some text and a "Comment"
// button appears; commented passages are highlighted, and clicking one opens
// its thread in the panel beside the page.
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { MessageSquare, MessageSquarePlus, X } from 'lucide-react'
import { createPortal } from 'react-dom'
import type { Thread } from '../api'
import { anchorAt, findAnchor, offsetOf, rangeOf, textOf, type Anchor } from '../markdown/anchors'
import { useLiveEvent, useWorkspace } from '../workspace'
import { CommentBox, ThreadView } from './comments'
import { notify } from './ui'
import { mentionPattern } from './mentions'

// The CSS Custom Highlight API marks text without changing the page's DOM,
// which React and the Markdown renderer own. Where it is missing, threads
// are still listed, only not marked in the text.
type HighlightRegistry = { set(name: string, h: unknown): void; delete(name: string): void }
const registry = (): HighlightRegistry | null => (typeof CSS !== 'undefined' && 'highlights' in CSS ? (CSS as unknown as { highlights: HighlightRegistry }).highlights : null)
const HighlightCtor = (globalThis as unknown as { Highlight?: new (...ranges: Range[]) => unknown }).Highlight

function caretOffset(root: HTMLElement, x: number, y: number): number | null {
  const doc = document as Document & {
    caretPositionFromPoint?(x: number, y: number): { offsetNode: Node; offset: number } | null
    caretRangeFromPoint?(x: number, y: number): Range | null
  }
  const pos = doc.caretPositionFromPoint?.(x, y)
  if (pos && root.contains(pos.offsetNode)) return offsetOf(root, pos.offsetNode, pos.offset)
  const r = doc.caretRangeFromPoint?.(x, y)
  if (r && root.contains(r.startContainer)) return offsetOf(root, r.startContainer, r.startOffset)
  return null
}

export function PageComments({
  path,
  commit,
  root,
  markers,
  open,
  focus,
  onOpen,
  onCount,
}: {
  path: string
  commit: string
  /** The rendered page, for passages; null for files that have no text to select. */
  root: RefObject<HTMLElement | null> | null
  /** An empty element beside the page, positioned with it, for the comment icons in the margin. */
  markers?: RefObject<HTMLElement | null>
  open: boolean
  /** A thread to show, from the address (#thread-…). */
  focus?: string
  onOpen(open: boolean): void
  onCount(open: number): void
}) {
  const { api } = useWorkspace()
  const [threads, setThreads] = useState<Thread[]>([])
  const [reload, setReload] = useState(0)
  const [active, setActive] = useState<string | null>(focus ?? null)
  const [pending, setPending] = useState<Anchor | 'page' | null>(null)
  const [showResolved, setShowResolved] = useState(false)
  const [button, setButton] = useState<{ x: number; y: number } | null>(null)
  const [layout, setLayout] = useState(0) // bumps when the page's text changes
  const panel = useRef<HTMLElement>(null)

  useEffect(() => {
    let cancelled = false
    api.threads({ path }).then(
      r => !cancelled && setThreads(r.threads),
      () => {},
    )
    return () => {
      cancelled = true
    }
  }, [api, path, reload])
  useLiveEvent(
    e => e.type === 'comments' && e.path === path,
    () => setReload(n => n + 1),
  )

  const openCount = threads.filter(t => t.status === 'open').length
  useEffect(() => onCount(openCount), [openCount, onCount])

  // The page's text changes as diagrams draw and when the page is saved elsewhere.
  useEffect(() => {
    const el = root?.current
    if (!el) return
    let timer: ReturnType<typeof setTimeout>
    const observer = new MutationObserver(() => {
      clearTimeout(timer)
      timer = setTimeout(() => setLayout(n => n + 1), 150)
    })
    observer.observe(el, { subtree: true, childList: true, characterData: true })
    return () => {
      observer.disconnect()
      clearTimeout(timer)
    }
  }, [root])

  // Where each thread's passage is now: offsets into the page's text, or null if it is gone.
  const anchors = useMemo(() => {
    const out = new Map<string, { start: number; end: number } | null>()
    const el = root?.current
    if (!el) return out
    const text = textOf(el)
    for (const t of threads) if (t.quote) out.set(t.id, findAnchor(text, t))
    return out
    // layout: recompute when the text changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [threads, root, layout])

  // Mark the passages.
  useLayoutEffect(() => {
    const reg = registry()
    const el = root?.current
    if (!reg || !HighlightCtor || !el) return
    const all: Range[] = []
    const current: Range[] = []
    for (const t of threads) {
      const at = anchors.get(t.id)
      if (!at || (t.status === 'resolved' && t.id !== active)) continue
      const r = rangeOf(el, at.start, at.end)
      if (!r) continue
      ;(t.id === active ? current : all).push(r)
    }
    if (pending && pending !== 'page') {
      const found = findAnchor(textOf(el), pending)
      const r = found && rangeOf(el, found.start, found.end)
      if (r) current.push(r)
    }
    reg.set('seealso-comment', new HighlightCtor(...all))
    reg.set('seealso-comment-active', new HighlightCtor(...current))
    return () => {
      reg.delete('seealso-comment')
      reg.delete('seealso-comment-active')
    }
  }, [threads, anchors, active, pending, root])

  // An icon in the margin beside each commented passage. Threads that start
  // on the same line share one, with their count.
  const [tick, setTick] = useState(0)
  const [slots, setSlots] = useState<{ top: number; ids: string[] }[]>([])
  useEffect(() => {
    const el = root?.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => setTick(n => n + 1)) // images loading, diagrams drawing, the window resized
    observer.observe(el)
    return () => observer.disconnect()
  }, [root])
  useLayoutEffect(() => {
    const el = root?.current
    const layer = markers?.current
    if (!el || !layer) return setSlots([])
    const origin = layer.getBoundingClientRect().top
    const found: { top: number; ids: string[] }[] = []
    for (const t of threads) {
      const at = anchors.get(t.id)
      if (!at || t.status !== 'open') continue
      const r = rangeOf(el, at.start, at.end)
      const first = r?.getClientRects()[0] ?? r?.getBoundingClientRect()
      if (!first || (first.width === 0 && first.height === 0)) continue // in a closed <details>, or not drawn
      const top = Math.round(first.top - origin + first.height / 2)
      const same = found.find(s => Math.abs(s.top - top) < 14)
      if (same) same.ids.push(t.id)
      else found.push({ top, ids: [t.id] })
    }
    found.sort((a, b) => a.top - b.top)
    setSlots(prev => (JSON.stringify(prev) === JSON.stringify(found) ? prev : found))
  }, [threads, anchors, root, markers, tick, open])

  // A thread asked for in the address.
  useEffect(() => {
    if (focus && threads.some(t => t.id === focus)) {
      setActive(focus)
      onOpen(true)
    }
  }, [focus, threads, onOpen])

  // Bring the chosen thread into view in the panel.
  useEffect(() => {
    if (open && active) document.getElementById(`thread-${active}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }, [open, active])

  // The "Comment" button over a selection in the page.
  useEffect(() => {
    const el = root?.current
    if (!el) return
    let timer: ReturnType<typeof setTimeout>
    const check = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        const sel = document.getSelection()
        if (!sel || sel.isCollapsed || sel.rangeCount === 0) return setButton(null)
        const range = sel.getRangeAt(0)
        if (!el.contains(range.commonAncestorContainer) || !range.toString().trim()) return setButton(null)
        const rects = range.getClientRects()
        const last = rects[rects.length - 1] ?? range.getBoundingClientRect()
        setButton({ x: last.right, y: last.bottom })
      }, 120)
    }
    document.addEventListener('selectionchange', check)
    return () => {
      document.removeEventListener('selectionchange', check)
      clearTimeout(timer)
    }
  }, [root])

  const startFromSelection = () => {
    const el = root?.current
    const sel = document.getSelection()
    if (!el || !sel || sel.rangeCount === 0) return
    const range = sel.getRangeAt(0)
    const start = offsetOf(el, range.startContainer, range.startOffset)
    const end = offsetOf(el, range.endContainer, range.endOffset)
    const anchor = anchorAt(textOf(el), start, end)
    if (anchor.quote.length > 2000) return notify('Select a shorter passage to comment on: at most 2,000 characters.', 'error')
    setPending(anchor)
    setActive(null)
    setButton(null)
    sel.removeAllRanges()
    onOpen(true)
  }

  // Clicking a marked passage opens its thread.
  useEffect(() => {
    const el = root?.current
    if (!el) return
    const click = (e: MouseEvent) => {
      if (!document.getSelection()?.isCollapsed || (e.target as HTMLElement).closest('a, button, input, textarea')) return
      const at = caretOffset(el, e.clientX, e.clientY)
      if (at === null) return
      const hit = threads.find(t => {
        const a = anchors.get(t.id)
        return a && t.status === 'open' && at >= a.start && at <= a.end
      })
      if (hit) {
        setActive(hit.id)
        setPending(null)
        onOpen(true)
      }
    }
    el.addEventListener('click', click)
    return () => el.removeEventListener('click', click)
  }, [root, threads, anchors, onOpen])

  const changed = useCallback((id: string, t: Thread | null) => {
    setThreads(list => (t ? list.map(x => (x.id === id ? t : x)) : list.filter(x => x.id !== id)))
  }, [])

  // In the order of the page; page-wide threads and those whose passage is gone come after.
  const ordered = useMemo(() => {
    const pos = (t: Thread) => anchors.get(t.id)?.start ?? Infinity
    return [...threads].sort((a, b) => pos(a) - pos(b) || a.created_at.localeCompare(b.created_at))
  }, [threads, anchors])
  const shown = ordered.filter(t => t.status === 'open' || showResolved || t.id === active)
  const resolvedCount = threads.length - openCount

  const layerEl = markers?.current
  const byId = new Map(threads.map(t => [t.id, t]))
  return (
    <>
      {layerEl &&
        createPortal(
          slots.map(slot => {
            const first = byId.get(slot.ids[0])
            const current = active !== null && slot.ids.includes(active)
            const label =
              slot.ids.length === 1 && first ? `Comment by ${first.comments[0]?.author ?? 'someone'}: ${first.comments[0]?.body.replace(mentionPattern, '@$1').slice(0, 80) ?? ''}` : `${slot.ids.length} comment threads here`
            return (
              <button
                key={slot.ids.join()}
                type="button"
                className={`comment-marker${current ? ' current' : ''}`}
                style={{ top: slot.top }}
                title={label}
                aria-label={label}
                onClick={() => {
                  // Again on the same icon: the next thread on that line.
                  const i = current ? (slot.ids.indexOf(active!) + 1) % slot.ids.length : 0
                  setActive(slot.ids[i])
                  setPending(null)
                  onOpen(true)
                }}
              >
                <MessageSquare size={14} />
                {slot.ids.length > 1 && <span className="comment-marker-count">{slot.ids.length}</span>}
              </button>
            )
          }),
          layerEl,
        )}
      {button && (
        <button
          type="button"
          className="button small primary selection-comment"
          style={{ left: Math.min(button.x, innerWidth - 120), top: button.y + 6 }}
          onMouseDown={e => e.preventDefault()}
          onClick={startFromSelection}
        >
          <MessageSquarePlus size={14} /> Comment
        </button>
      )}
      {open && (
        <aside className="comments-panel" aria-label="Comments" ref={panel}>
          <div className="comments-panel-head">
            <h2>Comments</h2>
            <button type="button" className="icon-button" aria-label="Close comments" onClick={() => onOpen(false)}>
              <X size={16} />
            </button>
          </div>
          {pending ? (
            <section className="thread thread-active thread-new">
              {pending !== 'page' && <blockquote className="thread-quote">{pending.quote.length > 160 ? `${pending.quote.slice(0, 160)}…` : pending.quote}</blockquote>}
              <CommentBox
                placeholder={pending === 'page' ? 'Comment on this page' : 'Comment on this passage'}
                action="Comment"
                autoFocus
                onCancel={() => setPending(null)}
                onSubmit={async body => {
                  const { thread } = await api.createThread(pending === 'page' ? { path, commit, body } : { path, commit, body, ...pending })
                  setThreads(list => [...list, thread])
                  setPending(null)
                  setActive(thread.id)
                }}
              />
            </section>
          ) : (
            <p className="muted comments-hint">
              {root ? 'Select text in the page to comment on it, or ' : ''}
              <button type="button" className="link-button" onClick={() => setPending('page')}>
                {root ? 'comment on the whole page' : 'Comment on this file'}
              </button>
              .
            </p>
          )}
          {shown.map(t => (
            <ThreadView
              key={t.id}
              thread={t}
              active={t.id === active}
              orphaned={!!t.quote && !!root?.current && anchors.get(t.id) === null}
              onSelect={() => {
                setActive(t.id)
                const at = anchors.get(t.id)
                const el = root?.current
                const r = at && el ? rangeOf(el, at.start, at.end) : null
                r?.startContainer.parentElement?.scrollIntoView({ block: 'center', behavior: 'smooth' })
              }}
              onChanged={next => changed(t.id, next)}
            />
          ))}
          {threads.length === 0 && !pending && <p className="muted">No comments yet.</p>}
          {resolvedCount > 0 && (
            <button type="button" className="link-button comments-resolved" onClick={() => setShowResolved(!showResolved)}>
              {showResolved ? 'Hide resolved' : `Show ${resolvedCount} resolved`}
            </button>
          )}
        </aside>
      )}
    </>
  )
}
