// Comment threads: the conversation itself, shared by pages and proposals.
import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Check, MoreHorizontal, Pencil, RotateCcw, Trash2 } from 'lucide-react'
import type { Comment, Mentionable, Thread } from '../api'
import { useWorkspace } from '../workspace'
import { Avatar, ConfirmDialog, Menu, notifyError, When } from './ui'
import { fromTokens, loadMentionable, mentionName, mentionPattern, mentionQuery, suggest, toTokens, type Picked } from './mentions'

/**
 * A text box that sends with the button, or with Cmd/Ctrl+Enter. Typing @
 * offers the people who can open the workspace, to mention one.
 */
export function CommentBox({
  placeholder,
  action,
  initial = '',
  autoFocus,
  onSubmit,
  onCancel,
}: {
  placeholder: string
  action: string
  initial?: string
  autoFocus?: boolean
  onSubmit(body: string): Promise<void>
  onCancel?(): void
}) {
  const { api, slug, user } = useWorkspace()
  const [start] = useState(() => fromTokens(initial))
  const picked = useRef<Picked>(start.picked)
  const [body, setBody] = useState(start.text)
  const [busy, setBusy] = useState(false)
  const box = useRef<HTMLTextAreaElement>(null)
  const [people, setPeople] = useState<Mentionable[]>([])
  const [typing, setTyping] = useState<{ start: number; query: string } | null>(null)
  const [choice, setChoice] = useState(0)
  const listId = useId()
  const options = typing ? suggest(people, typing.query, user.id) : []
  const open = options.length > 0

  useEffect(() => {
    if (typing && people.length === 0) loadMentionable(slug, api.mentionable).then(setPeople, () => {})
  }, [typing, people.length, slug, api])

  const look = (el: HTMLTextAreaElement) => {
    const t = el.selectionStart === el.selectionEnd ? mentionQuery(el.value, el.selectionStart) : null
    setTyping(t)
    if (t?.query !== typing?.query) setChoice(0)
  }
  const pick = (p: Mentionable) => {
    if (!typing) return
    const name = mentionName(p)
    picked.current.set(name, p.id)
    const caret = typing.start + 1 + typing.query.length
    const next = `${body.slice(0, typing.start)}@${name} ${body.slice(caret)}`
    setBody(next)
    setTyping(null)
    const at = typing.start + name.length + 2
    requestAnimationFrame(() => {
      box.current?.focus()
      box.current?.setSelectionRange(at, at)
    })
  }
  const send = async () => {
    if (!body.trim() || busy) return
    setBusy(true)
    try {
      await onSubmit(toTokens(body, picked.current))
      setBody('')
      picked.current = new Map()
    } catch (e) {
      notifyError(e)
    } finally {
      setBusy(false)
    }
  }
  const key = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        setChoice(c => (c + (e.key === 'ArrowDown' ? 1 : options.length - 1)) % options.length)
        return
      }
      if ((e.key === 'Enter' && !e.metaKey && !e.ctrlKey) || e.key === 'Tab') {
        e.preventDefault()
        pick(options[Math.min(choice, options.length - 1)])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setTyping(null)
        return
      }
    }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
      e.preventDefault()
      send()
    } else if (e.key === 'Escape' && onCancel) {
      e.preventDefault()
      onCancel()
    }
  }
  return (
    <div className="comment-box">
      <textarea
        ref={box}
        value={body}
        onChange={e => {
          setBody(e.target.value)
          look(e.target)
        }}
        onKeyDown={key}
        onKeyUp={e => !['ArrowDown', 'ArrowUp', 'Enter', 'Tab', 'Escape'].includes(e.key) && look(e.currentTarget)}
        onClick={e => look(e.currentTarget)}
        onBlur={() => setTimeout(() => setTyping(null), 150)}
        placeholder={placeholder}
        rows={2}
        autoFocus={autoFocus}
        maxLength={10000}
        aria-label={placeholder}
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open ? `${listId}-${choice}` : undefined}
      />
      {open && (
        <ul className="mention-list" id={listId} role="listbox" aria-label="Mention someone">
          {options.map((p, i) => (
            <li
              key={p.id}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === choice}
              className={i === choice ? 'active' : undefined}
              onMouseDown={e => {
                e.preventDefault()
                pick(p)
              }}
              onMouseEnter={() => setChoice(i)}
            >
              <Avatar name={p.name} />
              <span>
                <strong>{p.name}</strong>
                <small>{p.email}</small>
              </span>
            </li>
          ))}
        </ul>
      )}
      <div className="comment-box-actions">
        <span className="comment-box-hint muted">Type @ to mention someone</span>
        {onCancel && (
          <button type="button" className="button small quiet" onClick={onCancel} disabled={busy}>
            Cancel
          </button>
        )}
        <button type="button" className="button small primary" onClick={send} disabled={busy || !body.trim()}>
          {action}
        </button>
      </div>
    </div>
  )
}

/** Plain text with its addresses made links. */
function linked(text: string, key: string): ReactNode[] {
  const parts: ReactNode[] = []
  const re = /\bhttps?:\/\/[^\s<>"]+[^\s<>".,;:!?)\]]/g
  let last = 0
  for (const m of text.matchAll(re)) {
    parts.push(text.slice(last, m.index))
    parts.push(
      <a key={`${key}-${m.index}`} href={m[0]} target="_blank" rel="noreferrer noopener">
        {m[0]}
      </a>,
    )
    last = m.index! + m[0].length
  }
  parts.push(text.slice(last))
  return parts
}

/** Comment text: plain text, with its line breaks. Addresses become links; mentions are marked. */
export function Body({ text }: { text: string }) {
  const { user } = useWorkspace()
  const parts: ReactNode[] = []
  let last = 0
  for (const m of text.matchAll(mentionPattern)) {
    parts.push(...linked(text.slice(last, m.index), `t${last}`))
    const me = m[2].toLowerCase() === user.id.toLowerCase()
    parts.push(
      <span key={`m${m.index}`} className={`mention${me ? ' mention-me' : ''}`} title={me ? 'You' : m[1]}>
        @{m[1]}
      </span>,
    )
    last = m.index! + m[0].length
  }
  parts.push(...linked(text.slice(last), `t${last}`))
  return <p className="comment-body">{parts}</p>
}

function CommentItem({ comment, first, onChanged }: { comment: Comment; first: boolean; onChanged(t: Thread | null): void }) {
  const { api, user, isAdmin } = useWorkspace()
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const mine = comment.author_id === user.id
  const items = [
    ...(mine ? [{ label: 'Edit', icon: <Pencil size={14} />, onSelect: () => setEditing(true) }] : []),
    ...(mine || isAdmin ? [{ label: first ? 'Delete thread' : 'Delete', icon: <Trash2 size={14} />, danger: true, onSelect: () => setDeleting(true) }] : []),
  ]
  return (
    <li className="comment" id={`comment-${comment.id}`}>
      <div className="comment-head">
        <Avatar name={comment.author} />
        <strong>{comment.author}</strong>
        <span className="muted">
          <When date={comment.created_at} />
          {comment.edited_at && ' · edited'}
        </span>
        {items.length > 0 && <Menu label={`Actions for ${comment.author}’s comment`} trigger={<MoreHorizontal size={15} />} items={items} />}
      </div>
      {editing ? (
        <CommentBox
          placeholder="Comment"
          action="Save"
          initial={comment.body}
          autoFocus
          onCancel={() => setEditing(false)}
          onSubmit={async body => {
            onChanged((await api.editComment(comment.id, body)).thread)
            setEditing(false)
          }}
        />
      ) : (
        <Body text={comment.body} />
      )}
      {deleting && (
        <ConfirmDialog
          title={first ? 'Delete this thread?' : 'Delete this comment?'}
          action="Delete"
          danger
          onClose={() => setDeleting(false)}
          onConfirm={async () => onChanged((await api.deleteComment(comment.id)).thread)}
        >
          <p>{first ? 'The comment and the whole thread will be removed.' : 'The comment will be removed.'} This cannot be undone.</p>
        </ConfirmDialog>
      )}
    </li>
  )
}

/**
 * One thread: what it is about, its comments, a reply box and resolving.
 * onChanged gets the thread as it is now, or null once it is deleted.
 */
export function ThreadView({
  thread,
  active,
  orphaned,
  onSelect,
  onChanged,
}: {
  thread: Thread
  active?: boolean
  /** The passage is no longer in the page. */
  orphaned?: boolean
  onSelect?(): void
  onChanged(t: Thread | null): void
}) {
  const { api, canEdit, user } = useWorkspace()
  const [replying, setReplying] = useState(false)
  const resolved = thread.status === 'resolved'
  const canResolve = canEdit || thread.comments[0]?.author_id === user.id
  return (
    <section
      className={`thread${active ? ' thread-active' : ''}${resolved ? ' thread-resolved' : ''}${thread.unread ? ' thread-unread' : ''}`}
      id={`thread-${thread.id}`}
      onClick={onSelect}
      aria-label={`Comments by ${thread.comments[0]?.author ?? 'someone'}`}
    >
      {thread.quote && (
        <blockquote className="thread-quote" title={orphaned ? 'This passage is no longer in the page' : undefined}>
          {orphaned && <span className="tag">changed</span>} {thread.quote.length > 160 ? `${thread.quote.slice(0, 160)}…` : thread.quote}
        </blockquote>
      )}
      <ul className="comments">
        {thread.comments.map((c, i) => (
          <CommentItem key={c.id} comment={c} first={i === 0} onChanged={onChanged} />
        ))}
      </ul>
      {resolved && (
        <p className="muted thread-status">
          <Check size={13} /> Resolved{thread.resolved_by ? ` by ${thread.resolved_by}` : ''}
          {thread.resolved_at && (
            <>
              {' '}
              <When date={thread.resolved_at} />
            </>
          )}
        </p>
      )}
      {replying ? (
        <CommentBox
          placeholder="Reply"
          action="Reply"
          autoFocus
          onCancel={() => setReplying(false)}
          onSubmit={async body => {
            onChanged((await api.reply(thread.id, body)).thread)
            setReplying(false)
          }}
        />
      ) : (
        <div className="thread-actions">
          <button type="button" className="button small quiet" onClick={() => setReplying(true)}>
            Reply
          </button>
          {canResolve && (
            <button
              type="button"
              className="button small quiet"
              onClick={async e => {
                e.stopPropagation()
                try {
                  onChanged((await api.resolveThread(thread.id, !resolved)).thread)
                } catch (err) {
                  notifyError(err)
                }
              }}
            >
              {resolved ? (
                <>
                  <RotateCcw size={13} /> Reopen
                </>
              ) : (
                <>
                  <Check size={13} /> Resolve
                </>
              )}
            </button>
          )}
        </div>
      )}
    </section>
  )
}
