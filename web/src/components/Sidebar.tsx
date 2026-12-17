// The navigation: the workspace's folders and pages, built from the file list.
// It is also where they are organised, the way files are in a file manager:
// select a folder and make a page or a folder in it, drag things from one
// folder to another, rename in place, or drop files in from the computer.
import { ScratchSection } from './scratch'
import { SummaryMark } from './summary'
import { CodeMark } from './covers'
import { useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from 'react'
import {
  AppWindow,
  ChevronRight,
  Download,
  File,
  FilePlus,
  FileText,
  Film,
  Folder,
  FolderInput,
  FolderPlus,
  Image as ImageIcon,
  MoreHorizontal,
  Pencil,
  TextCursorInput,
  Trash2,
  Upload,
} from 'lucide-react'
import { basename, dirname, extension, hasFileEnding, isArtifactPath, isIndexName, joinPath, keepFile, nameProblem, type NavNode } from '../paths'
import { Link, navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { drawingKindOf } from '../viewers/drawings'
import { LinkGoogleDocDialog } from './google'
import { folderLabel, isTaken, MoveToDialog, NewItemDialog } from './organize'
import { Avatar, ConfirmDialog, ContextMenu, download, notify, notifyError, type MenuItem } from './ui'

type Dialog =
  | { type: 'new'; kind: 'page' | 'folder'; folder: string }
  | { type: 'google'; folder: string }
  | { type: 'moveTo'; node: NavNode }
  | { type: 'delete'; node: NavNode }
  | null

const iconFor = (kind: NavNode['kind'], google = false, path = '') =>
  google ? (
    <FileText size={15} className="icon-google" aria-label="Google Doc" />
  ) : kind === 'markdown' ? (
    <FileText size={15} />
  ) : isArtifactPath(path) ? (
    <AppWindow size={15} aria-label="Artifact" />
  ) : kind === 'image' ? (
    <ImageIcon size={15} />
  ) : kind === 'video' ? (
    <Film size={15} />
  ) : (
    <File size={15} />
  )

const linksNote = (updated: string[]) => (updated.length ? ` Links in ${updated.length === 1 ? '1 page' : `${updated.length} pages`} were updated to match.` : '')

/** The text field a row turns into while it is being renamed. Enter or clicking away renames, Escape does not. */
function RenameField({ node, onDone }: { node: NavNode; onDone(name: string | null): void }) {
  const name = basename(node.path)
  const input = useRef<HTMLInputElement>(null)
  const finished = useRef(false)
  useEffect(() => {
    const el = input.current!
    el.focus()
    // Select the name without its ending, the part people change.
    const dot = node.kind === 'folder' ? -1 : name.lastIndexOf('.')
    el.setSelectionRange(0, dot > 0 ? dot : name.length)
  }, [name, node.kind])
  const finish = (value: string | null) => {
    if (finished.current) return
    finished.current = true
    onDone(value)
  }
  return (
    <input
      ref={input}
      className="nav-rename"
      defaultValue={name}
      aria-label={`New name for ${name}`}
      spellCheck={false}
      autoComplete="off"
      onKeyDown={e => {
        if (e.key === 'Enter') finish(e.currentTarget.value)
        else if (e.key === 'Escape') finish(null)
      }}
      onBlur={e => finish(e.currentTarget.value)}
    />
  )
}

export function Sidebar({ activePath }: { activePath: string }) {
  const ws = useWorkspace()
  const { slug, nav, entries, canEdit } = ws
  const storageKey = `seealso.closed.${slug}`
  const [closed, setClosed] = useState<Set<string>>(() => new Set(JSON.parse(localStorage.getItem(storageKey) ?? '[]')))
  const [dialog, setDialog] = useState<Dialog>(null)
  const [menu, setMenu] = useState<{ node: NavNode | null; x: number; y: number } | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [dragged, setDragged] = useState<string | null>(null)
  const [dropTarget, setDropTarget] = useState<string | null>(null)
  const dragging = useRef<string | null>(null)
  const picker = useRef<HTMLInputElement>(null)
  const googleDocs = useMemo(() => new Set(entries.filter(e => e.google).map(e => e.path)), [entries])
  // Markdown pages, for their summary marks (a Google Doc copy keeps none).
  const pages = useMemo(() => new Map(entries.filter(e => e.kind === 'markdown' && !e.google).map(e => [e.path, e])), [entries])
  const pickFolder = useRef('')
  const hover = useRef<{ path: string; timer: ReturnType<typeof setTimeout> } | null>(null)

  // Opening a page opens the folders above it.
  useEffect(() => {
    setClosed(prev => {
      const next = new Set(prev)
      let dir = dirname(activePath)
      let changed = false
      while (dir) {
        changed = next.delete(dir) || changed
        dir = dirname(dir)
      }
      return changed ? next : prev
    })
  }, [activePath])
  useEffect(() => localStorage.setItem(storageKey, JSON.stringify([...closed])), [closed, storageKey])

  const setOpen = (path: string, open: boolean) =>
    setClosed(prev => {
      if (prev.has(path) !== open) return prev
      const next = new Set(prev)
      if (open) next.delete(path)
      else next.add(path)
      return next
    })

  const drafts = useMemo(() => new Set(ws.drafts.filter(d => d.changed).map(d => d.path)), [ws.drafts])
  const others = useMemo(() => ws.presence.filter(p => p.id !== ws.user.id && p.path), [ws.presence, ws.user.id])
  const paths = useMemo(() => entries.map(e => e.path), [entries])
  const byPath = useMemo(() => {
    const map = new Map<string, NavNode>()
    const walk = (nodes: NavNode[]) =>
      nodes.forEach(n => {
        map.set(n.path, n)
        walk(n.children)
      })
    walk(nav)
    return map
  }, [nav])

  // Where new things go: the selected folder, or the folder of the selected page.
  const currentFolder = useMemo(() => {
    if (!activePath) return ''
    return paths.includes(activePath) || !paths.some(p => p.startsWith(activePath + '/')) ? dirname(activePath) : activePath
  }, [activePath, paths])
  const label = (folder: string) => folderLabel(nav, folder)

  // ---- moving, renaming, uploading --------------------------------------------

  /** Moves a page or folder to a new path and follows it if it is the one on screen. */
  const moveTo = async (node: NavNode, to: string) => {
    const from = node.path
    if (to.toLowerCase() !== from.toLowerCase() && isTaken(paths, to)) {
      throw new Error(`There is already something called “${basename(to)}” ${dirname(to) ? `in ${label(dirname(to))}` : 'at the top level'}.`)
    }
    const moved = await ws.api.move(from, to)
    // A folder that was closed stays closed under its new name.
    setClosed(prev => new Set([...prev].map(p => (p === from || p.startsWith(from + '/') ? to + p.slice(from.length) : p))))
    const now = await ws.refresh()
    if (activePath === from || activePath.startsWith(from + '/')) navigate(routes.doc(slug, to + activePath.slice(from.length)), { replace: true })
    return { updated: moved.links_updated ?? [], entries: now }
  }

  const moveInto = async (node: NavNode, folder: string) => {
    const { updated } = await moveTo(node, joinPath(folder, basename(node.path)))
    if (folder) setOpen(folder, true)
    notify(`Moved “${node.title}” to ${label(folder)}.${linksNote(updated)}`)
  }

  const rename = async (node: NavNode, typed: string) => {
    const old = basename(node.path)
    let name = typed.trim().replace(/\s+/g, ' ')
    if (!name || name === old) return
    // A file keeps its ending unless a new one is given: "notes" for "draft.md" means "notes.md".
    const ending = old.includes('.') ? old.slice(old.lastIndexOf('.')) : ''
    if (node.kind !== 'folder' && ending && !name.toLowerCase().endsWith(ending.toLowerCase())) {
      const given = extension(name)
      const isEnding = node.kind === 'markdown' ? hasFileEnding(name) : given !== '' && given.length <= 8 && !given.includes(' ')
      if (!isEnding) name += ending
    }
    const problem = nameProblem(name)
    if (problem) throw new Error(problem)
    const to = joinPath(dirname(node.path), name)
    const { updated, entries: now } = await moveTo(node, to)
    // The list shows a page's title. If that is written in the page, a new file name does not change it: say so.
    const page = node.kind === 'folder' ? node.index && joinPath(to, basename(node.index)) : node.kind === 'markdown' && to
    const titled = page && now.find(e => e.path === page)?.title === node.title
    notify(`Renamed to “${name}”.${titled ? ` The name shown is still “${node.title}”: that is the title written in the page.` : ''}${linksNote(updated)}`)
  }

  /** Adds files from the computer to a folder. */
  const upload = async (folder: string, files: File[], skippedFolders: number) => {
    if (skippedFolders) notify('Folders cannot be dropped in yet. Drop the files that are inside them.', 'error')
    if (!files.length) return
    let hidden = 0
    for (const file of files) {
      const added = await ws.api.upload(folder, file)
      if (!/\.(md|markdown|mdx)$/i.test(added.path)) hidden++
    }
    await ws.refresh()
    if (folder) setOpen(folder, true)
    // Pictures and other files are left out of the list unless asked for; show what was just added.
    if (hidden && !ws.showAllFiles) ws.setShowAllFiles(true)
    notify(`Added ${files.length === 1 ? `“${files[0].name}”` : `${files.length} files`} to ${label(folder)}.`)
  }

  const run = (work: () => Promise<void>) => work().catch(notifyError)

  // ---- dragging ---------------------------------------------------------------

  /** The folder a drag is over: a folder's row, anything inside an open folder, or the top level. */
  const folderAt = (e: DragEvent) => (e.target as HTMLElement).closest<HTMLElement>('[data-folder]')?.dataset.folder ?? ''
  const canDrop = (from: string, folder: string) => folder !== dirname(from) && folder !== from && !folder.startsWith(from + '/')
  const carriesFiles = (e: DragEvent) => !dragging.current && e.dataTransfer.types.includes('Files')
  const stopHover = () => {
    if (hover.current) clearTimeout(hover.current.timer)
    hover.current = null
  }
  const endDrag = () => {
    stopHover()
    dragging.current = null
    setDragged(null)
    setDropTarget(null)
  }

  const dragStart = (e: DragEvent, node: NavNode) => {
    e.dataTransfer.setData('text/plain', node.path)
    e.dataTransfer.effectAllowed = 'move'
    dragging.current = node.path
    // Changing the page in the same moment the drag starts can make the browser call it off.
    setTimeout(() => dragging.current === node.path && setDragged(node.path))
  }
  const dragOver = (e: DragEvent) => {
    const from = dragging.current
    if (!canEdit || (!from && !carriesFiles(e))) return
    const folder = folderAt(e)
    if (from && !canDrop(from, folder)) {
      stopHover()
      setDropTarget(null)
      return
    }
    e.preventDefault()
    e.dataTransfer.dropEffect = from ? 'move' : 'copy'
    setDropTarget(folder)
    // Resting on a closed folder opens it, to reach a folder inside.
    if (folder && closed.has(folder)) {
      if (hover.current?.path !== folder) {
        stopHover()
        hover.current = { path: folder, timer: setTimeout(() => setOpen(folder, true), 650) }
      }
    } else stopHover()
  }
  const dragLeave = (e: DragEvent) => {
    if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
      stopHover()
      setDropTarget(null)
    }
  }
  const drop = (e: DragEvent) => {
    const from = dragging.current
    const folder = folderAt(e)
    const dropped = from ? [] : [...e.dataTransfer.items].filter(item => item.kind === 'file')
    const folders = dropped.filter(item => item.webkitGetAsEntry?.()?.isDirectory)
    const files = dropped.filter(item => !folders.includes(item)).flatMap(item => item.getAsFile() ?? [])
    endDrag()
    if (!canEdit || (!from && !dropped.length)) return
    e.preventDefault()
    const node = from ? byPath.get(from) : undefined
    if (node && canDrop(node.path, folder)) run(() => moveInto(node, folder))
    else if (!from) run(() => upload(folder, files, folders.length))
  }

  // ---- menus ------------------------------------------------------------------

  const itemsFor = (node: NavNode | null): MenuItem[] => {
    const items: MenuItem[] = []
    const folder = node === null ? '' : node.kind === 'folder' ? node.path : null
    // Everyone who can read can download; the rest is for editors.
    const saving: MenuItem =
      folder !== null
        ? { label: node ? 'Download as zip' : 'Download all pages (zip)', icon: <Download size={15} />, onSelect: () => download(ws.api.archiveUrl(folder)) }
        : { label: 'Download', icon: <Download size={15} />, onSelect: () => download(ws.api.rawUrl(node!.path, undefined, true)) }
    if (!canEdit) return [saving]
    if (folder !== null) {
      items.push({ label: 'New page', icon: <FilePlus size={15} />, onSelect: () => setDialog({ type: 'new', kind: 'page', folder }) })
      items.push({ label: 'New folder', icon: <FolderPlus size={15} />, onSelect: () => setDialog({ type: 'new', kind: 'folder', folder }) })
      items.push({
        label: 'Upload files…',
        icon: <Upload size={15} />,
        onSelect: () => {
          pickFolder.current = folder
          picker.current?.click()
        },
      })
      if (ws.features.google_docs) items.push({ label: 'Link a Google Doc…', icon: <FileText size={15} />, onSelect: () => setDialog({ type: 'google', folder }) })
    }
    if (!node) return [...items, { ...saving, divider: true }]
    const isFolder = node.kind === 'folder'
    const frontPage = !isFolder && !dirname(node.path) && isIndexName(basename(node.path))
    if ((node.kind === 'markdown' || node.kind === 'text') && !googleDocs.has(node.path) && !drawingKindOf(node.path))
      items.push({ label: 'Edit', icon: <Pencil size={15} />, onSelect: () => navigate(routes.edit(slug, node.path)) })
    items.push({ label: isFolder ? 'Rename' : 'Rename file', icon: <TextCursorInput size={15} />, divider: isFolder, onSelect: () => setRenaming(node.path) })
    if (!frontPage) items.push({ label: 'Move to…', icon: <FolderInput size={15} />, onSelect: () => setDialog({ type: 'moveTo', node }) })
    items.push(saving)
    items.push({ label: 'Delete', icon: <Trash2 size={15} />, danger: true, divider: true, onSelect: () => setDialog({ type: 'delete', node }) })
    return items
  }
  const openMenu = (e: MouseEvent, node: NavNode | null, under?: boolean) => {
    e.preventDefault()
    e.stopPropagation()
    const box = e.currentTarget.getBoundingClientRect()
    setMenu(under ? { node, x: box.left, y: box.bottom + 4 } : { node, x: e.clientX, y: e.clientY })
  }

  // ---- the list ---------------------------------------------------------------

  const renderNodes = (nodes: NavNode[], depth: number) => (
    <ul role={depth === 0 ? 'tree' : 'group'}>
      {nodes.map(node => {
        const isFolder = node.kind === 'folder'
        const target = isFolder ? (node.index ?? node.path) : node.path
        const active = activePath === target || (isFolder && activePath === node.path)
        const open = isFolder && !closed.has(node.path)
        const here = others.filter(p => p.path === target)
        const frontPage = !isFolder && depth === 0 && isIndexName(basename(node.path))
        const isRenaming = renaming === node.path
        return (
          <li
            key={node.path}
            role="treeitem"
            aria-expanded={isFolder ? open : undefined}
            aria-selected={active}
            data-folder={isFolder ? node.path : undefined}
            className={isFolder && dropTarget === node.path ? 'drop-target' : undefined}
          >
            <div
              className={`nav-row${active ? ' active' : ''}${dragged === node.path ? ' dragged' : ''}${menu?.node === node ? ' menu-open' : ''}`}
              style={{ paddingLeft: 8 + depth * 14 }}
              data-path={node.path}
              draggable={canEdit && !frontPage && !isRenaming}
              onDragStart={e => dragStart(e, node)}
              onDragEnd={endDrag}
              onContextMenu={e => openMenu(e, node)}
            >
              {isFolder ? (
                <button type="button" className="nav-toggle" onClick={() => setOpen(node.path, !open)} aria-label={open ? `Close ${node.title}` : `Open ${node.title}`}>
                  <ChevronRight size={14} className={open ? 'turned' : undefined} />
                </button>
              ) : (
                <span className="nav-icon">{iconFor(node.kind, googleDocs.has(node.path), node.path)}</span>
              )}
              {isRenaming ? (
                <>
                  {isFolder && <Folder size={15} className="nav-folder" />}
                  <RenameField
                    node={node}
                    onDone={name => {
                      setRenaming(null)
                      if (name !== null) run(() => rename(node, name))
                    }}
                  />
                </>
              ) : (
                <Link
                  to={routes.doc(slug, target)}
                  className="nav-link"
                  title={node.path}
                  draggable={false}
                  onClick={() => isFolder && setOpen(node.path, true)}
                  onKeyDown={e => {
                    if (e.key === 'F2' && canEdit) {
                      e.preventDefault()
                      setRenaming(node.path)
                    }
                  }}
                >
                  {isFolder && <Folder size={15} className="nav-folder" />}
                  <span className="nav-title">{node.title}</span>
                  {pages.has(target) && <SummaryMark entry={pages.get(target)!} />}
                  {pages.has(target) && <CodeMark entry={pages.get(target)!} />}
                </Link>
              )}
              {drafts.has(target) && <span className="draft-dot" title="Has an unsaved draft" />}
              {here.slice(0, 2).map(p => (
                <Avatar key={p.id} name={p.name} editing={p.editing} title={`${p.name} is ${p.editing ? 'editing' : 'reading'} this`} />
              ))}
              {!isRenaming && (
                <button
                  type="button"
                  className="icon-button nav-more"
                  aria-label={`Actions for ${node.title}`}
                  aria-haspopup="menu"
                  aria-expanded={menu?.node === node}
                  onClick={e => openMenu(e, node, true)}
                >
                  <MoreHorizontal size={15} />
                </button>
              )}
            </div>
            {isFolder &&
              open &&
              (node.children.length ? (
                renderNodes(node.children, depth + 1)
              ) : (
                <p className="nav-empty" style={{ paddingLeft: 30 + (depth + 1) * 14 }}>
                  {paths.some(p => p.startsWith(node.path + '/') && basename(p) !== keepFile) ? 'No pages' : 'Empty'}
                </p>
              ))}
          </li>
        )
      })}
    </ul>
  )

  return (
    <nav className="sidebar" aria-label="Pages">
      <div className="sidebar-head">
        <span>Pages</span>
        {canEdit && (
          <span className="sidebar-actions">
            <button
              type="button"
              className="icon-button"
              onClick={() => setDialog({ type: 'new', kind: 'page', folder: currentFolder })}
              aria-label="New page"
              title={`New page in ${label(currentFolder)}`}
            >
              <FilePlus size={16} />
            </button>
            <button
              type="button"
              className="icon-button"
              onClick={() => setDialog({ type: 'new', kind: 'folder', folder: currentFolder })}
              aria-label="New folder"
              title={`New folder in ${label(currentFolder)}`}
            >
              <FolderPlus size={16} />
            </button>
          </span>
        )}
      </div>
      <div
        className={`sidebar-tree${dropTarget === '' ? ' drop-target' : ''}`}
        data-folder=""
        onDragOver={dragOver}
        onDragLeave={dragLeave}
        onDrop={drop}
        onContextMenu={e => openMenu(e, null)}
      >
        {nav.length ? renderNodes(nav, 0) : <p className="sidebar-empty">No pages yet.</p>}
        {dragged && dirname(dragged) !== '' && <div className="drop-top">Drop here to move it to the top level</div>}
      </div>
      <label className="sidebar-foot">
        <input type="checkbox" checked={ws.showAllFiles} onChange={e => ws.setShowAllFiles(e.target.checked)} />
        Show images and other files
      </label>
      <ScratchSection activePath={activePath} />

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          label={menu.node ? `Actions for ${menu.node.title}` : 'Actions for the top level'}
          items={itemsFor(menu.node)}
          onClose={() => setMenu(null)}
        />
      )}
      <input
        ref={picker}
        type="file"
        multiple
        hidden
        onChange={e => {
          const files = [...(e.target.files ?? [])]
          e.target.value = ''
          if (files.length) run(() => upload(pickFolder.current, files, 0))
        }}
      />
      {dialog?.type === 'google' && <LinkGoogleDocDialog folder={dialog.folder} onClose={() => setDialog(null)} />}
      {dialog?.type === 'new' && <NewItemDialog kind={dialog.kind} folder={dialog.folder} onClose={() => setDialog(null)} />}
      {dialog?.type === 'moveTo' && <MoveToDialog node={dialog.node} onClose={() => setDialog(null)} onMove={folder => moveInto(dialog.node, folder)} />}
      {dialog?.type === 'delete' && (
        <ConfirmDialog
          title={`Delete ${dialog.node.kind === 'folder' ? 'folder' : basename(dialog.node.path)}?`}
          action="Delete"
          danger
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            const path = dialog.node.path
            await ws.api.remove(path)
            await ws.refresh()
            // Whoever was looking at it lands in the folder it was in.
            if (activePath === path || activePath.startsWith(path + '/'))
              navigate(dirname(path) ? routes.doc(slug, dirname(path)) : routes.workspace(slug), { replace: true })
          }}
        >
          <p>
            <strong>{dialog.node.kind === 'folder' ? `${dialog.node.title} and everything in it` : dialog.node.title}</strong> will be removed from the workspace. Earlier
            versions stay in the history and can be restored.
          </p>
        </ConfirmDialog>
      )}
    </nav>
  )
}
