// The versions of a page (or of the whole workspace), and what each one changed.
import { useEffect, useState } from 'react'
import { Eye, RotateCcw } from 'lucide-react'
import type { DiffResult, Version } from '../api'
import { Diff, countChanges } from '../components/Diff'
import { ConfirmDialog, messageOf, notify, shortCommit, When } from '../components/ui'
import { basename } from '../paths'
import { Link, navigate, routes } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'
import { Breadcrumbs } from './DocPage'

/** Shows only the first line of a commit message; the rest is detail such as "Via: MCP agent". */
function splitMessage(message: string) {
  const [first, ...rest] = message.trim().split('\n')
  return { first, rest: rest.join('\n').trim() }
}

export function HistoryPage({ path, selected }: { path: string; selected?: string }) {
  const ws = useWorkspace()
  const { slug, api } = ws
  const [versions, setVersions] = useState<Version[] | null>(null)
  const [error, setError] = useState('')
  const [diff, setDiff] = useState<DiffResult | null>(null)
  const [diffError, setDiffError] = useState('')
  const [restoring, setRestoring] = useState(false)
  const [reload, setReload] = useState(0)

  useEffect(() => {
    let cancelled = false
    api.history(path || undefined, 200).then(
      r => !cancelled && setVersions(r.versions ?? []),
      e => !cancelled && setError(messageOf(e)),
    )
    return () => {
      cancelled = true
    }
  }, [api, path, reload])
  useLiveEvent(e => e.type === 'head' && (!path || !e.paths || e.paths.includes(path)), () => setReload(n => n + 1))
  useEffect(() => ws.setWhere(path, false), [ws.setWhere, path])
  useEffect(() => {
    document.title = `History${path ? ` of ${basename(path)}` : ''} · ${ws.workspace.name}`
  }, [path, ws.workspace.name])

  const current = path && versions?.length ? (versions.find(v => v.commit === selected) ?? versions[0]) : undefined
  const commit = current?.commit
  useEffect(() => {
    setDiff(null)
    setDiffError('')
    if (!commit) return
    let cancelled = false
    api.diff(path, commit).then(
      d => !cancelled && setDiff(d),
      e => !cancelled && setDiffError(messageOf(e)),
    )
    return () => {
      cancelled = true
    }
  }, [api, path, commit])

  if (error) return <div className="center-message">{error}</div>
  if (!versions) return <div className="center-message muted">Loading…</div>

  const isLatest = current && versions[0].commit === current.commit
  const exists = ws.entries.some(e => e.path === path)
  const counts = diff ? countChanges(diff.patch) : null

  return (
    <article className="page page-wide">
      <Breadcrumbs path={path} last={path ? basename(path) : undefined} />
      <h1 className="plain-title">{path ? `History of ${basename(path)}` : 'Recent changes'}</h1>
      {versions.length === 0 && <p className="muted">{path ? 'There is no history for this path.' : 'Nothing has been saved yet.'}</p>}

      <div className={path ? 'history' : undefined}>
        <ol className="versions">
          {versions.map((v, i) => {
            const { first, rest } = splitMessage(v.message)
            const body = (
              <>
                <span className="version-message">{first}</span>
                <span className="version-meta">
                  {v.author} · <When date={v.date} /> · <code>{shortCommit(v.commit)}</code>
                  {path && i === 0 && exists && <span className="tag">current</span>}
                </span>
                {rest && <span className="version-detail">{rest}</span>}
              </>
            )
            return (
              <li key={v.commit}>
                {path ? (
                  <Link to={routes.history(slug, path, v.commit)} className={`version${v.commit === current?.commit ? ' selected' : ''}`}>
                    {body}
                  </Link>
                ) : (
                  <div className="version">{body}</div>
                )}
              </li>
            )
          })}
        </ol>

        {path && current && (
          <section className="version-view" aria-label="What this version changed">
            <header className="version-head">
              <div>
                <strong>{splitMessage(current.message).first}</strong>
                <div className="muted">
                  {current.author} · <When date={current.date} />
                  {counts && (counts.added > 0 || counts.removed > 0) && (
                    <>
                      {' '}
                      · <span className="added">+{counts.added}</span> <span className="removed">−{counts.removed}</span> lines
                    </>
                  )}
                </div>
              </div>
              <div className="row">
                {diff?.new !== null && (
                  <Link to={routes.doc(slug, path, { ref: current.commit })} className="button small">
                    <Eye size={14} /> Read this version
                  </Link>
                )}
                {ws.canEdit && (!isLatest || !exists) && diff?.new !== null && (
                  <button type="button" className="button small" onClick={() => setRestoring(true)}>
                    <RotateCcw size={14} /> Restore
                  </button>
                )}
              </div>
            </header>
            {diffError ? <p className="form-error">{diffError}</p> : diff ? <Diff diff={diff} /> : <p className="diff-empty">Loading the changes…</p>}
          </section>
        )}
      </div>

      {restoring && current && (
        <ConfirmDialog
          title="Restore this version?"
          action="Restore"
          onClose={() => setRestoring(false)}
          onConfirm={async () => {
            await api.restore(path, current.commit)
            await ws.refresh()
            notify('The earlier version is the current one again.')
            navigate(routes.doc(slug, path))
          }}
        >
          <p>
            <strong>{basename(path)}</strong> will get its content from <When date={current.date} /> again. The restore is saved as a new version, so nothing in between is
            lost.
          </p>
        </ConfirmDialog>
      )}
    </article>
  )
}
