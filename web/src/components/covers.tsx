// Pages linked to code and services: the code a page describes (`covers:` in
// its front matter), the interfaces its service provides and consumes, and
// the changes to its code made since the page was last updated. All of it is
// optional: most pages (decisions, QA plans, how the team works) describe no
// code, and show none of this.
import { useEffect, useState } from 'react'
import { AlertTriangle, ArrowDownLeft, ArrowUpRight, Check, Code2, GitCommitHorizontal, Pencil } from 'lucide-react'
import type { CodeChange, CodeLinks, DocRef, FileInfo, InterfaceLink, TreeEntry } from '../api'
import { Link, navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { Modal, messageOf, notify, notifyError, When } from './ui'

const changedWords = 'The code this page describes changed after the page was last updated'

/** Where pages are listed: a mark on a page whose code changed since it was updated. */
export function CodeMark({ entry }: { entry: Pick<TreeEntry, 'code_changed'> }) {
  if (!entry.code_changed) return null
  return (
    <span className="code-mark" title={changedWords} aria-label={changedWords} role="img">
      <GitCommitHorizontal size={13} />
    </span>
  )
}

// The names of the workspace's code repositories, fetched once per workspace.
const repoNames = new Map<string, Promise<string[]>>()

function useRepoNames(): string[] | null {
  const ws = useWorkspace()
  const [names, setNames] = useState<string[] | null>(null)
  useEffect(() => {
    let cached = repoNames.get(ws.slug)
    if (!cached) {
      cached = ws.api.codeRepos().then(
        r => r.repos.map(x => x.name),
        () => [],
      )
      repoNames.set(ws.slug, cached)
    }
    let live = true
    cached.then(n => live && setNames(n))
    return () => {
      live = false
    }
  }, [ws.api, ws.slug])
  return names
}

/** Forget the cached names, after repositories were added or removed. */
export function forgetRepoNames(slug: string) {
  repoNames.delete(slug)
}

/** The page's links as its front matter has them. */
export function linksOf(file: Pick<FileInfo, 'covers' | 'provides' | 'consumes'>): CodeLinks {
  return {
    covers: file.covers ?? [],
    provides: (file.provides ?? []).map(p => [p.name, ...(p.code ?? [])].join(' ')),
    consumes: (file.consumes ?? []).map(c => c.name),
  }
}

export const hasLinks = (l: CodeLinks) => l.covers.length + l.provides.length + l.consumes.length > 0

function Pages({ pages, none }: { pages: DocRef[]; none: string }) {
  const { slug } = useWorkspace()
  if (pages.length === 0) return <span className="muted">{none}</span>
  return (
    <>
      {pages.map((d, i) => (
        <span key={d.path}>
          {i > 0 && ', '}
          <Link to={routes.doc(slug, d.path)} title={d.summary}>
            {d.title}
          </Link>
          {d.services?.length ? <span className="muted"> ({d.services.join(', ')})</span> : null}
        </span>
      ))}
    </>
  )
}

function Interfaces({ links, provided }: { links: InterfaceLink[]; provided: boolean }) {
  return (
    <ul className="code-interfaces">
      {links.map(l => (
        <li key={l.name}>
          {provided ? <ArrowUpRight size={13} aria-label="provides" /> : <ArrowDownLeft size={13} aria-label="uses" />}
          <code>{l.name}</code>
          <span className="muted">{provided ? 'used by' : 'provided by'}</span>
          <Pages pages={l.pages} none={provided ? 'no page records using it' : 'no page records providing it'} />
        </li>
      ))}
    </ul>
  )
}

/** Under a page's summary, for a page linked to code or services: what it covers, provides and uses, and what changed in its code since. */
export function CodeBox({ file, readOnly, onEdit, onSaved }: { file: FileInfo; readOnly?: boolean; onEdit(): void; onSaved(): void }) {
  const ws = useWorkspace()
  const [busy, setBusy] = useState(false)
  const covers = file.covers ?? []
  const provides = file.provides ?? []
  const consumes = file.consumes ?? []
  const changes: CodeChange[] = readOnly ? [] : (file.code_changes ?? [])
  if (covers.length + provides.length + consumes.length === 0) return null
  const canEdit = ws.canEdit && !readOnly

  const confirm = async () => {
    setBusy(true)
    try {
      await ws.api.confirmCode(file.path)
      notify('Marked as still matching its code.')
      await ws.refresh()
      onSaved()
    } catch (e) {
      notifyError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <aside className={`doc-code${changes.length ? ' code-box-changed' : ''}`} aria-label="Code and services">
      <div className="doc-summary-head">
        <span className="doc-summary-label">
          <Code2 size={13} /> {covers.length ? 'Code and services' : 'Services'}
        </span>
        {canEdit && (
          <button type="button" className="button small quiet" onClick={onEdit}>
            <Pencil size={13} /> Edit
          </button>
        )}
      </div>
      {covers.length > 0 && (
        <p className="code-covers">
          <span className="muted">Describes</span>
          {covers.map(c => (
            <code key={c}>{c}</code>
          ))}
        </p>
      )}
      {provides.length > 0 && <Interfaces links={provides} provided />}
      {consumes.length > 0 && <Interfaces links={consumes} provided={false} />}
      {changes.length > 0 && (
        <div className="code-changes">
          <p className="doc-summary-stale">
            <AlertTriangle size={13} /> {changedWords}. Check it against {changes.length === 1 ? 'this change' : `these ${changes.length} changes`}, then update the page, or mark it as still
            accurate. Agents are told too.
          </p>
          <ul>
            {changes.slice(0, 5).map(c => (
              <li key={`${c.repo}-${c.commit}`}>
                <span className="code-change-head">
                  <span className="muted">{c.repo}</span>{' '}
                  {c.url ? (
                    <a href={c.url} target="_blank" rel="noreferrer">
                      <code>{c.commit.slice(0, 7)}</code>
                    </a>
                  ) : (
                    <code>{c.commit.slice(0, 7)}</code>
                  )}{' '}
                  {c.message && <strong>{c.message}</strong>}
                  <span className="muted">
                    {c.author && <> · {c.author}</>} · <When date={c.committed_at} />
                  </span>
                </span>
                <span className="code-change-files">
                  {c.paths.slice(0, 4).map(p => (
                    <code key={p}>{p}</code>
                  ))}
                  {c.paths.length > 4 && <span className="muted">and {c.paths.length - 4} more</span>}
                </span>
              </li>
            ))}
            {changes.length > 5 && <li className="muted">and {changes.length - 5} earlier changes</li>}
          </ul>
          {canEdit && (
            <button type="button" className="button small" onClick={confirm} disabled={busy}>
              <Check size={13} /> Still accurate
            </button>
          )}
        </div>
      )}
    </aside>
  )
}

const lines = (text: string) =>
  text
    .split('\n')
    .map(l => l.trim())
    .filter(Boolean)

/** Edits a page's links to code and services. */
export function CodeLinksDialog({ path, initial, commit, onClose, onSaved }: { path: string; initial: CodeLinks; commit: string; onClose(): void; onSaved(): void }) {
  const ws = useWorkspace()
  const repos = useRepoNames()
  const [covers, setCovers] = useState(initial.covers.join('\n'))
  const [provides, setProvides] = useState(initial.provides.join('\n'))
  const [consumes, setConsumes] = useState(initial.consumes.join('\n'))
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const links: CodeLinks = { covers: lines(covers), provides: lines(provides), consumes: lines(consumes) }
  const unchanged = JSON.stringify(links) === JSON.stringify(initial)
  const repo = repos?.[0] ?? 'billing-api'
  const save = async () => {
    setBusy(true)
    setProblem('')
    try {
      const res = await ws.api.setCodeLinks(path, links, commit)
      onClose()
      if (res.proposal) {
        notify('Pages here are reviewed, so the change was proposed. It shows once the proposal is accepted.')
        navigate(routes.proposal(ws.slug, res.proposal.number))
        return
      }
      notify(hasLinks(links) ? 'The page’s links to code and services are saved.' : 'The page is no longer linked to code or services.')
      await ws.refresh()
      onSaved()
    } catch (e) {
      setProblem(messageOf(e))
      setBusy(false)
    }
  }
  return (
    <Modal title="Code and services" onClose={() => !busy && onClose()} wide>
      <form
        className="modal-body"
        onSubmit={e => {
          e.preventDefault()
          save()
        }}
      >
        <p className="modal-intro">
          All optional. A page about a service says which code it describes and what the service offers and uses; a QA plan or a decision can say only what it depends on.
          Pull requests that change the code, or what other pages depend on, then point to these pages, and so do agents about to change it. Saved in the page’s front
          matter.
        </p>
        <label className="field">
          <span>Code it describes</span>
          <textarea value={covers} onChange={e => setCovers(e.target.value)} rows={3} spellCheck={false} className="mono" placeholder={`${repo}:services/billing/\n${repo}:cmd/billing/main.go`} autoFocus />
        </label>
        <p className="hint">
          One per line: a repository’s name, a colon, and a file, a folder ending in <code>/</code>, or a pattern (<code>*</code> within a folder, <code>**</code> across
          folders).{' '}
          {repos === null ? '' : repos.length ? `Repositories that report their pushes here: ${repos.join(', ')}.` : 'No code repository reports its pushes here yet; an administrator adds them in Settings.'}
        </p>
        <label className="field">
          <span>Provides</span>
          <textarea value={provides} onChange={e => setProvides(e.target.value)} rows={3} spellCheck={false} className="mono" placeholder={`event:invoice.created ${repo}:services/billing/events/\napi:billing/invoices`} />
        </label>
        <p className="hint">The APIs, events or queues this service offers others, one per line: a name, then, if you like, the code that implements it. Without that, all the code above counts.</p>
        <label className="field">
          <span>Uses</span>
          <textarea value={consumes} onChange={e => setConsumes(e.target.value)} rows={2} spellCheck={false} className="mono" placeholder="event:order.placed" />
        </label>
        <p className="hint">The APIs or events this page depends on, by the names their providers give them, one per line.</p>
        {problem && <p className="form-error">{problem}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={busy || unchanged}>
            {busy ? 'Saving…' : 'Save'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
