import { useEffect, useState } from 'react'
import type { SearchHit } from '../api'
import { Snippet } from '../components/Shell'
import { messageOf } from '../components/ui'
import { Link, routes } from '../router'
import { useWorkspace } from '../workspace'

export function SearchPage({ q }: { q: string }) {
  const ws = useWorkspace()
  const [hits, setHits] = useState<SearchHit[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    document.title = `Search: ${q} · ${ws.workspace.name}`
    setHits(null)
    setError('')
    if (!q.trim()) return setHits([])
    let cancelled = false
    ws.api.search(q, 50).then(
      r => !cancelled && setHits(r.hits ?? []),
      e => !cancelled && setError(messageOf(e)),
    )
    return () => {
      cancelled = true
    }
  }, [ws.api, q, ws.workspace.name, ws.head])

  return (
    <article className="page">
      <h1 className="plain-title">Results for “{q}”</h1>
      {error && <p className="form-error">{error}</p>}
      {!hits && !error && <p className="muted">Searching…</p>}
      {hits?.length === 0 && (
        <p className="muted">Nothing found. Search looks at the titles and text of pages; try fewer or different words, or quote a phrase to match it exactly.</p>
      )}
      <ul className="search-list">
        {hits?.map(hit => (
          <li key={hit.path}>
            <Link to={routes.doc(ws.slug, hit.path)}>
              <strong>{hit.title}</strong>
              <span className="search-path">{hit.path}</span>
            </Link>
            <p>
              <Snippet text={hit.snippet} />
            </p>
          </li>
        ))}
      </ul>
    </article>
  )
}
