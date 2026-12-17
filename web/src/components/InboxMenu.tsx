// What is waiting for you: proposals to review, and replies in threads you
// are part of. Shown in the top bar, kept current by the live channel.
import { useCallback, useEffect, useRef, useState } from 'react'
import { AtSign, Bell, GitPullRequestArrow, MessageSquare } from 'lucide-react'
import { mentionPattern } from './mentions'
import type { Inbox } from '../api'
import { Link, routes } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'
import { When } from './ui'

export function InboxMenu() {
  const { api, slug } = useWorkspace()
  const [inbox, setInbox] = useState<Inbox>({ reviews: [], threads: [] })
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)

  const load = useCallback(() => {
    api.inbox().then(setInbox, () => {})
  }, [api])
  useEffect(() => {
    load()
    window.addEventListener('focus', load)
    return () => window.removeEventListener('focus', load)
  }, [load])
  useLiveEvent(e => e.type === 'proposal' || e.type === 'comments', load)
  useEffect(() => {
    if (!open) return
    load()
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', close)
    document.addEventListener('keydown', close)
    return () => {
      document.removeEventListener('mousedown', close)
      document.removeEventListener('keydown', close)
    }
  }, [open, load])

  const count = inbox.reviews.length + inbox.threads.length
  return (
    <div className="menu inbox" ref={root}>
      <button
        type="button"
        className="icon-button"
        aria-label={count ? `Waiting for you: ${count}` : 'Nothing waiting for you'}
        title="Waiting for you"
        aria-haspopup="true"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <Bell size={18} />
        {count > 0 && <span className="count inbox-count">{count}</span>}
      </button>
      {open && (
        <div className="menu-list menu-right inbox-list" role="dialog" aria-label="Waiting for you">
          {count === 0 && <p className="muted inbox-empty">Nothing is waiting for you.</p>}
          {inbox.reviews.length > 0 && <h3>To review</h3>}
          {inbox.reviews.map(p => (
            <Link key={p.id} to={routes.proposal(slug, p.number)} className="inbox-item" onClick={() => setOpen(false)}>
              <GitPullRequestArrow size={15} />
              <span>
                <strong>{p.title}</strong>
                <small>
                  #{p.number} by {p.author} · <When date={p.created_at} />
                </small>
              </span>
            </Link>
          ))}
          {inbox.threads.length > 0 && <h3>Comments</h3>}
          {inbox.threads.map(t => (
            <Link
              key={t.id}
              to={t.proposal_number ? routes.proposal(slug, t.proposal_number) : routes.doc(slug, t.path, { hash: `thread-${t.id}` })}
              className="inbox-item"
              onClick={() => setOpen(false)}
            >
              {t.mentioned ? <AtSign size={15} /> : <MessageSquare size={15} />}
              <span>
                {t.mentioned && <em className="inbox-why">{t.mentioned_by || 'Someone'} mentioned you</em>}
                <strong>
                  {t.last_author}: {short(t.last_body)}
                </strong>
                <small>
                  {t.proposal_number ? `Proposal #${t.proposal_number}` : t.path} · <When date={t.last_at} />
                </small>
              </span>
            </Link>
          ))}
        </div>
      )}
    </div>
  )
}

/** A comment's start, with its mentions as plain @names. */
function short(body: string) {
  const text = body.replace(mentionPattern, '@$1')
  return text.length > 90 ? `${text.slice(0, 90)}…` : text
}
