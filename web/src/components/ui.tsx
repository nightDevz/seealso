// Small shared pieces: dialogs, menus, notices, avatars, dates.
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { X } from 'lucide-react'
import { ApiError } from '../api'

// ---- notices ------------------------------------------------------------------

interface Notice {
  id: number
  text: string
  kind: 'info' | 'error'
}
let notices: Notice[] = []
let nextNotice = 1
const noticeListeners = new Set<() => void>()
const emit = () => noticeListeners.forEach(l => l())

/** Shows a short message at the bottom of the window. */
export function notify(text: string, kind: Notice['kind'] = 'info') {
  const id = nextNotice++
  notices = [...notices, { id, text, kind }]
  emit()
  setTimeout(
    () => {
      notices = notices.filter(n => n.id !== id)
      emit()
    },
    kind === 'error' ? 8000 : 4000,
  )
}

export const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error))
export const notifyError = (error: unknown) => notify(messageOf(error), 'error')
export const isStatus = (error: unknown, status: number): error is ApiError => error instanceof ApiError && error.status === status

export function Notices() {
  const list = useSyncExternalStore(
    l => {
      noticeListeners.add(l)
      return () => noticeListeners.delete(l)
    },
    () => notices,
  )
  return (
    <div className="notices" role="status" aria-live="polite">
      {list.map(n => (
        <div key={n.id} className={`notice notice-${n.kind}`}>
          {n.text}
        </div>
      ))}
    </div>
  )
}

// ---- dialogs ------------------------------------------------------------------

export function Modal({ title, onClose, children, wide }: { title: string; onClose(): void; children: ReactNode; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current!
    if (!dialog.open) dialog.showModal()
  }, [])
  return (
    <dialog
      ref={ref}
      className={`modal${wide ? ' modal-wide' : ''}`}
      onCancel={e => {
        e.preventDefault()
        onClose()
      }}
      onMouseDown={e => e.target === ref.current && onClose()}
    >
      <header className="modal-head">
        <h2>{title}</h2>
        <button type="button" className="icon-button" onClick={onClose} aria-label="Close">
          <X size={18} />
        </button>
      </header>
      {children}
    </dialog>
  )
}

interface PromptProps {
  title: string
  label: string
  initial?: string
  /** Text under the field. A function is given what has been typed so far. */
  hint?: ReactNode | ((value: string) => ReactNode)
  /** Shown above the field, for example where the new thing will go. */
  intro?: ReactNode
  action: string
  /** Values offered while typing. */
  suggestions?: string[]
  allowEmpty?: boolean
  onClose(): void
  /** Throw to keep the dialog open and show the message. */
  onSubmit(value: string): Promise<void> | void
}

/** Asks for one line of text. */
export function PromptDialog({ title, label, initial = '', hint, intro, action, suggestions, allowEmpty, onClose, onSubmit }: PromptProps) {
  const [value, setValue] = useState(initial)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const el = input.current!
    el.focus()
    // Select the name without the folder and the extension, the part people change.
    const start = initial.lastIndexOf('/') + 1
    const dot = initial.lastIndexOf('.')
    el.setSelectionRange(start, dot > start ? dot : initial.length)
  }, [initial])
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await onSubmit(value.trim())
      onClose()
    } catch (err) {
      setError(messageOf(err))
      setBusy(false)
    }
  }
  const shownHint = typeof hint === 'function' ? hint(value) : hint
  return (
    <Modal title={title} onClose={onClose}>
      <form onSubmit={submit} className="modal-body">
        {intro && <p className="modal-intro">{intro}</p>}
        <label className="field">
          <span>{label}</span>
          <input
            ref={input}
            value={value}
            onChange={e => setValue(e.target.value)}
            spellCheck={false}
            autoComplete="off"
            list={suggestions ? 'prompt-suggestions' : undefined}
          />
        </label>
        {suggestions && (
          <datalist id="prompt-suggestions">
            {suggestions.map(s => (
              <option key={s} value={s} />
            ))}
          </datalist>
        )}
        {shownHint && <p className="hint">{shownHint}</p>}
        {error && <p className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={busy || (!allowEmpty && !value.trim())}>
            {action}
          </button>
        </div>
      </form>
    </Modal>
  )
}

interface ConfirmProps {
  title: string
  children: ReactNode
  action: string
  danger?: boolean
  onClose(): void
  onConfirm(): Promise<void> | void
}

export function ConfirmDialog({ title, children, action, danger, onClose, onConfirm }: ConfirmProps) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const confirm = async () => {
    setBusy(true)
    try {
      await onConfirm()
      onClose()
    } catch (err) {
      setError(messageOf(err))
      setBusy(false)
    }
  }
  return (
    <Modal title={title} onClose={onClose}>
      <div className="modal-body">
        {children}
        {error && <p className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className={`button ${danger ? 'danger' : 'primary'}`} disabled={busy} onClick={confirm} autoFocus>
            {action}
          </button>
        </div>
      </div>
    </Modal>
  )
}

// ---- menus --------------------------------------------------------------------

export interface MenuItem {
  label: string
  icon?: ReactNode
  danger?: boolean
  /** Draws a line above this item. */
  divider?: boolean
  onSelect(): void
}

/**
 * A list of actions at a place on the screen: under a button, or where
 * someone right-clicked. Arrow keys move through it, Escape closes it.
 */
export function ContextMenu({ x, y, label, items, onClose }: { x: number; y: number; label: string; items: MenuItem[]; onClose(): void }) {
  const root = useRef<HTMLDivElement>(null)
  const [at, setAt] = useState({ left: x, top: y })
  // Keep the whole list on the screen.
  useLayoutEffect(() => {
    const box = root.current!.getBoundingClientRect()
    setAt({ left: Math.max(8, Math.min(x, innerWidth - box.width - 8)), top: Math.max(8, Math.min(y, innerHeight - box.height - 8)) })
    root.current!.querySelector<HTMLElement>('[role=menuitem]')?.focus()
  }, [x, y])
  useEffect(() => {
    const away = (e: Event) => !root.current?.contains(e.target as Node) && onClose()
    document.addEventListener('mousedown', away)
    document.addEventListener('scroll', onClose, true)
    window.addEventListener('resize', onClose)
    window.addEventListener('blur', onClose)
    return () => {
      document.removeEventListener('mousedown', away)
      document.removeEventListener('scroll', onClose, true)
      window.removeEventListener('resize', onClose)
      window.removeEventListener('blur', onClose)
    }
  }, [onClose])
  const keyDown = (e: ReactKeyboardEvent) => {
    const buttons = [...root.current!.querySelectorAll<HTMLElement>('[role=menuitem]')]
    const i = buttons.indexOf(document.activeElement as HTMLElement)
    if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      onClose()
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      buttons[(i + (e.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length]?.focus()
    }
  }
  return (
    <div ref={root} className="menu-list menu-floating" role="menu" aria-label={label} style={at} onKeyDown={keyDown} onContextMenu={e => e.preventDefault()}>
      {items.map(item => (
        <button
          key={item.label}
          type="button"
          role="menuitem"
          className={`${item.danger ? 'danger-text' : ''}${item.divider ? ' menu-divider' : ''}` || undefined}
          onClick={() => {
            onClose()
            item.onSelect()
          }}
        >
          {item.icon}
          {item.label}
        </button>
      ))}
    </div>
  )
}

/** A button that opens a small list of actions. */
export function Menu({ label, trigger, items, align = 'right' }: { label: string; trigger: ReactNode; items: MenuItem[]; align?: 'left' | 'right' }) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', close)
    document.addEventListener('keydown', close)
    return () => {
      document.removeEventListener('mousedown', close)
      document.removeEventListener('keydown', close)
    }
  }, [open])
  if (!items.length) return null
  return (
    <div className="menu" ref={root}>
      <button type="button" className="icon-button" aria-label={label} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        {trigger}
      </button>
      {open && (
        <div className={`menu-list menu-${align}`} role="menu">
          {items.map(item => (
            <button
              key={item.label}
              type="button"
              role="menuitem"
              className={item.danger ? 'danger-text' : undefined}
              onClick={() => {
                setOpen(false)
                item.onSelect()
              }}
            >
              {item.icon}
              {item.label}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}

// ---- people and dates ---------------------------------------------------------

const avatarColours = ['#1f4fd8', '#0f766e', '#b45309', '#9d174d', '#6d28d9', '#0e7490', '#4d7c0f', '#be123c']

/** The colour a person is shown in, everywhere: their avatar, their cursor in a shared page. */
export function avatarColour(name: string): string {
  let hash = 0
  for (const ch of name) hash = (hash * 31 + ch.charCodeAt(0)) >>> 0
  return avatarColours[hash % avatarColours.length]
}

export function Avatar({ name, editing, title }: { name: string; editing?: boolean; title?: string }) {
  const initials = name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map(part => part[0]!.toUpperCase())
    .join('')
  return (
    <span className={`avatar${editing ? ' avatar-editing' : ''}`} style={{ background: avatarColour(name) }} title={title ?? name}>
      {initials || '?'}
    </span>
  )
}

const relative = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })
const absolute = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

export function timeAgo(date: string): string {
  const seconds = (new Date(date).getTime() - Date.now()) / 1000
  const steps: [number, Intl.RelativeTimeFormatUnit][] = [
    [60, 'second'],
    [60, 'minute'],
    [24, 'hour'],
    [30, 'day'],
    [12, 'month'],
    [Infinity, 'year'],
  ]
  let value = seconds
  for (const [size, unit] of steps) {
    if (Math.abs(value) < size) return unit === 'second' && Math.abs(value) < 45 ? 'just now' : relative.format(Math.round(value), unit)
    value /= size
  }
  return ''
}

export function When({ date }: { date: string }) {
  return (
    <time dateTime={date} title={absolute.format(new Date(date))}>
      {timeAgo(date)}
    </time>
  )
}

export const shortCommit = (commit: string) => commit.slice(0, 7)

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10240 ? 1 : 0)} KB`
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

/** Saves what a URL serves, as the browser's own download. */
export function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.append(a)
  a.click()
  a.remove()
}
