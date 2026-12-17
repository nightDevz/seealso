// The Scratchpad's pieces outside its own pages: the sidebar section, its
// folders, and the dialogs that start a note or a folder or move a note. The
// pages themselves are in pages/ScratchPage.tsx.
import { useEffect, useState, type DragEvent, type MouseEvent, type ReactNode } from 'react'
import { ChevronRight, Download, FilePlus, Folder, FolderInput, FolderPlus, MoreHorizontal, NotebookPen, Pencil, Plus, Trash2 } from 'lucide-react'
import type { ScratchNote } from '../api'
import { Link, navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { Avatar, ConfirmDialog, ContextMenu, Modal, download, PromptDialog, messageOf, notify, notifyError, type MenuItem } from './ui'
import { ScratchResizer, useScratchShare } from './SidebarResizer'

/** Where someone is, for the others: a note is not a path in the pages. */
export const scratchWhere = (id: string) => `~scratch/${id}`
export const scratchIdOf = (where: string) => (where.startsWith('~scratch/') ? where.slice('~scratch/'.length) : '')

/** A folder's own name: the last part of its path. */
export const folderName = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const parentOf = (path: string) => (path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '')
const join = (folder: string, name: string) => (folder ? `${folder}/${name}` : name)
const byTitle = (a: ScratchNote, b: ScratchNote) => a.title.localeCompare(b.title, undefined, { sensitivity: 'base', numeric: true })

/** One level of the Scratchpad: its folders and its notes. */
export interface ScratchLevel {
  path: string
  folders: ScratchLevel[]
  notes: ScratchNote[]
}

/** The Scratchpad as a tree of folders, from its folder list and its notes (those still being written). */
export function scratchTree(folders: string[], notes: ScratchNote[]): ScratchLevel {
  const top: ScratchLevel = { path: '', folders: [], notes: [] }
  const levels = new Map<string, ScratchLevel>([['', top]])
  const level = (path: string): ScratchLevel => {
    let l = levels.get(path)
    if (!l) {
      l = { path, folders: [], notes: [] }
      levels.set(path, l)
      level(parentOf(path)).folders.push(l)
    }
    return l
  }
  for (const f of folders) level(f)
  for (const n of notes) level(n.folder ?? '').notes.push(n)
  for (const l of levels.values()) {
    l.folders.sort((a, b) => folderName(a.path).localeCompare(folderName(b.path), undefined, { sensitivity: 'base', numeric: true }))
    l.notes.sort(byTitle)
  }
  return top
}

/** How many notes a folder holds, with those in its folders. */
export const noteCount = (l: ScratchLevel): number => l.notes.length + l.folders.reduce((n, f) => n + noteCount(f), 0)

/** A folder as people read it: "Planning › Q3", or "the top of the Scratchpad". */
export const folderLabel = (path: string) => (path ? path.split('/').join(' › ') : 'the top of the Scratchpad')

/** "New note": asks for a title, makes the note in folder and opens it. */
export function NewNoteDialog({ folder = '', onClose }: { folder?: string; onClose(): void }) {
  const ws = useWorkspace()
  return (
    <PromptDialog
      title="New note in the Scratchpad"
      label="Title"
      intro={`${folder ? `In ${folderLabel(folder)}. ` : ''}Everyone who can open this workspace can read it and write in it with you. Move it to the pages when it is ready.`}
      action="Create note"
      onClose={onClose}
      onSubmit={async title => {
        const note = await ws.api.createScratchNote(title, folder)
        await ws.refreshScratch()
        navigate(`${routes.scratch(ws.slug, note.id)}?new=1`) // straight into writing
      }}
    />
  )
}

/** A new folder, in parent ("" for the top), or a new name for an existing one. */
export function ScratchFolderDialog({ parent = '', renaming, onClose }: { parent?: string; renaming?: string; onClose(): void }) {
  const ws = useWorkspace()
  return (
    <PromptDialog
      title={renaming ? `Rename “${folderName(renaming)}”` : 'New folder in the Scratchpad'}
      label="Name"
      initial={renaming ? folderName(renaming) : ''}
      intro={renaming ? 'Its notes and folders go with it.' : parent ? `In ${folderLabel(parent)}.` : undefined}
      action={renaming ? 'Rename' : 'Create folder'}
      onClose={onClose}
      onSubmit={async name => {
        if (!name || name.includes('/')) throw new Error(name ? 'A folder name cannot contain “/”.' : 'A folder needs a name.')
        if (renaming) await ws.api.renameScratchFolder(renaming, join(parentOf(renaming), name))
        else await ws.api.createScratchFolder(join(parent, name))
        await ws.refreshScratch()
      }}
    />
  )
}

/** Deleting a folder: only an empty one. */
export function DeleteScratchFolderDialog({ path, onClose }: { path: string; onClose(): void }) {
  const ws = useWorkspace()
  const level = findLevel(scratchTree(ws.scratchFolders, ws.scratch.filter(n => !n.moved_at)), path) ?? { path, folders: [], notes: [] }
  const held = noteCount(level)
  if (held > 0) {
    return (
      <Modal title={`“${folderName(path)}” is not empty`} onClose={onClose}>
        <div className="modal-body">
          <p className="modal-intro">
            It holds {held} note{held === 1 ? '' : 's'}. Move {held === 1 ? 'it' : 'them'} to another folder, or delete {held === 1 ? 'it' : 'them'}, first.
          </p>
          <div className="modal-actions">
            <button type="button" className="button primary" onClick={onClose}>
              OK
            </button>
          </div>
        </div>
      </Modal>
    )
  }
  return (
    <ConfirmDialog
      title={`Delete the folder “${folderName(path)}”?`}
      action="Delete"
      danger
      onClose={onClose}
      onConfirm={async () => {
        await ws.api.deleteScratchFolder(path)
        await ws.refreshScratch()
      }}
    >
      <p>{level.folders.length ? 'The folder and the empty folders in it are removed.' : 'The folder is empty; it is removed.'} No note changes.</p>
    </ConfirmDialog>
  )
}

export function findLevel(l: ScratchLevel, path: string): ScratchLevel | null {
  if (l.path === path) return l
  for (const f of l.folders) {
    if (path === f.path || path.startsWith(f.path + '/')) return findLevel(f, path)
  }
  return null
}

/** Putting a note in another folder of the Scratchpad. */
export function MoveToFolderDialog({ note, onClose }: { note: ScratchNote; onClose(): void }) {
  const ws = useWorkspace()
  const [folder, setFolder] = useState(note.folder ?? '')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const options = ['', ...ws.scratchFolders]
  return (
    <Modal title={`Move “${note.title}” to a folder`} onClose={() => !busy && onClose()}>
      <form
        className="modal-body"
        onSubmit={async e => {
          e.preventDefault()
          setBusy(true)
          try {
            await ws.api.setScratchFolder(note.id, folder)
            await ws.refreshScratch()
            notify(`Moved to ${folderLabel(folder)}.`)
            onClose()
          } catch (err) {
            setProblem(messageOf(err))
            setBusy(false)
          }
        }}
      >
        <p className="modal-intro">It stays in the Scratchpad; only its folder changes. To make it an official page, use Move to pages.</p>
        <div className="scratch-folder-pick" role="radiogroup" aria-label="Folder">
          {options.map(f => (
            <label key={f || '(top)'} className={`scratch-folder-option${f === folder ? ' chosen' : ''}`} style={{ paddingLeft: 10 + (f ? f.split('/').length : 0) * 16 }}>
              <input type="radio" name="scratch-folder" checked={f === folder} onChange={() => setFolder(f)} />
              {f ? <Folder size={15} /> : <NotebookPen size={15} />}
              <span>{f ? folderName(f) : 'Top of the Scratchpad'}</span>
            </label>
          ))}
        </div>
        {problem && <p className="form-error">{problem}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={busy || folder === (note.folder ?? '')}>
            {busy ? 'Moving…' : 'Move'}
          </button>
        </div>
      </form>
    </Modal>
  )
}

const shown = 50
const dragType = 'application/x-seealso-scratch-note'
type Dialog = { type: 'note' | 'folder'; folder: string } | { type: 'rename' | 'delete'; folder: string } | { type: 'move'; note: ScratchNote }

/** Folders closed in the sidebar, kept per workspace in this browser. */
function useClosedFolders(slug: string) {
  const key = `seealso.scratchClosed.${slug}`
  const [closed, setClosed] = useState<Set<string>>(() => {
    try {
      return new Set(JSON.parse(localStorage.getItem(key) ?? '[]'))
    } catch {
      return new Set()
    }
  })
  const set = (path: string, open: boolean) =>
    setClosed(prev => {
      const next = new Set(prev)
      if (open) next.delete(path)
      else next.add(path)
      localStorage.setItem(key, JSON.stringify([...next]))
      return next
    })
  return [closed, set] as const
}

/** The sidebar's Scratchpad: its folders and the notes in progress, under the pages. */
export function ScratchSection({ activePath }: { activePath: string }) {
  const ws = useWorkspace()
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const [menu, setMenu] = useState<{ items: MenuItem[]; label: string; key: string; x: number; y: number } | null>(null)
  const [dragged, setDragged] = useState<string | null>(null)
  const [dropTarget, setDropTarget] = useState<string | null>(null)
  const [closed, setOpen] = useClosedFolders(ws.slug)
  const open = ws.scratch.filter(n => !n.moved_at)
  const tree = scratchTree(ws.scratchFolders, open)
  const active = scratchIdOf(activePath)
  const activeFolder = open.find(n => n.id === active)?.folder ?? ''
  const [share, setShare] = useScratchShare()

  // The folders around the note being read open by themselves.
  useEffect(() => {
    if (!activeFolder) return
    const parts = activeFolder.split('/')
    parts.forEach((_, i) => {
      const p = parts.slice(0, i + 1).join('/')
      if (closed.has(p)) setOpen(p, true)
    })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeFolder])

  const openMenu = (e: MouseEvent, key: string, label: string, items: MenuItem[], under?: boolean) => {
    e.preventDefault()
    e.stopPropagation()
    const box = e.currentTarget.getBoundingClientRect()
    setMenu(under ? { items, label, key, x: box.left, y: box.bottom + 4 } : { items, label, key, x: e.clientX, y: e.clientY })
  }
  const folderItems = (path: string): MenuItem[] => [
    { label: 'New note here', icon: <FilePlus size={14} />, onSelect: () => setDialog({ type: 'note', folder: path }) },
    { label: 'New folder inside', icon: <FolderPlus size={14} />, onSelect: () => setDialog({ type: 'folder', folder: path }) },
    { label: 'Download as zip', icon: <Download size={14} />, onSelect: () => download(ws.api.scratchArchiveUrl(path)) },
    { label: 'Rename', icon: <Pencil size={14} />, divider: true, onSelect: () => setDialog({ type: 'rename', folder: path }) },
    { label: 'Delete', icon: <Trash2 size={14} />, danger: true, onSelect: () => setDialog({ type: 'delete', folder: path }) },
  ]
  const noteItems = (n: ScratchNote): MenuItem[] => [
    { label: 'Move to folder…', icon: <FolderInput size={14} />, onSelect: () => setDialog({ type: 'move', note: n }) },
    { label: 'Download', icon: <Download size={14} />, onSelect: () => download(ws.api.scratchDownloadUrl(n.id)) },
  ]

  // Dragging a note onto a folder, or onto the list for the top.
  const over = (e: DragEvent, folder: string) => {
    if (!e.dataTransfer.types.includes(dragType)) return
    e.preventDefault()
    e.stopPropagation()
    e.dataTransfer.dropEffect = 'move'
    setDropTarget(folder)
  }
  const drop = async (e: DragEvent, folder: string) => {
    const id = e.dataTransfer.getData(dragType)
    e.preventDefault()
    e.stopPropagation()
    setDropTarget(null)
    setDragged(null)
    const note = open.find(n => n.id === id)
    if (!note || (note.folder ?? '') === folder) return
    try {
      await ws.api.setScratchFolder(id, folder)
      await ws.refreshScratch()
      if (folder) setOpen(folder, true)
      notify(`Moved “${note.title}” to ${folderLabel(folder)}.`)
    } catch (err) {
      notifyError(err)
    }
  }

  let count = 0
  const renderLevel = (level: ScratchLevel, depth: number): ReactNode => (
    <ul role={depth === 0 ? 'tree' : 'group'} aria-label={depth === 0 ? 'Scratchpad notes' : undefined}>
      {level.folders.map(f => {
        const isOpen = !closed.has(f.path)
        const name = folderName(f.path)
        const n = noteCount(f)
        return (
          <li
            key={`f:${f.path}`}
            role="treeitem"
            aria-expanded={isOpen}
            className={dropTarget === f.path ? 'drop-target' : undefined}
            onDragOver={e => over(e, f.path)}
            onDragLeave={e => !e.currentTarget.contains(e.relatedTarget as Node) && setDropTarget(t => (t === f.path ? null : t))}
            onDrop={e => drop(e, f.path)}
          >
            <div
              className={`nav-row scratch-folder-row${menu?.key === `f:${f.path}` ? ' menu-open' : ''}`}
              style={{ paddingLeft: 8 + depth * 14 }}
              onContextMenu={e => openMenu(e, `f:${f.path}`, `Actions for the folder ${name}`, folderItems(f.path))}
            >
              <button type="button" className="nav-toggle" onClick={() => setOpen(f.path, !isOpen)} aria-label={isOpen ? `Close ${name}` : `Open ${name}`}>
                <ChevronRight size={14} className={isOpen ? 'turned' : undefined} />
              </button>
              <button type="button" className="nav-link scratch-folder-name" onClick={() => setOpen(f.path, !isOpen)} title={f.path}>
                <Folder size={15} className="nav-folder" />
                <span className="nav-title">{name}</span>
                {!isOpen && n > 0 && <span className="scratch-count">{n}</span>}
              </button>
              <button
                type="button"
                className="icon-button nav-more"
                aria-label={`Actions for the folder ${name}`}
                aria-haspopup="menu"
                aria-expanded={menu?.key === `f:${f.path}`}
                onClick={e => openMenu(e, `f:${f.path}`, `Actions for the folder ${name}`, folderItems(f.path), true)}
              >
                <MoreHorizontal size={15} />
              </button>
            </div>
            {isOpen && (f.folders.length || f.notes.length ? renderLevel(f, depth + 1) : <p className="nav-empty" style={{ paddingLeft: 44 + depth * 14 }}>Empty</p>)}
          </li>
        )
      })}
      {level.notes.map(n => {
        if (count++ >= shown) return null
        const here = ws.presence.filter(p => p.id !== ws.user.id && p.path === scratchWhere(n.id))
        const current = n.id === active
        return (
          <li key={n.id} role="treeitem" aria-selected={current}>
            <div
              className={`nav-row${current ? ' active' : ''}${dragged === n.id ? ' dragged' : ''}${menu?.key === n.id ? ' menu-open' : ''}`}
              style={{ paddingLeft: 8 + depth * 14 }}
              draggable
              onDragStart={e => {
                e.dataTransfer.setData(dragType, n.id)
                e.dataTransfer.effectAllowed = 'move'
                setDragged(n.id)
              }}
              onDragEnd={() => {
                setDragged(null)
                setDropTarget(null)
              }}
              onContextMenu={e => openMenu(e, n.id, `Actions for ${n.title}`, noteItems(n))}
            >
              <span className="nav-icon">
                <NotebookPen size={15} />
              </span>
              <Link to={routes.scratch(ws.slug, n.id)} className="nav-link" aria-current={current ? 'page' : undefined} draggable={false}>
                <span className="nav-title">{n.title}</span>
              </Link>
              {here.slice(0, 2).map(p => (
                <Avatar key={p.id} name={p.name} editing={p.editing} title={`${p.name} is ${p.editing ? 'writing in' : 'reading'} this`} />
              ))}
              <button
                type="button"
                className="icon-button nav-more"
                aria-label={`Actions for ${n.title}`}
                aria-haspopup="menu"
                aria-expanded={menu?.key === n.id}
                onClick={e => openMenu(e, n.id, `Actions for ${n.title}`, noteItems(n), true)}
              >
                <MoreHorizontal size={15} />
              </button>
            </div>
          </li>
        )
      })}
    </ul>
  )

  return (
    <section className="scratch-section" aria-label="Scratchpad" style={{ height: `${share * 100}%` }}>
      <ScratchResizer share={share} onChange={setShare} />
      <div className="sidebar-head">
        <Link to={routes.scratchpad(ws.slug)} className="scratch-head-link">
          Scratchpad
        </Link>
        <span className="sidebar-actions">
          <button type="button" className="icon-button" title="New note in the Scratchpad" aria-label="New note in the Scratchpad" onClick={() => setDialog({ type: 'note', folder: '' })}>
            <Plus size={16} />
          </button>
          <button type="button" className="icon-button" title="New Scratchpad folder" aria-label="New Scratchpad folder" onClick={() => setDialog({ type: 'folder', folder: '' })}>
            <FolderPlus size={16} />
          </button>
        </span>
      </div>
      <div
        className={`scratch-notes${dropTarget === '' ? ' drop-target' : ''}`}
        onDragOver={e => over(e, '')}
        onDragLeave={e => !e.currentTarget.contains(e.relatedTarget as Node) && setDropTarget(t => (t === '' ? null : t))}
        onDrop={e => drop(e, '')}
      >
        {open.length === 0 && tree.folders.length === 0 ? (
          <p className="sidebar-empty">Plans the team is still shaping. Start one with +.</p>
        ) : (
          <>
            {renderLevel(tree, 0)}
            {open.length > shown && (
              <Link to={routes.scratchpad(ws.slug)} className="scratch-all">
                All {open.length} notes
              </Link>
            )}
          </>
        )}
        {dragged && open.find(n => n.id === dragged)?.folder && <div className="drop-top">Drop here to move it to the top</div>}
      </div>
      {menu && <ContextMenu x={menu.x} y={menu.y} label={menu.label} items={menu.items} onClose={() => setMenu(null)} />}
      <ScratchDialogs dialog={dialog} onClose={() => setDialog(null)} />
    </section>
  )
}

/** The dialog open for a folder or a note, if any. */
export function ScratchDialogs({ dialog, onClose }: { dialog: Dialog | null; onClose(): void }) {
  if (!dialog) return null
  switch (dialog.type) {
    case 'note':
      return <NewNoteDialog folder={dialog.folder} onClose={onClose} />
    case 'folder':
      return <ScratchFolderDialog parent={dialog.folder} onClose={onClose} />
    case 'rename':
      return <ScratchFolderDialog renaming={dialog.folder} onClose={onClose} />
    case 'delete':
      return <DeleteScratchFolderDialog path={dialog.folder} onClose={onClose} />
    case 'move':
      return <MoveToFolderDialog note={dialog.note} onClose={onClose} />
  }
}
export type { Dialog as ScratchDialog }
