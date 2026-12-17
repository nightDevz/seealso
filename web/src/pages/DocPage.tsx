// Reading a page: the document, its table of contents, and what is going on around it.
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowLeft,
  ArrowRight,
  Code2,
  Download,
  FilePlus,
  FileQuestion,
  FileText,
  FolderOpen,
  FolderPlus,
  History,
  MessageSquare,
  Pencil,
  Pin,
  RotateCcw,
} from 'lucide-react'
import { ApiError, type DesignPin, type FileInfo, type Heading } from '../api'
import { GoogleBanner, LinkGoogleDocDialog } from '../components/google'
import { NewItemDialog } from '../components/organize'
import { PageComments } from '../components/PageComments'
import { ConfirmDialog, notify, shortCommit, When } from '../components/ui'
import { drawDiagram, type DiagramKind } from '../markdown/diagrams'
import { MarkdownView, scrollToHeading } from '../markdown/render'
import { Backlinks, RecentChanges } from '../components/around'
import { SummaryBox, SummaryLegend, SummaryMark } from '../components/summary'
import { CodeBox, CodeLinksDialog, CodeMark, hasLinks, linksOf } from '../components/covers'
import { DesignPinDialog } from '../components/designpin'
import { Byline } from '../components/byline'
import { basename, breadcrumbs, buildNav, diagramKindOf, dirname, extension, findFolder, isIndexName, readingOrder, titleFromPath, type NavNode } from '../paths'
import { Link, navigate, routes } from '../router'
import { drawingKindOf } from '../viewers/drawings'
import { FileCard, filePreview } from '../viewers/FileView'
import { useLiveEvent, useWorkspace } from '../workspace'

export function Breadcrumbs({ path, last }: { path: string; last?: string }) {
  const { slug, workspace, entries } = useWorkspace()
  const trail = useMemo(() => breadcrumbs(buildNav(entries, false), path), [entries, path])
  return (
    <nav className="breadcrumbs" aria-label="Where this page is">
      <Link to={routes.workspace(slug)}>{workspace.name}</Link>
      {trail.map(node => (
        <span key={node.path}>
          <span className="crumb-sep">/</span>
          <Link to={routes.doc(slug, node.index ?? node.path)}>{node.title}</Link>
        </span>
      ))}
      {last && (
        <span>
          <span className="crumb-sep">/</span>
          <span className="crumb-last">{last}</span>
        </span>
      )}
    </nav>
  )
}

function DiagramFile({ kind, source }: { kind: DiagramKind; source: string }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    let current = true
    drawDiagram(ref.current!, kind, source, () => current)
    return () => {
      current = false
    }
  }, [kind, source])
  return <div ref={ref} />
}

function CodeView({ path, source }: { path: string; source: string }) {
  const ref = useRef<HTMLElement>(null)
  useEffect(() => {
    let current = true
    const el = ref.current!
    el.textContent = source
    const lang = extension(path)
    if (lang && source.length < 200_000) {
      import('highlight.js/lib/common').then(({ default: hljs }) => {
        if (current && hljs.getLanguage(lang)) el.innerHTML = hljs.highlight(source, { language: lang }).value
      })
    }
    return () => {
      current = false
    }
  }, [path, source])
  return (
    <pre className="code-file">
      <code ref={ref} />
    </pre>
  )
}

/** A folder that has no page of its own: what is in it, and the buttons to put something in it. */
function FolderListing({ node }: { node: NavNode }) {
  const { slug, canEdit, workspace, features, entries, api } = useWorkspace()
  const byPath = useMemo(() => new Map(entries.map(e => [e.path, e])), [entries])
  // A page's summary state, or its folder's own page's; nothing for files that are not Markdown pages.
  const summaryOf = (child: NavNode) => {
    const target = child.kind === 'folder' ? child.index : child.path
    const entry = target ? byPath.get(target) : undefined
    return entry?.kind === 'markdown' && !entry.google ? entry : undefined
  }
  const [creating, setCreating] = useState<'page' | 'folder' | 'google' | null>(null)
  useEffect(() => {
    document.title = `${node.title} · ${workspace.name}`
  }, [node.title, workspace.name])
  return (
    <article className="page">
      <div className="page-head">
        <Breadcrumbs path={node.path} />
        <div className="page-actions">
          {node.children.length > 0 && (
            <a href={api.archiveUrl(node.path)} className="button quiet" title="Everything in this folder, as a zip">
              <Download size={15} /> Download
            </a>
          )}
          {canEdit && (
            <>
              {features.google_docs && (
                <button type="button" className="button" onClick={() => setCreating('google')}>
                  <FileText size={15} /> Link a Google Doc
                </button>
              )}
              <button type="button" className="button" onClick={() => setCreating('folder')}>
                <FolderPlus size={15} /> New folder
              </button>
              <button type="button" className="button primary" onClick={() => setCreating('page')}>
                <FilePlus size={15} /> New page
              </button>
            </>
          )}
        </div>
      </div>
      <h1 className="folder-title">{node.title}</h1>
      {node.children.length === 0 ? (
        <div className="empty">
          <FolderOpen size={28} />
          <p>This folder is empty.</p>
          {canEdit && <p className="muted">Make a page or a folder in it, or drag pages here in the list on the left.</p>}
        </div>
      ) : (
        <ul className="folder-list">
          {node.children.map(child => (
            <li key={child.path}>
              <span className="folder-item-head">
                {summaryOf(child) ? <SummaryMark entry={summaryOf(child)!} /> : <span className="summary-mark" aria-hidden />}
                <Link to={routes.doc(slug, child.kind === 'folder' ? (child.index ?? child.path) : child.path)}>{child.title}</Link>
                {summaryOf(child) && <CodeMark entry={summaryOf(child)!} />}
                {child.kind === 'folder' && <span className="muted"> · {child.children.length === 0 ? 'empty' : `${child.children.length} inside`}</span>}
              </span>
              {summaryOf(child)?.summary && <span className="folder-item-summary">{summaryOf(child)!.summary}</span>}
            </li>
          ))}
        </ul>
      )}
      {node.children.some(c => summaryOf(c)) && <SummaryLegend />}
      <RecentChanges folder={node.path} />
      {creating === 'google' && <LinkGoogleDocDialog folder={node.path} onClose={() => setCreating(null)} />}
      {(creating === 'page' || creating === 'folder') && <NewItemDialog kind={creating} folder={node.path} onClose={() => setCreating(null)} />}
    </article>
  )
}

export function DocPage({ path, refAt, hash }: { path: string; refAt?: string; hash: string }) {
  const ws = useWorkspace()
  const { slug, entries, canEdit } = ws
  const [file, setFile] = useState<FileInfo | null>(null)
  const [missing, setMissing] = useState(false)
  const [error, setError] = useState('')
  const [headings, setHeadings] = useState<Heading[]>([])
  const [restoring, setRestoring] = useState(false)
  const [reload, setReload] = useState(0)
  const [linking, setLinking] = useState(false)
  const [pinning, setPinning] = useState<{ index: number; pin?: DesignPin } | null>(null)
  const editPin = useCallback((index: number, pin: DesignPin) => setPinning({ index, pin }), [])
  const [commentsOpen, setCommentsOpen] = useState(false)
  const [commentCount, setCommentCount] = useState(0)
  const prose = useRef<HTMLDivElement>(null)
  const markerLayer = useRef<HTMLDivElement>(null)

  const allNav = useMemo(() => buildNav(entries, false), [entries])
  const isFile = useMemo(() => entries.some(e => e.path === path), [entries, path])
  const folder = !isFile && path ? findFolder(allNav, path) : undefined
  // The workspace's address opens its front page; a folder's address opens the folder's own page.
  const redirect = useMemo(() => {
    if (path === '') return entries.find(e => /^readme\.md$/i.test(e.path))?.path ?? readingOrder(allNav)[0]?.path
    return folder?.index
  }, [path, entries, allNav, folder])

  useEffect(() => {
    if (redirect) navigate(routes.doc(slug, redirect, { ref: refAt }), { replace: true })
  }, [redirect, slug, refAt])

  const shown = redirect || folder || path === '' ? '' : path
  useEffect(() => {
    setCommentCount(0)
    setFile(null)
    setMissing(false)
    setError('')
    setHeadings([])
    document.getElementById('main')?.scrollTo(0, 0)
  }, [shown, refAt])
  useEffect(() => {
    if (!shown) return
    let cancelled = false
    ws.api.file(shown, refAt).then(
      f => !cancelled && (setFile(f), setMissing(false)),
      (e: ApiError) => !cancelled && (e.status === 404 ? setMissing(true) : setError(e.message)),
    )
    return () => {
      cancelled = true
    }
  }, [ws.api, shown, refAt, reload])

  useLiveEvent(
    e => e.type === 'head' && !refAt && (!e.paths || e.paths.includes(shown)),
    e => {
      setReload(n => n + 1)
      if (e.actor && e.actor_id !== ws.user.id)
        notify(
          `${e.actor} changed this page${e.via === 'mcp' ? ' through an AI agent' : e.via && e.via !== 'web' ? ` (${e.via})` : ''}. It now shows the latest version.`,
        )
    },
  )
  // A push changed code this page covers, or someone said the page still matches it.
  useLiveEvent(
    e => e.type === 'code' && !refAt && !!e.paths?.includes(shown),
    () => setReload(n => n + 1),
  )
  useEffect(() => ws.setWhere(shown, false), [ws.setWhere, shown])
  useEffect(() => {
    document.title = `${file?.title ?? (titleFromPath(shown) || ws.workspace.name)} · ${ws.workspace.name}`
  }, [file, shown, ws.workspace.name])

  // Jump to the heading in the address once the page is there.
  const jumped = useRef('')
  const onHeadings = useCallback(
    (found: Heading[]) => {
      setHeadings(found)
      const key = `${shown}#${hash}`
      if (hash && jumped.current !== key && found.some(h => h.id === hash)) {
        jumped.current = key
        requestAnimationFrame(() => scrollToHeading(hash, false))
      }
    },
    [shown, hash],
  )

  if (path === '' && !redirect) {
    return (
      <div className="center-message">
        <h1>This workspace is empty</h1>
        <p>Pages are Markdown files. Write the first one here, or push files with git.</p>
        {canEdit && (
          <Link to={routes.edit(slug, 'README.md')} className="button primary">
            Write the first page
          </Link>
        )}
      </div>
    )
  }
  if (folder && !redirect) return <FolderListing node={folder} />
  if (missing) {
    return (
      <div className="center-message">
        <FileQuestion size={34} />
        <h1>There is no page here</h1>
        <p>
          <code>{shown}</code> is not in the workspace
          {refAt ? ' at that version' : ''}. It may have been moved or deleted.
        </p>
        <div className="row">
          {canEdit && !refAt && (
            <Link to={routes.edit(slug, shown)} className="button primary">
              Create this page
            </Link>
          )}
          <Link to={routes.history(slug, shown)} className="button">
            See its history
          </Link>
        </div>
      </div>
    )
  }
  if (error) return <div className="center-message">{error}</div>
  if (!file) return <div className="center-message muted">Loading…</div>

  const draft = ws.drafts.find(d => d.path === file.path && d.changed)
  // Who is in the editor on this page right now, besides this person.
  const editingNow = [...new Set(ws.presence.filter(p => p.path === file.path && p.editing && p.id !== ws.user.id).map(p => p.name))]
  const order = readingOrder(ws.nav)
  const at = order.findIndex(p => p.path === file.path)
  const previous = at > 0 ? order[at - 1] : undefined
  const next = at >= 0 && at < order.length - 1 ? order[at + 1] : undefined
  const toc = headings.filter(h => h.level === 2 || h.level === 3)
  const diagram = diagramKindOf(file.path)
  // A Google Doc's copy is edited in Google Docs; the next refresh would undo changes made here.
  // Drawings are edited in their own apps; their source is not something to write by hand.
  const editable = canEdit && !refAt && file.content !== null && !file.google && !drawingKindOf(file.path)
  const raw = ws.api.rawUrl(file.path, refAt)
  const download = ws.api.rawUrl(file.path, refAt, true)
  const preview = file.kind === 'markdown' ? null : filePreview(file, raw)

  return (
    <div className="page-with-toc">
      <article className="page">
        <div className="page-head">
          <Breadcrumbs path={file.path} last={file.kind === 'markdown' ? undefined : basename(file.path)} />
          <div className="page-actions">
            {!refAt && (
              <button type="button" className="button quiet" aria-pressed={commentsOpen} onClick={() => setCommentsOpen(!commentsOpen)}>
                <MessageSquare size={15} /> Comments
                {commentCount > 0 && <span className="count">{commentCount}</span>}
              </button>
            )}
            <Link to={routes.history(slug, file.path)} className="button quiet">
              <History size={15} /> History
            </Link>
            <a href={download} className="button quiet" title={file.kind === 'markdown' ? 'Download this page as a Markdown file' : `Download ${basename(file.path)}`}>
              <Download size={15} /> Download
            </a>
            {editable && file.kind === 'markdown' && !hasLinks(linksOf(file)) && (
              <button
                type="button"
                className="icon-button"
                aria-label="Link to code or services"
                title="Link to code or services (optional)"
                onClick={() => setLinking(true)}
              >
                <Code2 size={16} />
              </button>
            )}
            {editable && file.kind === 'markdown' && (
              <button
                type="button"
                className="icon-button"
                aria-label="Pin a Figma design"
                title="Pin a Figma design: the version agreed for this work"
                onClick={() => setPinning({ index: -1 })}
              >
                <Pin size={16} />
              </button>
            )}
            {editable && (
              <Link to={routes.edit(slug, file.path)} className="button primary">
                <Pencil size={15} /> Edit
              </Link>
            )}
          </div>
        </div>
        <Byline
          label="page"
          created={file.created ? { name: file.created.author, date: file.created.date } : null}
          updated={file.last_change ? { name: file.last_change.author, date: file.last_change.date } : null}
        />

        {refAt && (
          <div className="banner">
            <span>
              You are reading an earlier version
              {file.last_change ? (
                <>
                  {' '}
                  from <When date={file.last_change.date} />
                </>
              ) : null}{' '}
              ({shortCommit(file.commit)}).
            </span>
            <span className="row">
              <Link to={routes.doc(slug, file.path)} className="button small">
                Back to the current version
              </Link>
              {canEdit && (
                <button type="button" className="button small" onClick={() => setRestoring(true)}>
                  <RotateCcw size={14} /> Restore this version
                </button>
              )}
            </span>
          </div>
        )}
        {file.google && !refAt && <GoogleBanner path={file.path} link={file.google} onRefreshed={() => setReload(n => n + 1)} />}
        {draft && !refAt && (
          <div className="banner banner-draft">
            <span>
              {editingNow.length > 0
                ? `${editingNow.join(' and ')} ${editingNow.length === 1 ? 'is' : 'are'} editing this page.`
                : draft.editor && draft.editor.id !== ws.user.id
                  ? `${draft.editor.name} is editing this page.`
                  : 'This page has changes in a draft that are not saved yet.'}{' '}
              Last changed <When date={draft.updated_at} />.
            </span>
            <Link to={routes.edit(slug, file.path)} className="button small">
              {editingNow.length > 0 && canEdit && !draft.exclusive ? 'Edit with them' : 'Open the draft'}
            </Link>
          </div>
        )}

        {file.kind === 'markdown' && file.content !== null && !file.google && (
          <>
            <SummaryBox
              path={file.path}
              summary={file.summary}
              stale={!refAt && file.summary_stale}
              commit={file.commit}
              readOnly={!!refAt}
              onSaved={() => setReload(n => n + 1)}
            />
            <CodeBox file={file} readOnly={!!refAt} onEdit={() => setLinking(true)} onSaved={() => setReload(n => n + 1)} />
            {pinning && (
              <DesignPinDialog
                path={file.path}
                commit={file.commit}
                index={pinning.index}
                initial={pinning.pin}
                onClose={() => setPinning(null)}
                onSaved={() => setReload(n => n + 1)}
              />
            )}
            {linking && (
              <CodeLinksDialog path={file.path} initial={linksOf(file)} commit={file.commit} onClose={() => setLinking(false)} onSaved={() => setReload(n => n + 1)} />
            )}
          </>
        )}
        {file.kind === 'markdown' && file.content !== null ? (
          <div className="commentable">
            <div ref={prose}>
              <MarkdownView source={file.content} path={file.path} refAt={refAt} onHeadings={onHeadings} onPinEdit={editable ? editPin : undefined} />
            </div>
            <div ref={markerLayer} className="comment-markers" />
          </div>
        ) : file.kind === 'image' ? (
          <figure className="media">
            <img src={raw} alt={basename(file.path)} />
          </figure>
        ) : file.kind === 'video' ? (
          <figure className="media">
            <video src={raw} controls preload="metadata" />
          </figure>
        ) : preview ? (
          <>
            <h1 className="file-title">
              {basename(file.path)} <span className="tag">{preview.label}</span>
            </h1>
            {preview.view}
            {preview.showSource && file.content !== null && (
              <details className="file-source">
                <summary>Source</summary>
                <CodeView path={file.path} source={file.content} />
              </details>
            )}
          </>
        ) : file.content !== null ? (
          <>
            <h1 className="file-title">{basename(file.path)}</h1>
            {diagram && <DiagramFile kind={diagram} source={file.content} />}
            <CodeView path={file.path} source={file.content} />
          </>
        ) : (
          <FileCard file={file} download={download} />
        )}

        {!refAt && isIndexName(basename(file.path)) && <RecentChanges folder={dirname(file.path)} />}
        <footer className="page-foot">
          {!refAt && <Backlinks path={file.path} />}
          {!refAt && (previous || next) && (
            <div className="pager">
              {previous ? (
                <Link to={routes.doc(slug, previous.path)} className="pager-link">
                  <ArrowLeft size={15} />
                  <span>
                    <small>Previous</small>
                    {previous.title}
                  </span>
                </Link>
              ) : (
                <span />
              )}
              {next && (
                <Link to={routes.doc(slug, next.path)} className="pager-link pager-next">
                  <span>
                    <small>Next</small>
                    {next.title}
                  </span>
                  <ArrowRight size={15} />
                </Link>
              )}
            </div>
          )}
        </footer>
      </article>

      {!refAt && (
        <PageComments
          key={file.path}
          path={file.path}
          commit={file.commit}
          root={file.kind === 'markdown' ? prose : null}
          markers={markerLayer}
          open={commentsOpen}
          focus={hash.startsWith('thread-') ? hash.slice(7) : undefined}
          onOpen={setCommentsOpen}
          onCount={setCommentCount}
        />
      )}
      {toc.length > 1 && !commentsOpen && (
        <aside className="toc" aria-label="On this page">
          <h2>On this page</h2>
          <ul>
            {toc.map(h => (
              <li key={h.id} className={`toc-${h.level}`}>
                <a
                  href={`#${h.id}`}
                  onClick={e => {
                    e.preventDefault()
                    history.replaceState(null, '', `#${h.id}`)
                    scrollToHeading(h.id)
                  }}
                >
                  {h.text}
                </a>
              </li>
            ))}
          </ul>
        </aside>
      )}

      {restoring && refAt && (
        <ConfirmDialog
          title="Restore this version?"
          action="Restore"
          onClose={() => setRestoring(false)}
          onConfirm={async () => {
            await ws.api.restore(file.path, refAt)
            await ws.refresh()
            notify('The earlier version is the current one again.')
            navigate(routes.doc(slug, file.path))
          }}
        >
          <p>
            The page will get its content from this version again. Nothing is lost: the restore is saved as a new version, and the versions in between stay in the
            history.
          </p>
        </ConfirmDialog>
      )}
    </div>
  )
}
