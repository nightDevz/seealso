// Making pages and folders, and choosing where something goes: the dialogs
// that the navigation and a folder's own page share.
import { useMemo, useState } from 'react'
import { Folder, Home } from 'lucide-react'
import { basename, dirname, findFolder, joinPath, keepFile, nameProblem, pageFileName, titleFromPath, type NavNode } from '../paths'
import { navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { isStatus, messageOf, Modal, notify, PromptDialog } from './ui'

/**
 * Whether a file or folder with this path is already there. Upper and lower
 * case count as the same: on a Mac or on Windows, "Setup.md" and "setup.md"
 * cannot both exist in a folder once the workspace is cloned.
 */
export function isTaken(paths: Iterable<string>, path: string) {
  const wanted = path.toLowerCase()
  for (const p of paths) {
    const have = p.toLowerCase()
    if (have === wanted || have.startsWith(wanted + '/')) return true
  }
  return false
}

/** What to call a folder in a sentence: its title, or "the top level". */
export function folderLabel(nav: NavNode[], folder: string) {
  return folder ? (findFolder(nav, folder)?.title ?? basename(folder)) : 'the top level'
}

/** Asks for a title or name, makes the page or folder in `folder`, and opens it. */
export function NewItemDialog({ kind, folder, onClose }: { kind: 'page' | 'folder'; folder: string; onClose(): void }) {
  const ws = useWorkspace()
  const paths = useMemo(() => ws.entries.map(e => e.path), [ws.entries])
  const intro = folder ? (
    <>
      In <strong>{folderLabel(ws.nav, folder)}</strong>
    </>
  ) : (
    'At the top level of the workspace'
  )

  if (kind === 'folder') {
    return (
      <PromptDialog
        title="New folder"
        label="Name"
        intro={intro}
        action="Create folder"
        onClose={onClose}
        onSubmit={async typed => {
          const name = typed.replace(/\s+/g, ' ')
          const problem = nameProblem(name)
          if (problem) throw new Error(problem)
          const path = joinPath(folder, name)
          if (isTaken(paths, path)) throw new Error(`There is already something called “${name}” here.`)
          // Git keeps files, not folders, so an empty folder holds one hidden, empty file.
          await ws.api.commit('', `Create folder ${path}`, [{ path: joinPath(path, keepFile), content: '' }])
          await ws.refresh()
          navigate(routes.doc(ws.slug, path))
        }}
      />
    )
  }
  return (
    <PromptDialog
      title="New page"
      label="Title"
      intro={intro}
      hint={typed => {
        const name = pageFileName(typed)
        return name ? (
          <>
            Saved as <code>{joinPath(folder, name)}</code>
          </>
        ) : (
          'The title becomes the page’s heading and its file name.'
        )
      }}
      action="Create page"
      onClose={onClose}
      onSubmit={async typed => {
        const name = pageFileName(typed)
        const problem = nameProblem(name)
        if (problem) throw new Error(name ? problem : 'Enter a title with at least one letter or digit.')
        const path = joinPath(folder, name)
        if (isTaken(paths, path)) throw new Error(`${name} already exists here. Choose another title.`)
        const isPage = /\.(md|markdown|mdx)$/i.test(name)
        const title = name === typed ? titleFromPath(name) : typed
        const content = isPage ? `# ${title}\n` : ''
        try {
          await ws.api.commit('', `Create ${path}`, [{ path, content }])
        } catch (e) {
          if (!isStatus(e, 403) || e.code !== 'review_required') throw e
          // This folder needs review: the page starts as a draft, and is proposed from the editor.
          await ws.api.putDraft(path, content, ws.head, { shared: true })
          notify('Pages in this folder are reviewed: write the page, then propose it.')
          navigate(routes.edit(ws.slug, path))
          return
        }
        await ws.refresh()
        navigate(routes.edit(ws.slug, path))
      }}
    />
  )
}

interface Place {
  path: string
  title: string
  depth: number
}

function places(nodes: NavNode[], depth: number): Place[] {
  return nodes.filter(n => n.kind === 'folder').flatMap(n => [{ path: n.path, title: n.title, depth }, ...places(n.children, depth + 1)])
}

/** Every folder of the workspace as a list to choose one from, the top level first. */
export function FolderList({ label, value, onChange, disabled, note }: { label: string; value: string | null; onChange(folder: string): void; disabled?(folder: string): boolean; note?(folder: string): string }) {
  const ws = useWorkspace()
  const all: Place[] = [{ path: '', title: 'Top level', depth: 0 }, ...places(ws.nav, 1)]
  return (
    <div className="place-list" role="radiogroup" aria-label={label}>
      {all.map(place => {
        const off = disabled?.(place.path) ?? false
        const said = note?.(place.path)
        return (
          <label key={place.path} className={`place${off ? ' disabled' : ''}${value === place.path ? ' chosen' : ''}`} style={{ paddingLeft: 10 + place.depth * 18 }}>
            <input type="radio" name="place" checked={value === place.path} disabled={off} onChange={() => onChange(place.path)} />
            {place.path ? <Folder size={15} /> : <Home size={15} />}
            <span className="place-title">{place.title}</span>
            {said && <span className="muted">{said}</span>}
          </label>
        )
      })}
    </div>
  )
}

/** Lets someone pick the folder to move a page or folder into: what dragging does, without dragging. */
export function MoveToDialog({ node, onClose, onMove }: { node: NavNode; onClose(): void; onMove(folder: string): Promise<void> }) {
  const [dest, setDest] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const here = dirname(node.path)
  const submit = async () => {
    if (dest === null) return
    setBusy(true)
    setError('')
    try {
      await onMove(dest)
      onClose()
    } catch (err) {
      setError(messageOf(err))
      setBusy(false)
    }
  }
  return (
    <Modal title={`Move “${node.title}”`} onClose={onClose}>
      <div className="modal-body">
        <FolderList
          label="Move to"
          value={dest}
          onChange={setDest}
          disabled={place => (node.kind === 'folder' && (place === node.path || place.startsWith(node.path + '/'))) || place === here}
          note={place => (place === here ? 'it is here now' : '')}
        />
        {error && <p className="form-error">{error}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="button primary" disabled={busy || dest === null} onClick={submit}>
            Move
          </button>
        </div>
      </div>
    </Modal>
  )
}
