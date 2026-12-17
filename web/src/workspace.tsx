// Everything the pages of one workspace share: the file list, drafts, who is
// here, and the live connection that keeps them current.
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { api, ApiError, type Draft, type Features, type ScratchNote, type TreeEntry, type User, type Workspace, type WorkspaceApi } from './api'
import { setServerRenderer } from './markdown/diagrams'
import { buildNav, type NavNode } from './paths'

export interface Presence {
  id: string
  name: string
  path: string
  editing: boolean
}

export interface LiveEvent {
  type: 'head' | 'draft' | 'proposal' | 'comments' | 'access' | 'scratch' | 'code'
  commit?: string
  paths?: string[]
  path?: string
  actor?: string
  actor_id?: string
  via?: string
  /** For a draft: it was discarded. */
  gone?: boolean
  /** For a Scratchpad note: only its text changed, not its title. */
  text_only?: boolean
}

interface WorkspaceState {
  user: User
  workspace: Workspace
  slug: string
  api: WorkspaceApi
  canEdit: boolean
  isAdmin: boolean
  head: string
  cloneUrl: string
  features: Features
  entries: TreeEntry[]
  nav: NavNode[]
  showAllFiles: boolean
  setShowAllFiles(show: boolean): void
  drafts: Draft[]
  /** The Scratchpad's notes, newest change first, without their text. */
  scratch: ScratchNote[]
  /** The Scratchpad's folders, sorted, empty ones too. */
  scratchFolders: string[]
  refreshScratch(): Promise<void>
  presence: Presence[]
  connected: boolean
  openProposals: number
  /** Loads the file list again (after this browser changed something) and returns it. */
  refresh(): Promise<TreeEntry[]>
  /** Tells the others which document this person is on. Repeated as a heartbeat, which keeps an edit lock alive. */
  setWhere(path: string, editing: boolean): void
  /** Calls back when the workspace changes: a new version, a draft, a proposal. */
  onEvent(listener: (event: LiveEvent) => void): () => void
}

const Context = createContext<WorkspaceState | null>(null)

export function useWorkspace(): WorkspaceState {
  const state = useContext(Context)
  if (!state) throw new Error('useWorkspace outside a workspace')
  return state
}

/** Runs `effect` whenever a live event arrives that `matches`. */
export function useLiveEvent(matches: (event: LiveEvent) => boolean, effect: (event: LiveEvent) => void) {
  const { onEvent } = useWorkspace()
  const latest = useRef({ matches, effect })
  latest.current = { matches, effect }
  useEffect(() => onEvent(event => latest.current.matches(event) && latest.current.effect(event)), [onEvent])
}

const heartbeatMs = 15_000

export function WorkspaceProvider({ slug, user, children }: { slug: string; user: User; children: ReactNode }) {
  const wsApi = useMemo(() => api.workspace(slug), [slug])
  const [workspace, setWorkspace] = useState<Workspace | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [head, setHead] = useState('')
  const [cloneUrl, setCloneUrl] = useState('')
  const [features, setFeatures] = useState<Features>({ diagram_renderer: false, google_docs: false, google_access: false })
  const [entries, setEntries] = useState<TreeEntry[]>([])
  const [drafts, setDrafts] = useState<Draft[]>([])
  const [scratch, setScratch] = useState<ScratchNote[]>([])
  const [scratchFolders, setScratchFolders] = useState<string[]>([])
  const [presence, setPresence] = useState<Presence[]>([])
  const [connected, setConnected] = useState(false)
  const [openProposals, setOpenProposals] = useState(0)
  const [showAllFiles, setShowAll] = useState(() => localStorage.getItem('seealso.allFiles') === '1')

  const listeners = useRef(new Set<(event: LiveEvent) => void>())
  const socket = useRef<WebSocket | null>(null)
  const where = useRef({ path: '', editing: false })

  const refresh = useCallback(async () => {
    const tree = await wsApi.tree()
    setEntries(tree.entries)
    setHead(tree.commit)
    return tree.entries
  }, [wsApi])
  const refreshDrafts = useCallback(() => wsApi.drafts().then(r => setDrafts(r.drafts ?? []), () => {}), [wsApi])
  const refreshScratch = useCallback(
    () =>
      wsApi.scratchNotes().then(
        r => {
          setScratch(r.notes ?? [])
          setScratchFolders(r.folders ?? [])
        },
        () => {},
      ),
    [wsApi],
  )
  const refreshProposals = useCallback(() => wsApi.proposals().then(r => setOpenProposals(r.proposals?.length ?? 0), () => {}), [wsApi])

  useEffect(() => {
    let cancelled = false
    setWorkspace(null)
    setError(null)
    Promise.all([wsApi.info(), wsApi.tree()])
      .then(([info, tree]) => {
        if (cancelled) return
        setWorkspace(info.workspace)
        setCloneUrl(info.clone_url)
        if (info.features) setFeatures(info.features)
        setServerRenderer(info.features?.diagram_renderer ? (kind, source) => wsApi.render(kind, source) : null)
        setEntries(tree.entries)
        setHead(tree.commit)
      })
      .catch(e => !cancelled && setError(e))
    refreshDrafts()
    refreshProposals()
    refreshScratch()
    return () => {
      cancelled = true
    }
  }, [wsApi, refreshDrafts, refreshProposals, refreshScratch])

  const sendWhere = useCallback(() => {
    if (socket.current?.readyState === WebSocket.OPEN) socket.current.send(JSON.stringify({ type: 'presence', ...where.current }))
  }, [])

  // The live connection, reopened when it drops.
  useEffect(() => {
    let closed = false
    let retry = 0
    let timer: ReturnType<typeof setTimeout>
    const connect = () => {
      const ws = new WebSocket(wsApi.liveUrl())
      socket.current = ws
      ws.onopen = () => {
        setConnected(true)
        if (retry > 0) {
          // Whatever happened while disconnected was missed: load it again.
          refresh().catch(() => {})
          refreshDrafts()
          refreshScratch()
          listeners.current.forEach(l => l({ type: 'head' }))
        }
        retry = 0
        sendWhere()
      }
      ws.onmessage = message => {
        const event = JSON.parse(message.data) as LiveEvent | { type: 'presence'; users: Presence[] }
        if (event.type === 'presence') return setPresence(event.users)
        if (event.type === 'head' || event.type === 'code') refresh().catch(() => {})
        if (event.type === 'head' || event.type === 'draft') refreshDrafts()
        if (event.type === 'head' || event.type === 'proposal') refreshProposals()
        if (event.type === 'scratch' && !event.text_only) refreshScratch()
        // Roles changed: load ours again. Losing access shows "No such workspace".
        if (event.type === 'access') wsApi.info().then(info => setWorkspace(info.workspace), e => setError(e))
        listeners.current.forEach(l => l(event))
      }
      ws.onclose = e => {
        setConnected(false)
        if (e.code === 4403) {
          // The server closed it because we can no longer see this workspace.
          closed = true
          wsApi.info().then(info => setWorkspace(info.workspace), err => setError(err))
          return
        }
        if (closed) return
        retry++
        timer = setTimeout(connect, Math.min(1000 * 2 ** retry, 15_000))
      }
    }
    connect()
    const heartbeat = setInterval(sendWhere, heartbeatMs)
    return () => {
      closed = true
      clearTimeout(timer)
      clearInterval(heartbeat)
      socket.current?.close()
    }
  }, [wsApi, refresh, refreshDrafts, refreshProposals, refreshScratch, sendWhere])

  const setWhere = useCallback(
    (path: string, editing: boolean) => {
      if (where.current.path === path && where.current.editing === editing) return
      where.current = { path, editing }
      sendWhere()
    },
    [sendWhere],
  )
  const onEvent = useCallback((listener: (event: LiveEvent) => void) => {
    listeners.current.add(listener)
    return () => {
      listeners.current.delete(listener)
    }
  }, [])
  const setShowAllFiles = useCallback((show: boolean) => {
    localStorage.setItem('seealso.allFiles', show ? '1' : '0')
    setShowAll(show)
  }, [])

  const nav = useMemo(() => buildNav(entries, !showAllFiles), [entries, showAllFiles])

  if (error) {
    return (
      <div className="center-message">
        <h1>{error.status === 404 ? 'No such workspace' : 'This workspace could not be opened'}</h1>
        <p>{error.status === 404 ? `There is no workspace called “${slug}”, or you do not have access to it.` : error.message}</p>
        <a href="/">All workspaces</a>
      </div>
    )
  }
  if (!workspace) return <div className="center-message muted">Loading…</div>

  const role = workspace.role ?? 'viewer'
  const state: WorkspaceState = {
    user,
    workspace,
    slug,
    api: wsApi,
    canEdit: role === 'editor' || role === 'admin',
    isAdmin: role === 'admin',
    head,
    cloneUrl,
    features,
    entries,
    nav,
    showAllFiles,
    setShowAllFiles,
    drafts,
    scratch,
    scratchFolders,
    refreshScratch,
    presence,
    connected,
    openProposals,
    refresh,
    setWhere,
    onEvent,
  }
  return <Context.Provider value={state}>{children}</Context.Provider>
}
