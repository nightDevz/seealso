import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'

// The sidebar's width, chosen by dragging its edge, is kept per browser.
const key = 'seealso.sidebarWidth'
export const defaultSidebarWidth = 276
const minWidth = 200
const maxWidth = () => Math.max(minWidth, Math.min(720, Math.round(window.innerWidth * 0.6)))
const clamp = (w: number) => Math.round(Math.min(maxWidth(), Math.max(minWidth, w)))

/** The stored width, or the default. */
export function useSidebarWidth() {
  const [width, setWidth] = useState(() => {
    const stored = Number(localStorage.getItem(key))
    return stored ? clamp(stored) : defaultSidebarWidth
  })
  const save = (w: number) => {
    const next = clamp(w)
    setWidth(next)
    if (next === defaultSidebarWidth) localStorage.removeItem(key)
    else localStorage.setItem(key, String(next))
  }
  // A smaller window may no longer fit the stored width.
  useEffect(() => {
    const fit = () => setWidth(w => clamp(w))
    window.addEventListener('resize', fit)
    return () => window.removeEventListener('resize', fit)
  }, [])
  return [width, save] as const
}

/**
 * The handle on the sidebar's right edge: drag it, use the arrow keys when it
 * has focus, or double-click it to go back to the default width.
 */
export function SidebarResizer({ width, onChange }: { width: number; onChange: (width: number) => void }) {
  const drag = useRef<{ startX: number; startWidth: number; body: HTMLElement } | null>(null)
  const [dragging, setDragging] = useState(false)

  const start = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    const body = e.currentTarget.parentElement
    if (!body) return
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { startX: e.clientX, startWidth: width, body }
    setDragging(true)
  }
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    // While dragging only the CSS variable changes, so nothing re-renders.
    d.body.style.setProperty('--sidebar-width', `${clamp(d.startWidth + e.clientX - d.startX)}px`)
  }
  const end = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    drag.current = null
    setDragging(false)
    // Leave the dragged width in place; React writes the same value when it re-renders.
    const next = clamp(d.startWidth + e.clientX - d.startX)
    d.body.style.setProperty('--sidebar-width', `${next}px`)
    onChange(next)
  }
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 64 : 16
    if (e.key === 'ArrowLeft') onChange(width - step)
    else if (e.key === 'ArrowRight') onChange(width + step)
    else if (e.key === 'Home') onChange(minWidth)
    else if (e.key === 'End') onChange(maxWidth())
    else if (e.key === 'Enter') onChange(defaultSidebarWidth)
    else return
    e.preventDefault()
  }

  // Keep the resize cursor and stop text selection anywhere on the page while dragging.
  useEffect(() => {
    if (!dragging) return
    document.documentElement.classList.add('resizing-sidebar')
    return () => document.documentElement.classList.remove('resizing-sidebar')
  }, [dragging])

  return (
    <div
      className={`sidebar-resizer${dragging ? ' active' : ''}`}
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize the list of pages"
      aria-valuemin={minWidth}
      aria-valuemax={maxWidth()}
      aria-valuenow={width}
      tabIndex={0}
      title="Drag to resize. Double-click to reset."
      onPointerDown={start}
      onPointerMove={move}
      onPointerUp={end}
      onPointerCancel={end}
      onDoubleClick={() => onChange(defaultSidebarWidth)}
      onKeyDown={onKey}
    />
  )
}

// The Scratchpad's share of the sidebar's height, chosen by dragging its top edge.
const scratchKey = 'seealso.scratchHeight'
export const defaultScratchShare = 0.45
const minShare = 0.12
const maxShare = 0.85
const clampShare = (s: number) => Math.round(Math.min(maxShare, Math.max(minShare, s)) * 1000) / 1000

/** The stored share of the sidebar's height for the Scratchpad, or the default. */
export function useScratchShare() {
  const [share, setShare] = useState(() => {
    const stored = Number(localStorage.getItem(scratchKey))
    return stored ? clampShare(stored) : defaultScratchShare
  })
  const save = (s: number) => {
    const next = clampShare(s)
    setShare(next)
    if (next === defaultScratchShare) localStorage.removeItem(scratchKey)
    else localStorage.setItem(scratchKey, String(next))
  }
  return [share, save] as const
}

/**
 * The handle on the Scratchpad section's top edge: drag it up or down, use the
 * arrow keys when it has focus, or double-click it to go back to the default.
 */
export function ScratchResizer({ share, onChange }: { share: number; onChange: (share: number) => void }) {
  const drag = useRef<{ section: HTMLElement; sidebar: DOMRect } | null>(null)
  const [dragging, setDragging] = useState(false)
  const shareAt = (y: number, box: DOMRect) => clampShare((box.bottom - y) / box.height)

  const start = (e: PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    const section = e.currentTarget.parentElement
    const sidebar = section?.parentElement
    if (!section || !sidebar) return
    e.preventDefault()
    e.currentTarget.setPointerCapture(e.pointerId)
    drag.current = { section, sidebar: sidebar.getBoundingClientRect() }
    setDragging(true)
  }
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    d.section.style.height = `${shareAt(e.clientY, d.sidebar) * 100}%`
  }
  const end = (e: PointerEvent<HTMLDivElement>) => {
    const d = drag.current
    if (!d) return
    drag.current = null
    setDragging(false)
    const next = shareAt(e.clientY, d.sidebar)
    d.section.style.height = `${next * 100}%`
    onChange(next)
  }
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 0.15 : 0.05
    if (e.key === 'ArrowUp') onChange(share + step)
    else if (e.key === 'ArrowDown') onChange(share - step)
    else if (e.key === 'Home') onChange(maxShare)
    else if (e.key === 'End') onChange(minShare)
    else if (e.key === 'Enter') onChange(defaultScratchShare)
    else return
    e.preventDefault()
  }

  useEffect(() => {
    if (!dragging) return
    document.documentElement.classList.add('resizing-scratch')
    return () => document.documentElement.classList.remove('resizing-scratch')
  }, [dragging])

  return (
    <div
      className={`scratch-resizer${dragging ? ' active' : ''}`}
      role="separator"
      aria-orientation="horizontal"
      aria-label="Resize the Scratchpad"
      aria-valuemin={Math.round(minShare * 100)}
      aria-valuemax={Math.round(maxShare * 100)}
      aria-valuenow={Math.round(share * 100)}
      tabIndex={0}
      title="Drag to resize. Double-click to reset."
      onPointerDown={start}
      onPointerMove={move}
      onPointerUp={end}
      onPointerCancel={end}
      onDoubleClick={() => onChange(defaultScratchShare)}
      onKeyDown={onKey}
    />
  )
}
