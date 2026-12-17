// What is going on around a page: the pages changed most recently in a
// folder, and the pages that link to this one.
import { useEffect, useState } from 'react'
import { Clock, Link2 } from 'lucide-react'
import type { RecentChange } from '../api'
import { basename, titleFromPath } from '../paths'
import { Link, routes } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'
import { When } from './ui'

/** The files in a folder ('' for the whole workspace) by their latest change, newest first. */
export function RecentChanges({ folder, limit = 8 }: { folder: string; limit?: number }) {
  const ws = useWorkspace()
  const [changes, setChanges] = useState<RecentChange[] | null>(null)
  const [reload, setReload] = useState(0)
  useEffect(() => {
    let current = true
    ws.api.recent(folder, limit).then(r => current && setChanges(r.changes ?? []), () => current && setChanges([]))
    return () => {
      current = false
    }
  }, [ws.api, folder, limit, reload])
  useLiveEvent(
    e => e.type === 'head',
    () => setReload(n => n + 1),
  )
  if (!changes || changes.length === 0) return null
  const titleOf = (path: string) => {
    const entry = ws.entries.find(e => e.path === path)
    return entry ? entry.title || titleFromPath(path) : basename(path)
  }
  return (
    <section className="recent-changes" aria-label="Recently changed">
      <h2>
        <Clock size={15} /> Recently changed
      </h2>
      <ul>
        {changes.map(c => (
          <li key={c.path}>
            {c.status === 'removed' ? (
              <span className="muted">
                {basename(c.path)} <span className="tag">removed</span>
              </span>
            ) : (
              <Link to={routes.doc(ws.slug, c.path)}>{titleOf(c.path)}</Link>
            )}
            <small className="muted">
              {c.author} · <When date={c.date} /> · {c.message}
            </small>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** The pages that link to this one. */
export function Backlinks({ path }: { path: string }) {
  const ws = useWorkspace()
  const [pages, setPages] = useState<{ path: string; title: string }[]>([])
  const [reload, setReload] = useState(0)
  useEffect(() => {
    let current = true
    ws.api.backlinks(path).then(r => current && setPages(r.pages ?? []), () => current && setPages([]))
    return () => {
      current = false
    }
  }, [ws.api, path, reload])
  useLiveEvent(
    e => e.type === 'head',
    () => setReload(n => n + 1),
  )
  if (pages.length === 0) return null
  return (
    <section className="backlinks" aria-label="Pages that link here">
      <h2>
        <Link2 size={15} /> Pages that link here
      </h2>
      <ul>
        {pages.map(p => (
          <li key={p.path}>
            <Link to={routes.doc(ws.slug, p.path)}>{p.title}</Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
