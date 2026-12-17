// The Scratchpad: documents still being planned. Anyone who can open the
// workspace writes in them, together, in the live editor; there is no Save,
// what is typed is kept. When a note is ready, someone who can edit pages
// moves it into them: it becomes a page, or a proposal where the folder is
// reviewed, and the note stays behind, read only, pointing at it.
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { AlertTriangle, ArrowRightToLine, Check, Download, FilePlus, Folder, FolderInput, FolderPlus, GitPullRequestArrow, Loader2, MoreHorizontal, NotebookPen, PenLine, Pencil, Trash2, Users } from 'lucide-react'
import type { ScratchNote } from '../api'
import { FolderList, folderLabel, isTaken } from '../components/organize'
import { Avatar, ConfirmDialog, Menu, Modal, When, avatarColour, download, isStatus, messageOf, notify } from '../components/ui'
import { Byline } from '../components/byline'
import { CollabProvider } from '../editor/collab'
import { RichEditor, type RichEditorHandle } from '../editor/RichEditor'
import { MarkdownView } from '../markdown/render'
import { joinPath, nameProblem, pageFileName } from '../paths'
import { Link, navigate, routes, useLocation } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'
import { MoveToFolderDialog, ScratchDialogs, folderName, noteCount, scratchTree, scratchWhere, type ScratchDialog, type ScratchLevel } from '../components/scratch'

const saveMs = 900


/** The Scratchpad's own page: its folders and notes in progress, and those already moved to the pages. */
export function ScratchpadPage() {
  const ws = useWorkspace()
  const [dialog, setDialog] = useState<ScratchDialog | null>(null)
  useEffect(() => {
    document.title = `Scratchpad · ${ws.workspace.name}`
  }, [ws.workspace.name])
  const open = ws.scratch.filter(n => !n.moved_at)
  const moved = ws.scratch.filter(n => n.moved_at)
  const tree = scratchTree(ws.scratchFolders, open)

  const notes = (list: ScratchNote[]) =>
    list.length > 0 && (
      <ul className="scratch-list">
        {list.map(n => (
          <li key={n.id}>
            <div className="scratch-list-row">
              <Link to={routes.scratch(ws.slug, n.id)}>{n.title}</Link>
              <Menu
                label={`Actions for ${n.title}`}
                trigger={<MoreHorizontal size={15} />}
                items={[
                  { label: 'Move to folder…', icon: <FolderInput size={14} />, onSelect: () => setDialog({ type: 'move', note: n }) },
                  { label: 'Download', icon: <Download size={14} />, onSelect: () => download(ws.api.scratchDownloadUrl(n.id)) },
                ]}
              />
            </div>
            <small className="muted">
              started by {n.created_by_name || 'someone'} · last changed <When date={n.updated_at} />
              {n.updated_by_name ? ` by ${n.updated_by_name}` : ''}
            </small>
          </li>
        ))}
      </ul>
    )
  const folder = (l: ScratchLevel): ReactNode => (
    <section key={l.path} className="scratch-folder" aria-label={`Folder ${folderName(l.path)}`}>
      <h2>
        <Folder size={16} /> <span title={l.path}>{folderName(l.path)}</span>
        <small className="muted">{noteCount(l) === 1 ? '1 note' : `${noteCount(l)} notes`}</small>
        <span className="scratch-folder-actions">
          <button type="button" className="button small quiet" onClick={() => setDialog({ type: 'note', folder: l.path })}>
            <FilePlus size={14} /> New note
          </button>
          <Menu
            label={`Actions for the folder ${folderName(l.path)}`}
            trigger={<MoreHorizontal size={15} />}
            items={[
              { label: 'New folder inside', icon: <FolderPlus size={14} />, onSelect: () => setDialog({ type: 'folder', folder: l.path }) },
              { label: 'Download as zip', icon: <Download size={14} />, onSelect: () => download(ws.api.scratchArchiveUrl(l.path)) },
              { label: 'Rename', icon: <Pencil size={14} />, onSelect: () => setDialog({ type: 'rename', folder: l.path }) },
              { label: 'Delete', icon: <Trash2 size={14} />, danger: true, onSelect: () => setDialog({ type: 'delete', folder: l.path }) },
            ]}
          />
        </span>
      </h2>
      {notes(l.notes)}
      {l.folders.map(folder)}
      {l.notes.length === 0 && l.folders.length === 0 && <p className="muted scratch-folder-empty">No notes in this folder yet.</p>}
    </section>
  )

  return (
    <article className="page">
      <div className="page-head">
        <nav className="breadcrumbs" aria-label="Where this page is">
          <Link to={routes.workspace(ws.slug)}>{ws.workspace.name}</Link>
        </nav>
        <div className="page-actions">
          {open.length > 0 && (
            <a href={ws.api.scratchArchiveUrl('')} className="button quiet" title="Every note in the Scratchpad, as Markdown files in a zip">
              <Download size={15} /> Download all
            </a>
          )}
          <button type="button" className="button" onClick={() => setDialog({ type: 'folder', folder: '' })}>
            <FolderPlus size={15} /> New folder
          </button>
          <button type="button" className="button primary" onClick={() => setDialog({ type: 'note', folder: '' })}>
            <FilePlus size={15} /> New note
          </button>
        </div>
      </div>
      <h1 className="folder-title">Scratchpad</h1>
      <p className="muted">
        Documents still being planned. Everyone who can open this workspace can read them and write in them together. Sort them into folders as you like; when one is
        ready, move it to the pages to make it official.
      </p>
      {open.length === 0 && tree.folders.length === 0 ? (
        <div className="empty">
          <NotebookPen size={28} />
          <p>No notes in progress.</p>
        </div>
      ) : (
        <>
          {notes(tree.notes)}
          {tree.folders.map(folder)}
        </>
      )}
      {moved.length > 0 && (
        <section className="recent-changes">
          <h2>
            <ArrowRightToLine size={15} /> Moved to the pages
          </h2>
          <ul>
            {moved.map(n => (
              <li key={n.id}>
                <Link to={routes.scratch(ws.slug, n.id)}>{n.title}</Link>
                <small className="muted">
                  {n.moved_proposal ? `proposed as #${n.moved_proposal}` : `now ${n.moved_to}`} · <When date={n.moved_at!} />
                </small>
              </li>
            ))}
          </ul>
        </section>
      )}
      <ScratchDialogs dialog={dialog} onClose={() => setDialog(null)} />
    </article>
  )
}

type Status = 'saved' | 'unsaved' | 'saving' | 'error'
type Peer = { id: number; name: string; color: string }

export function ScratchPage({ id }: { id: string }) {
  const ws = useWorkspace()
  const [note, setNote] = useState<ScratchNote | null>(null)
  const [error, setError] = useState('')
  const [status, setStatus] = useState<Status>('saved')
  const [peers, setPeers] = useState<Peer[]>([])
  const [provider, setProvider] = useState<CollabProvider | null>(null)
  const [dialog, setDialog] = useState<null | 'move' | 'delete' | 'folder'>(null)
  const { search } = useLocation()
  // A note opens for reading; one just made opens for writing in.
  const [mode, setMode] = useState<'view' | 'edit'>(() => (search.get('new') ? 'edit' : 'view'))
  useEffect(() => {
    if (search.get('new')) navigate(routes.scratch(ws.slug, id), { replace: true })
  }, [search, ws.slug, id])
  const rich = useRef<RichEditorHandle>(null)
  const s = useRef({ timer: undefined as ReturnType<typeof setTimeout> | undefined, sent: '', busy: false, again: false, done: false })

  const load = useCallback(async () => {
    try {
      const n = await ws.api.scratchNote(id)
      s.current.sent = n.content ?? '' // opening it is not a change
      setNote(n)
    } catch (e) {
      setError(isStatus(e, 404) ? 'This note does not exist, or it was deleted.' : messageOf(e))
    }
  }, [ws.api, id])
  useEffect(() => {
    load()
  }, [load])

  const moved = !!note?.moved_at
  const live = !!note && !moved
  const editing = live && mode === 'edit'

  // The shared document, while writing in the note.
  useEffect(() => {
    if (!editing) return
    const p = new CollabProvider(ws.api.scratchCollabUrl(id), { name: ws.user.name, color: avatarColour(ws.user.name) })
    p.on('gone', actor => {
      s.current.done = true
      notify(actor ? `${actor} deleted this note.` : 'This note was deleted.')
      navigate(routes.scratchpad(ws.slug))
    })
    p.awareness.on('change', () => setPeers(p.peers()))
    p.connect()
    setProvider(p)
    return () => {
      p.destroy()
      setProvider(null)
      setPeers([])
    }
  }, [editing, id, ws.api, ws.slug, ws.user.name])

  useEffect(() => ws.setWhere(scratchWhere(id), editing), [ws.setWhere, id, editing])
  useEffect(() => {
    if (note) document.title = `${note.title} · Scratchpad · ${ws.workspace.name}`
  }, [note, ws.workspace.name])

  // What is typed here is kept. Everyone holds the same document, so whoever typed stores it.
  const save = useCallback(async () => {
    const st = s.current
    clearTimeout(st.timer)
    if (st.done || !rich.current) return
    if (st.busy) {
      st.again = true
      return
    }
    const text = rich.current.getText()
    if (text === st.sent) return setStatus('saved')
    st.busy = true
    setStatus('saving')
    try {
      await ws.api.saveScratchNote(id, text)
      st.sent = text
      setStatus('saved')
    } catch (e) {
      if (isStatus(e, 400) || isStatus(e, 404)) {
        st.done = true // moved or deleted meanwhile: the live event says which
        return
      }
      setStatus('error')
      st.timer = setTimeout(save, 5000)
    } finally {
      st.busy = false
      if (st.again) {
        st.again = false
        void save()
      }
    }
  }, [ws.api, id])
  const onChange = useCallback(
    (local: boolean) => {
      if (!local) return
      setStatus('unsaved')
      clearTimeout(s.current.timer)
      s.current.timer = setTimeout(save, saveMs)
    },
    [save],
  )
  // Leaving keeps what was typed last.
  useEffect(() => {
    const st = s.current
    return () => {
      if (st.timer) {
        clearTimeout(st.timer)
        void save()
      }
    }
  }, [save])
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (status !== 'saved') e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [status])

  // Moved by someone else while open: show what it became.
  useLiveEvent(
    e => e.type === 'scratch' && e.path === id && !e.gone,
    e => {
      ws.api.scratchNote(id).then(n => {
        if (n.moved_at && !note?.moved_at) {
          s.current.done = true
          if (e.actor_id !== ws.user.id) notify(`${e.actor} moved this note to the pages.`)
        }
        // Reading: follow the text as others write. Writing: the shared document has it already.
        const follow = n.moved_at || mode === 'view'
        if (follow) s.current.sent = n.content ?? ''
        setNote(prev => (prev ? { ...n, content: follow ? n.content : prev.content } : n))
      }, () => {})
    },
  )

  if (error) {
    return (
      <div className="center-message">
        <h1>This note could not be opened</h1>
        <p>{error}</p>
        <Link to={routes.scratchpad(ws.slug)}>Go to the Scratchpad</Link>
      </div>
    )
  }
  if (!note) return <div className="center-message muted">Opening the note…</div>

  const mine = note.created_by === ws.user.id
  const canDelete = mine || ws.isAdmin
  const title = ws.scratch.find(n => n.id === id)?.title ?? note.title

  const statusLine = {
    saved: (
      <>
        <Check size={14} /> Saved
      </>
    ),
    unsaved: (
      <>
        <PenLine size={14} /> Typing…
      </>
    ),
    saving: (
      <>
        <Loader2 size={14} className="spin" /> Saving…
      </>
    ),
    error: (
      <>
        <AlertTriangle size={14} /> Not saved. Trying again…
      </>
    ),
  }[status]

  const crumbs = (
    <nav className="breadcrumbs" aria-label="Where this page is">
      <Link to={routes.scratchpad(ws.slug)}>Scratchpad</Link>
      {(note?.folder ?? '')
        .split('/')
        .filter(Boolean)
        .map((part, i) => (
          <span key={i}>
            <span className="crumb-sep">/</span>
            <span>{part}</span>
          </span>
        ))}
      <span>
        <span className="crumb-sep">/</span>
        <span className="crumb-last">{title}</span>
      </span>
    </nav>
  )

  // Done writing: keep what was typed, then read the note as it now stands.
  const finish = async () => {
    await save()
    try {
      const n = await ws.api.scratchNote(id)
      s.current.sent = n.content ?? ''
      setNote(n)
    } catch {
      // the live event or the next visit shows what happened
    }
    setMode('view')
  }

  const dialogs = (
    <>
      {dialog === 'folder' && note && (
        <MoveToFolderDialog
          note={{ ...note, title }}
          onClose={() => {
            setDialog(null)
            ws.api.scratchNote(id).then(n => setNote(prev => (prev ? { ...prev, folder: n.folder } : prev)), () => {})
          }}
        />
      )}
      {dialog === 'move' && (
        <MoveNoteDialog
          note={{ ...note, title }}
          onClose={() => setDialog(null)}
          onMoved={res => {
            s.current.done = true
            ws.refreshScratch()
            if (res.proposal) {
              notify(`Proposed as a page. It becomes official once the proposal is accepted.`)
              navigate(routes.proposal(ws.slug, res.proposal.number))
            } else {
              notify('The note is a page now.')
              ws.refresh().finally(() => navigate(routes.doc(ws.slug, res.path)))
            }
          }}
        />
      )}
      {dialog === 'delete' && (
        <ConfirmDialog
          title="Delete this note?"
          action="Delete"
          danger
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            s.current.done = true
            await ws.api.deleteScratchNote(id)
            await ws.refreshScratch()
            navigate(routes.scratchpad(ws.slug))
          }}
        >
          <p>
            <strong>{title}</strong> will be deleted for everyone{peers.length > 0 ? `, also for ${peers.map(p => p.name).join(' and ')}, who are writing in it now` : ''}. Scratchpad
            notes have no history, so this cannot be undone.
          </p>
        </ConfirmDialog>
      )}
    </>
  )

  if (moved) {
    return (
      <article className="page">
        <div className="page-head">{crumbs}</div>
        <div className="banner">
          <span>
            <ArrowRightToLine size={15} />{' '}
            {note.moved_proposal ? (
              <>
                {note.moved_by_name || 'Someone'} proposed this note as a page, <code>{note.moved_to}</code>, <When date={note.moved_at!} />. It becomes official once the
                proposal is accepted.
              </>
            ) : (
              <>
                {note.moved_by_name || 'Someone'} moved this note to the pages <When date={note.moved_at!} />. Continue there; this copy is kept as it was.
              </>
            )}
          </span>
          {note.moved_proposal ? (
            <Link to={routes.proposal(ws.slug, note.moved_proposal)} className="button small primary">
              <GitPullRequestArrow size={14} /> Open proposal #{note.moved_proposal}
            </Link>
          ) : (
            <Link to={routes.doc(ws.slug, note.moved_to!)} className="button small primary">
              Open the page
            </Link>
          )}
        </div>
        <MarkdownView source={note.content ?? ''} path="note.md" />
      </article>
    )
  }

  if (!editing) {
    const others = ws.presence.filter(p => p.path === scratchWhere(id) && p.editing && p.id !== ws.user.id)
    const names = [...new Set(others.map(p => p.name))]
    return (
      <article className="page scratch-view">
        <div className="page-head">
          {crumbs}
          <div className="page-actions">
            {canDelete && (
              <button type="button" className="button quiet" onClick={() => setDialog('delete')}>
                <Trash2 size={15} /> Delete
              </button>
            )}
            <button type="button" className="button quiet" onClick={() => setDialog('folder')}>
              <FolderInput size={15} /> Move to folder…
            </button>
            <a href={ws.api.scratchDownloadUrl(id)} className="button quiet" title="Download this note as a Markdown file">
              <Download size={15} /> Download
            </a>
            {ws.canEdit && (
              <button type="button" className="button" onClick={() => setDialog('move')}>
                <ArrowRightToLine size={15} /> Move to pages…
              </button>
            )}
            <button type="button" className="button primary" onClick={() => setMode('edit')}>
              <Pencil size={15} /> {names.length ? 'Edit with them' : 'Edit'}
            </button>
          </div>
        </div>
        {names.length > 0 && (
          <div className="banner banner-draft">
            <span>
              <Users size={15} /> {names.join(' and ')} {names.length === 1 ? 'is' : 'are'} writing in this note. What they write shows here as they go.
            </span>
          </div>
        )}
        <Byline
          label="note"
          created={{ name: note.created_by_name || 'Someone', date: note.created_at }}
          updated={note.updated_by_name ? { name: note.updated_by_name, date: note.updated_at } : null}
        />
        <p className="scratch-meta muted">
          <NotebookPen size={14} />
          <span>A Scratchpad note. Anyone who can open this workspace can edit it.</span>
        </p>
        {note.content?.trim() ? <MarkdownView source={note.content} path="note.md" /> : <p className="muted">This note is empty. Choose Edit to write in it.</p>}
        {dialogs}
      </article>
    )
  }

  return (
    <div className="edit-page scratch-page">
      <header className="edit-head">
        <div className="edit-title">
          {crumbs}
          <span className={`edit-status edit-status-${status}`} role="status">
            {statusLine}
          </span>
          {peers.length > 0 && (
            <span className="edit-peers" title={`Writing with ${peers.map(p => p.name).join(', ')}`} aria-label={`Writing with ${peers.map(p => p.name).join(', ')}`}>
              <Users size={14} />
              {peers.slice(0, 4).map(p => (
                <Avatar key={p.id} name={p.name} />
              ))}
              {peers.length > 4 && <span className="people-more">+{peers.length - 4}</span>}
            </span>
          )}
        </div>
        <div className="page-actions">
          {canDelete && (
            <button type="button" className="button quiet" onClick={() => setDialog('delete')}>
              <Trash2 size={15} /> Delete
            </button>
          )}
          <button type="button" className="button quiet" onClick={() => setDialog('folder')}>
            <FolderInput size={15} /> Move to folder…
          </button>
          {ws.canEdit && (
            <button
              type="button"
              className="button"
              onClick={async () => {
                await save()
                setDialog('move')
              }}
            >
              <ArrowRightToLine size={15} /> Move to pages…
            </button>
          )}
          <button type="button" className="button primary" onClick={finish}>
            <Check size={15} /> Done
          </button>
        </div>
      </header>
      <p className="scratch-hint">
        <NotebookPen size={14} />
        <span>
          A Scratchpad note: everyone who can open this workspace can write in it. Started by {mine ? 'you' : note.created_by_name || 'someone'} <When date={note.created_at} />.
        </span>
      </p>
      {provider && <RichEditor key={provider.doc.guid} ref={rich} initial={note.content ?? ''} base="" path="note.md" onChange={onChange} collab={provider} />}

      {dialogs}
    </div>
  )
}

/** Moving a note into the pages: which folder, what file name, and whether it is reviewed there. */
function MoveNoteDialog({ note, onClose, onMoved }: { note: ScratchNote; onClose(): void; onMoved(res: { path: string; proposal?: { number: number } }): void }) {
  const ws = useWorkspace()
  const [folder, setFolder] = useState<string | null>('')
  const [name, setName] = useState(() => pageFileName(note.title) || 'note.md')
  const [reviewed, setReviewed] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const target = folder === null ? '' : joinPath(folder, /\.(md|markdown|mdx)$/i.test(name.trim()) ? name.trim() : `${name.trim()}.md`)

  // Whether the place chosen needs a reviewer's approval: then it becomes a proposal.
  useEffect(() => {
    if (!target) return
    let current = true
    ws.api.reviewersOf([target]).then(
      r => current && setReviewed(r.needs_review ? r.required.map(q => (q.admin_only || q.reviewers.length === 0 ? 'a workspace administrator' : q.reviewers.join(' or '))).join(', and ') : null),
      () => current && setReviewed(null),
    )
    return () => {
      current = false
    }
  }, [ws.api, target])

  const submit = async () => {
    setProblem('')
    const file = target.split('/').pop() ?? ''
    const bad = nameProblem(file)
    if (bad) return setProblem(bad)
    if (isTaken(ws.entries.map(e => e.path), target)) return setProblem(`${file} already exists in ${folderLabel(ws.nav, folder ?? '')}. Choose another name or folder.`)
    setBusy(true)
    try {
      onMoved(await ws.api.moveScratchNote(note.id, target, `Add ${target} from the Scratchpad`))
    } catch (e) {
      setProblem(messageOf(e))
      setBusy(false)
    }
  }

  return (
    <Modal title={`Move “${note.title}” to the pages`} onClose={() => !busy && onClose()}>
      <form
        className="modal-body"
        onSubmit={e => {
          e.preventDefault()
          submit()
        }}
      >
        <p className="modal-intro">It becomes an official page, in git, with a history. The note stays in the Scratchpad, read only, with a link to the page.</p>
        <FolderList label="Folder" value={folder} onChange={setFolder} />
        <label className="field">
          <span>File name</span>
          <input value={name} onChange={e => setName(e.target.value)} spellCheck={false} autoComplete="off" />
        </label>
        {target && (
          <p className="hint">
            Saved as <code>{target}</code>.
          </p>
        )}
        {reviewed && (
          <p className="modal-intro">
            <GitPullRequestArrow size={14} /> Pages in {folderLabel(ws.nav, folder ?? '')} are approved by <strong>{reviewed}</strong>. The note is proposed, and becomes a page
            once the proposal is accepted.
          </p>
        )}
        {problem && <p className="form-error">{problem}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={busy || !target}>
            {busy ? 'Moving…' : reviewed ? 'Propose as a page' : 'Move to pages'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
