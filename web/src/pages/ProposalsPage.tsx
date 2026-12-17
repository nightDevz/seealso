// Proposals: changes that wait for a person to look at them before they
// become part of the workspace. People propose changes to folders that need
// review; agents with a limited token always work this way. Reviewers
// approve or ask for changes; once every reviewed path is approved, the
// proposal can be accepted.
import { useEffect, useState } from 'react'
import { Bot, Check, CircleDot, GitPullRequestArrow, MessageSquareWarning, Pencil, X } from 'lucide-react'
import { ApiError, type DiffResult, type PathChange, type Proposal, type ReviewState, type Thread } from '../api'
import { CommentBox, ThreadView } from '../components/comments'
import { Diff } from '../components/Diff'
import { ConfirmDialog, messageOf, notify, notifyError, When } from '../components/ui'
import { Link, navigate, routes } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'

const statusWords: Record<string, string> = { A: 'added', M: 'changed', D: 'deleted', R: 'moved' }

function ChangedFile({ proposal, change, editable }: { proposal: Proposal; change: PathChange; editable: boolean }) {
  const { api, slug } = useWorkspace()
  const [diff, setDiff] = useState<DiffResult | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    // Never show the previous version's diff while the new one loads: a reviewer could approve what they have not seen.
    setDiff(null)
    setError('')
    api.diff(change.path, proposal.head, proposal.base).then(
      d => !cancelled && setDiff(d),
      e => !cancelled && setError(messageOf(e)),
    )
    return () => {
      cancelled = true
    }
  }, [api, change.path, proposal.head, proposal.base])
  return (
    <section className="changed-file">
      <h3>
        <code>{change.path}</code> <span className={`tag tag-${change.status[0]}`}>{statusWords[change.status[0]] ?? change.status}</span>
        {editable && change.status[0] !== 'D' && diff && !diff.binary && (
          <Link to={routes.edit(slug, change.path, proposal.number)} className="button small quiet changed-file-edit">
            <Pencil size={13} /> Edit
          </Link>
        )}
      </h3>
      {error ? <p className="form-error">{error}</p> : diff ? <Diff diff={diff} /> : <p className="diff-empty">Loading…</p>}
    </section>
  )
}

/** A review or accept refused because the proposal has a version the person has not seen. */
const changedUnderneath = (e: unknown) => e instanceof ApiError && e.code === 'proposal_changed'

function ProposalDetail({ id }: { id: string }) {
  const ws = useWorkspace()
  const { slug, api } = ws
  const [proposal, setProposal] = useState<Proposal | null>(null)
  const [review, setReview] = useState<ReviewState | null>(null)
  const [threads, setThreads] = useState<Thread[]>([])
  const [error, setError] = useState('')
  const [confirm, setConfirm] = useState<'merge' | 'discard' | null>(null)
  const [reload, setReload] = useState(0)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let cancelled = false
    api.proposal(id).then(
      r => !cancelled && (setProposal(r.proposal), setReview(r.review)),
      e => !cancelled && setError(messageOf(e)),
    )
    api.threads({ proposal: id }).then(
      r => !cancelled && setThreads(r.threads),
      () => {},
    )
    return () => {
      cancelled = true
    }
  }, [api, id, reload])
  useLiveEvent(e => e.type === 'proposal' || (e.type === 'comments' && !!e.path?.startsWith('proposal:')), () => setReload(n => n + 1))
  useEffect(() => {
    document.title = `${proposal ? `Proposal ${proposal.number}: ${proposal.title}` : 'Proposal'} · ${ws.workspace.name}`
  }, [proposal, ws.workspace.name])

  if (error) return <div className="center-message">{error}</div>
  if (!proposal) return <div className="center-message muted">Loading…</div>
  const changes = proposal.changes ?? []
  const open = proposal.status === 'open'
  const canDiscard = !!review && (review.is_author || review.is_reviewer || review.can_approve || ws.isAdmin)
  const approve = async (state: 'approved' | 'changes_requested') => {
    setBusy(true)
    try {
      setReview((await api.reviewProposal(proposal.number, state, proposal.head)).review)
      notify(state === 'approved' ? 'You approved the proposal.' : `You asked for changes. ${proposal.author} will see it.`)
    } catch (e) {
      notifyError(e)
      if (changedUnderneath(e)) setReload(n => n + 1)
    } finally {
      setBusy(false)
    }
  }
  // A reviewer accepting approves at the same time.
  const acceptLabel = review && !review.ready && review.can_approve ? 'Approve and accept' : 'Accept changes'
  const canAccept = !!review && changes.length > 0 && (review.ready || (review.can_approve && !review.changes_requested))

  return (
    <article className="page page-wide">
      <nav className="breadcrumbs">
        <Link to={routes.proposals(slug)}>Proposals</Link>
        <span className="crumb-sep">/</span>
        <span className="crumb-last">#{proposal.number}</span>
      </nav>
      <div className="page-head">
        <h1 className="plain-title">{proposal.title}</h1>
        {open && ws.canEdit && review && (
          <div className="page-actions">
            {canDiscard && (
              <button type="button" className="button" onClick={() => setConfirm('discard')}>
                <X size={15} /> Discard
              </button>
            )}
            {review.can_approve && !review.is_author && changes.length > 0 && (
              <>
                <button type="button" className="button" disabled={busy} onClick={() => approve('changes_requested')}>
                  <MessageSquareWarning size={15} /> Ask for changes
                </button>
                {!review.ready && review.paths.length > 0 && (
                  <button type="button" className="button" disabled={busy} onClick={() => approve('approved')}>
                    <Check size={15} /> Approve
                  </button>
                )}
              </>
            )}
            <button type="button" className="button primary" onClick={() => setConfirm('merge')} disabled={!canAccept}>
              <Check size={15} /> {acceptLabel}
            </button>
          </div>
        )}
      </div>
      <p className="muted">
        <span className={`tag tag-${proposal.status}`}>{proposal.status === 'merged' ? 'accepted' : proposal.status}</span>{' '}
        {proposal.created_via === 'mcp' ? `Proposed by an agent acting for ${proposal.author}` : `Proposed by ${proposal.author}`} · <When date={proposal.created_at} />
        {proposal.closed_at && (
          <>
            {' '}
            · closed <When date={proposal.closed_at} />
          </>
        )}
      </p>
      {proposal.description && <p className="proposal-description">{proposal.description}</p>}

      {open && review && changes.length > 0 && (
        <section className={`review-box${review.ready ? ' review-ready' : review.changes_requested ? ' review-changes' : ''}`} aria-label="Review">
          <p className="review-summary">
            {review.ready ? (
              <>
                <Check size={15} /> {review.paths.length > 0 ? 'Approved. It can be accepted.' : 'No review is required. Anyone who can edit can accept it.'}
              </>
            ) : (
              <>
                <CircleDot size={15} /> {review.blocked}
              </>
            )}
          </p>
          {review.paths.length > 0 && (
            <ul className="review-paths">
              {review.paths.map(p => (
                <li key={p.path}>
                  <code>{p.path}</code>{' '}
                  {p.approved_by ? (
                    <span className="review-ok">approved by {p.approved_by}</span>
                  ) : (
                    <span className="muted">needs {p.admin_only || p.reviewers.length === 0 ? 'a workspace administrator' : p.reviewers.join(' or ')}</span>
                  )}
                </li>
              ))}
            </ul>
          )}
          {review.reviews.length > 0 && (
            <ul className="review-list">
              {review.reviews.map(r => (
                <li key={r.user_id}>
                  <strong>{r.name}</strong> {r.state === 'approved' ? 'approved' : 'asked for changes'} <When date={r.created_at} />
                  {!review.current[r.user_id] && <span className="muted"> · on an earlier version</span>}
                </li>
              ))}
            </ul>
          )}
          {review.is_author && review.changes_requested && <p className="hint">Make the changes with Edit on a file below. Saving asks the reviewers again.</p>}
        </section>
      )}

      {changes.length === 0 ? (
        <p className="muted">{open ? 'This proposal has no changes yet.' : 'The changes of a closed proposal are in the history of the pages it touched.'}</p>
      ) : (
        <>
          <h2 className="section-title">
            {changes.length} {changes.length === 1 ? 'file' : 'files'} changed
          </h2>
          {changes.map(change => (
            <ChangedFile key={change.path} proposal={proposal} change={change} editable={open && !!review && (review.is_author || ws.isAdmin)} />
          ))}
        </>
      )}

      <h2 className="section-title">Discussion</h2>
      <div className="proposal-discussion">
        {threads.map(t => (
          <ThreadView key={t.id} thread={t} onChanged={next => setThreads(list => (next ? list.map(x => (x.id === t.id ? next : x)) : list.filter(x => x.id !== t.id)))} />
        ))}
        <CommentBox
          placeholder="Comment on this proposal"
          action="Comment"
          onSubmit={async body => {
            const { thread } = await api.createThread({ proposal: String(proposal.number), body })
            setThreads(list => [...list, thread])
          }}
        />
      </div>

      {confirm === 'merge' && (
        <ConfirmDialog
          title="Accept these changes?"
          action="Accept"
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            try {
              await api.mergeProposal(proposal.number, proposal.head)
            } catch (e) {
              if (changedUnderneath(e)) setReload(n => n + 1)
              throw e
            }
            await ws.refresh()
            notify('The changes are part of the workspace now.')
            navigate(routes.proposals(slug))
          }}
        >
          <p>
            The {changes.length === 1 ? 'change' : `${changes.length} changes`} above will become part of the workspace, as a new version of each page. If a page has
            changed since the proposal was made in a way that clashes, nothing is merged and you are told which page.
          </p>
        </ConfirmDialog>
      )}
      {confirm === 'discard' && (
        <ConfirmDialog
          title="Discard this proposal?"
          action="Discard"
          danger
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            await api.discardProposal(proposal.number)
            notify('The proposal was discarded.')
            navigate(routes.proposals(slug))
          }}
        >
          <p>The proposed changes will be thrown away. The workspace is not affected.</p>
        </ConfirmDialog>
      )}
    </article>
  )
}

function ProposalList() {
  const ws = useWorkspace()
  const { slug, api } = ws
  const [status, setStatus] = useState<'open' | 'all'>('open')
  const [proposals, setProposals] = useState<Proposal[] | null>(null)
  const [reload, setReload] = useState(0)
  useEffect(() => {
    let cancelled = false
    api.proposals(status).then(r => !cancelled && setProposals(r.proposals ?? []), () => !cancelled && setProposals([]))
    return () => {
      cancelled = true
    }
  }, [api, status, reload])
  useLiveEvent(e => e.type === 'proposal', () => setReload(n => n + 1))
  useEffect(() => {
    document.title = `Proposals · ${ws.workspace.name}`
  }, [ws.workspace.name])

  return (
    <article className="page">
      <div className="page-head">
        <h1 className="plain-title">Proposals</h1>
        <div className="segmented" role="group" aria-label="Which proposals">
          <button type="button" aria-pressed={status === 'open'} onClick={() => setStatus('open')}>
            Open
          </button>
          <button type="button" aria-pressed={status === 'all'} onClick={() => setStatus('all')}>
            All
          </button>
        </div>
      </div>
      <p className="muted">
        A proposal is a set of changes that waits here until someone accepts it. Changes to folders that need review come here, from people, from git and from agents;
        their reviewers approve them. Agents connected with a “propose” token always work this way.
      </p>
      {!proposals ? (
        <p className="muted">Loading…</p>
      ) : proposals.length === 0 ? (
        <div className="empty">
          <GitPullRequestArrow size={28} />
          <p>{status === 'open' ? 'No proposals are waiting.' : 'There are no proposals yet.'}</p>
        </div>
      ) : (
        <ul className="proposal-list">
          {proposals.map(p => (
            <li key={p.id}>
              <Link to={routes.proposal(slug, p.number)}>
                <span className="proposal-title">
                  {p.created_via === 'mcp' && <Bot size={15} aria-label="By an agent" />} {p.title} <span className="muted">#{p.number}</span>
                </span>
                <span className="version-meta">
                  {p.status !== 'open' && <span className={`tag tag-${p.status}`}>{p.status === 'merged' ? 'accepted' : p.status}</span>}
                  {p.author} · <When date={p.created_at} />
                  {p.status === 'open' && ` · ${p.changes?.length ?? 0} ${(p.changes?.length ?? 0) === 1 ? 'file' : 'files'}`}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      )}
    </article>
  )
}

export function ProposalsPage({ id }: { id?: string }) {
  return id ? <ProposalDetail id={id} /> : <ProposalList />
}
