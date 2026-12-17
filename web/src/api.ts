// The server's HTTP API, typed.

export interface User {
  id: string
  email: string
  name: string
  is_admin: boolean
}
export interface AuthConfig {
  dev_login: boolean
  google: boolean
  google_domain: string
  /** Whether the landing page says who made SeeAlso. */
  maker_credit?: boolean
}
export type Role = 'viewer' | 'editor' | 'admin'
/** none: people who are not members cannot see the workspace. */
export type DefaultRole = 'none' | 'viewer' | 'editor'

export interface Person {
  id: string
  email: string
  name: string
  is_admin: boolean
  /** Named in the server's SEEALSO_ADMIN_EMAILS: cannot be removed here. */
  configured?: boolean
  /** null: added by an administrator, has not signed in yet. */
  signed_in_at: string | null
  created_at: string
  /** Deactivated by an administrator: cannot sign in; sessions and tokens are gone. */
  disabled?: boolean
}

export interface Member extends Person {
  role: Role
  /** The role comes from administering the whole installation. */
  instance: boolean
}

export interface Members {
  default_role: DefaultRole
  members: Member[]
  /** Everyone known, to suggest when adding someone. */
  people: { email: string; name: string }[]
  /** Only addresses in this domain can sign in, if set. */
  domain: string
}

export interface Workspace {
  id: string
  slug: string
  name: string
  default_role: DefaultRole
  role?: Role
}
export interface Features {
  /** The server draws PlantUML, DBML and other diagrams (Kroki). */
  diagram_renderer: boolean
  /** Google Docs can be linked on this server. */
  google_docs: boolean
  /** This person has let the app read their Google Docs. */
  google_access: boolean
  /** A Figma link on a line of its own is shown as the live design. */
  figma_embeds?: boolean
}
export interface WorkspaceInfo {
  workspace: Workspace
  head: string
  clone_url: string
  features: Features
}
export interface GoogleLink {
  file_id: string
  linked_by: string
  modified_time: string
  checked_at: string | null
  error: string
  path: string
}
export type Kind = 'markdown' | 'image' | 'video' | 'pdf' | 'office' | 'binary' | 'text'
export interface TreeEntry {
  path: string
  kind: Kind
  size: number
  title: string
  nav_order?: number
  /** Kept in the large-file store; git holds a pointer. */
  media?: boolean
  /** A copy of a Google Doc. */
  google?: boolean
  /** A Markdown page's summary, and whether its text changed since. */
  summary?: string
  summary_stale?: boolean
  /** The code the page covers changed after the page was last updated. */
  code_changed?: boolean
}
export interface Tree {
  commit: string
  entries: TreeEntry[]
}
export interface Heading {
  level: number
  text: string
  id: string
}
export interface Version {
  commit: string
  author: string
  email: string
  date: string
  message: string
}
/** A document in the Scratchpad: still being planned, written together, not yet a page. */
export interface ScratchNote {
  id: string
  title: string
  /** Its folder in the Scratchpad, like "Planning/Q3"; "" is the top. */
  folder: string
  /** Only when one note is fetched. */
  content?: string
  created_by: string | null
  created_by_name: string
  created_at: string
  updated_by_name: string
  updated_at: string
  /** The page it became, once moved to the pages. */
  moved_to: string | null
  /** The proposal it went into, when moved into a reviewed folder. */
  moved_proposal: number | null
  moved_by_name?: string
  moved_at: string | null
}

/** A file's latest change. */
export interface RecentChange extends Version {
  path: string
  status: 'added' | 'changed' | 'removed'
}
export interface FileInfo {
  path: string
  commit: string
  kind: Kind
  size: number
  title: string
  content: string | null
  headings: Heading[] | null
  last_change: Version | null
  /** The version that made the file, following renames. */
  created?: Version | null
  media?: boolean
  google?: GoogleLink
  /** A Markdown page's summary, from its front matter: what agents read first. */
  summary?: string
  /** The text changed after the summary was written. */
  summary_stale?: boolean
  /** The code the page describes, from its front matter: repository:path entries. */
  covers?: string[]
  /** Commits to that code made after the page was last updated, newest first. */
  code_changes?: CodeChange[]
  /** The interfaces (APIs, events) the page's service provides, with the pages that consume each. */
  provides?: InterfaceLink[]
  /** The interfaces the page depends on, with the pages that provide each. */
  consumes?: InterfaceLink[]
}
/** A page, as a link with what is needed to decide whether to open it. */
export interface DocRef {
  path: string
  title: string
  summary?: string
  /** The code repositories the page covers code in: its service, usually. */
  services?: string[]
}
/** An interface a page provides or consumes, with the pages on the other side. */
export interface InterfaceLink {
  name: string
  /** For one it provides: the code that implements it, as repository:path entries. */
  code?: string[]
  pages: DocRef[]
}
/** A page's links to code and services, as its front matter has them. */
/** A pinned design: the part of a Figma design agreed for a piece of work, at a named version. */
export interface DesignPin {
  title: string
  version?: string
  link?: string
  frames?: { name: string; image?: string }[]
  out_of_scope?: string
  notes?: string
}

/** What a Figma link points at. */
export interface FigmaRef {
  file: string
  branch?: string
  node?: string
  version?: string
}

export interface PinnedDesign extends FigmaRef {
  path: string
  page_title: string
  title: string
}

export interface CodeLinks {
  covers: string[]
  /** Each "name [repository:path ...]". */
  provides: string[]
  consumes: string[]
}
/** A commit to a code repository that touched code a page covers. */
export interface CodeChange {
  repo: string
  commit: string
  url?: string
  author?: string
  message?: string
  committed_at: string
  /** The changed files the page covers. */
  paths: string[]
}
/** A code repository that reports its pushes, so pages covering its code can be marked. */
export interface CodeRepo {
  id: string
  name: string
  branch: string
  last_push_at: string | null
  last_commit: string
  created_at: string
}
export interface DiffResult {
  path: string
  from: string
  to: string
  old: string | null
  new: string | null
  binary: boolean
  patch: string
}
export interface SearchHit {
  path: string
  title: string
  snippet: string
  rank: number
}
export interface BrokenLink {
  path: string
  href: string
  reason: string
}
export interface EditorRef {
  id: string
  name: string
}
export interface Draft {
  path: string
  base_commit: string
  content: string
  conflicts: number
  merged: boolean
  changed: boolean
  editor: EditorRef | null
  /** The editor holds it alone (the source editor, clashes): nobody else may write it. */
  exclusive: boolean
  updated_at: string
}
export interface Change {
  path: string
  content?: string
  content_base64?: string
  delete?: boolean
}
export interface Token {
  id: string
  name: string
  scope: 'read' | 'propose' | 'write'
  created_at: string
  last_used_at: string | null
}
export interface PathChange {
  status: string
  path: string
}
export interface Proposal {
  id: string
  number: number
  branch: string
  title: string
  description: string
  status: 'open' | 'merged' | 'discarded'
  author: string
  created_via: string
  created_at: string
  closed_at: string | null
  merged_commit: string
  head: string
  base: string
  changes: PathChange[] | null
}
export interface Remote {
  id: string
  name: string
  url: string
  branch: string
  username: string
  has_token: boolean
  last_synced_commit: string
  last_status: string
  last_detail: string
  last_synced_at: string | null
}

/** Who must approve a change to a path. */
export interface Requirement {
  path: string
  reviewers: string[]
  admin_only: boolean
}
export interface ReviewRule {
  pattern: string
  /** null: only administrators; empty: taken out of review. */
  reviewers: string[] | null
  line: number
}
export interface ReviewRules {
  path: string
  content: string
  commit: string
  rules: ReviewRule[]
  problems: { line: number; message: string }[]
}
export interface ProposalReviewEntry {
  user_id: string
  name: string
  email: string
  state: 'approved' | 'changes_requested'
  commit: string
  created_at: string
}
export interface ReviewState {
  paths: (Requirement & { approved_by: string })[]
  reviews: ProposalReviewEntry[]
  /** user id → their review is of the proposal as it is now */
  current: Record<string, boolean>
  ready: boolean
  blocked: string
  changes_requested: boolean
  can_approve: boolean
  is_reviewer: boolean
  is_author: boolean
}
export interface Comment {
  id: string
  author_id: string
  author: string
  body: string
  created_at: string
  edited_at: string | null
}
export interface Thread {
  id: string
  path: string
  proposal_id?: string
  quote: string
  prefix: string
  suffix: string
  commit: string
  status: 'open' | 'resolved'
  created_by: string
  created_at: string
  resolved_by?: string
  resolved_at: string | null
  unread: boolean
  comments: Comment[]
}
export interface NewThread {
  path?: string
  proposal?: string
  quote?: string
  prefix?: string
  suffix?: string
  commit?: string
  body: string
}
export interface InboxThread {
  id: string
  path: string
  proposal_number?: number
  quote: string
  last_author: string
  last_body: string
  last_at: string
  /** A comment they have not read mentions them. */
  mentioned?: boolean
  mentioned_by?: string
}
/** Someone a comment can mention: a person who can open the workspace. */
export interface Mentionable {
  id: string
  name: string
  email: string
}
export interface Inbox {
  reviews: Proposal[]
  threads: InboxThread[]
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public body: Record<string, unknown> = {},
  ) {
    super(message)
  }
}

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: 'same-origin' }
  if (body instanceof FormData) init.body = body
  else if (body !== undefined) {
    init.body = JSON.stringify(body)
    init.headers = { 'Content-Type': 'application/json' }
  }
  let res: Response
  try {
    res = await fetch(url, init)
  } catch {
    throw new ApiError(0, 'network', 'The server could not be reached.')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    const error = (data as { error?: { code: string; message: string } }).error
    throw new ApiError(res.status, error?.code ?? 'error', error?.message ?? `Request failed (${res.status})`, data)
  }
  return data as T
}

/** Encodes a workspace path for use in a URL, keeping the slashes. */
export const encodePath = (path: string) => path.split('/').map(encodeURIComponent).join('/')

const query = (params: Record<string, string | number | undefined>) => {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') q.set(k, String(v))
  const text = q.toString()
  return text ? `?${text}` : ''
}

export const api = {
  authConfig: () => request<AuthConfig>('GET', '/api/auth/config'),
  devLogin: (email: string, name: string) => request<{ user: User }>('POST', '/api/auth/dev', { email, name }),
  logout: () => request<void>('POST', '/api/auth/logout'),
  me: () => request<{ user: User }>('GET', '/api/me'),

  tokens: () => request<{ tokens: Token[] }>('GET', '/api/tokens'),
  createToken: (name: string, scope: string) => request<{ token: Token; secret: string }>('POST', '/api/tokens', { name, scope }),
  deleteToken: (id: string) => request<void>('DELETE', `/api/tokens/${id}`),

  workspaces: () => request<{ workspaces: Workspace[] }>('GET', '/api/workspaces'),
  createWorkspace: (slug: string, name: string) => request<{ workspace: Workspace }>('POST', '/api/workspaces', { slug, name }),
  people: () => request<{ people: Person[] }>('GET', '/api/people'),
  setInstanceAdmin: (id: string, admin: boolean) => request<{ people: Person[] }>('PUT', `/api/people/${id}/admin`, { admin }),
  setDisabled: (id: string, disabled: boolean) => request<{ people: Person[] }>('PUT', `/api/people/${id}/disabled`, { disabled }),

  workspace: (slug: string) => {
    const base = `/api/workspaces/${encodeURIComponent(slug)}`
    return {
      info: () => request<WorkspaceInfo>('GET', base),
      updateWorkspace: (change: { name?: string; default_role?: DefaultRole }) => request<{ workspace: Workspace }>('PATCH', base, change),
      members: () => request<Members>('GET', `${base}/members`),
      mentionable: () => request<{ people: Mentionable[] }>('GET', `${base}/mentionable`),
      putMember: (email: string, role: Role) => request<Members>('PUT', `${base}/members`, { email, role }),
      deleteMember: (userId: string) => request<Members>('DELETE', `${base}/members/${userId}`),
      tree: (ref?: string) => request<Tree>('GET', `${base}/tree${query({ ref })}`),
      file: (path: string, ref?: string) => request<FileInfo>('GET', `${base}/files/${encodePath(path)}${query({ ref })}`),
      rawUrl: (path: string, ref?: string, download = false) => `${base}/raw/${encodePath(path)}${query({ ref, download: download ? '1' : undefined })}`,
      /** A folder of the pages, everything in and below it, as a zip; '' for the whole workspace. */
      archiveUrl: (path: string, ref?: string) => `${base}/archive${query({ path: path || undefined, ref })}`,
      history: (path?: string, limit?: number) => request<{ versions: Version[] }>('GET', `${base}/history${query({ path, limit })}`),
      /** The files under a folder ('' for all) by their latest change, newest first. */
      recent: (path: string, limit?: number) => request<{ changes: RecentChange[] }>('GET', `${base}/recent${query({ path, limit })}`),
      /** The pages that link to a page. */
      setSummary: (path: string, summary: string, baseCommit: string) =>
        request<{ commit?: string; proposal?: Proposal; confirmed?: boolean }>('PUT', `${base}/summary`, { path, summary, base_commit: baseCommit }),
      backlinks: (path: string) => request<{ pages: { path: string; title: string }[] }>('GET', `${base}/backlinks${query({ path })}`),
      diff: (path: string, to?: string, from?: string) => request<DiffResult>('GET', `${base}/diff${query({ path, from, to })}`),
      search: (q: string, limit?: number) => request<{ hits: SearchHit[] | null }>('GET', `${base}/search${query({ q, limit })}`),
      links: () => request<{ broken: BrokenLink[] | null }>('GET', `${base}/links`),
      liveUrl: () => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${base}/live`,

      drafts: () => request<{ drafts: Draft[] }>('GET', `${base}/drafts`),
      draft: (path: string) => request<Draft>('GET', `${base}/drafts/${encodePath(path)}`),
      /** Stores the draft. `shared`: as one of the people editing the page together; otherwise alone, keeping the others out. */
      putDraft: (path: string, content: string, baseCommit: string, options: { takeOver?: boolean; shared?: boolean } = {}) =>
        request<Draft>('PUT', `${base}/drafts/${encodePath(path)}`, { content, base_commit: baseCommit, take_over: !!options.takeOver, shared: !!options.shared }),
      scratchNotes: () => request<{ notes: ScratchNote[]; folders: string[] }>('GET', `${base}/scratch`),
      scratchNote: (id: string) => request<ScratchNote>('GET', `${base}/scratch/${id}`),
      createScratchNote: (title: string, folder = '') => request<ScratchNote>('POST', `${base}/scratch`, { title, folder }),
      setScratchFolder: (id: string, folder: string) => request<ScratchNote>('PATCH', `${base}/scratch/${id}`, { folder }),
      createScratchFolder: (path: string) => request<{ path: string }>('POST', `${base}/scratch-folders`, { path }),
      renameScratchFolder: (from: string, to: string) => request<{ path: string }>('PATCH', `${base}/scratch-folders`, { from, to }),
      deleteScratchFolder: (path: string) => request<void>('DELETE', `${base}/scratch-folders?path=${encodeURIComponent(path)}`),
      saveScratchNote: (id: string, content: string) => request<ScratchNote>('PUT', `${base}/scratch/${id}`, { content }),
      deleteScratchNote: (id: string) => request<void>('DELETE', `${base}/scratch/${id}`),
      /** Makes a note a page at `path`; in a reviewed folder (or with `propose`), a proposal. */
      moveScratchNote: (id: string, path: string, message: string, propose = false) =>
        request<{ path: string; commit?: string; proposal?: Proposal }>('POST', `${base}/scratch/${id}/move`, { path, message, propose }),
      scratchDownloadUrl: (id: string) => `${base}/scratch/${id}/download`,
      /** The notes of a Scratchpad folder ('' for all of it) as a zip of Markdown files. */
      scratchArchiveUrl: (folder: string) => `${base}/scratch-archive${query({ folder: folder || undefined })}`,
      scratchCollabUrl: (id: string) => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${base}/scratch/${id}/collab`,
      collabUrl: (path: string) => `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}${base}/collab/${encodePath(path)}`,
      deleteDraft: (path: string) => request<void>('DELETE', `${base}/drafts/${encodePath(path)}`),

      commit: (baseCommit: string, message: string, changes: Change[]) =>
        request<{ commit: string }>('POST', `${base}/commits`, { base_commit: baseCommit, message, changes }),
      /** Moves or renames a file or folder. `links_updated` lists the files whose links were rewritten to keep working. */
      move: (from: string, to: string) => request<{ commit: string; links_updated: string[] }>('POST', `${base}/move`, { from, to }),
      remove: (path: string) => request<{ commit: string }>('POST', `${base}/delete`, { path }),
      restore: (path: string, commit: string) => request<{ commit: string }>('POST', `${base}/restore`, { path, commit }),
      /** Draws a diagram on the server; the answer is SVG. */
      render: async (kind: string, source: string) => {
        const res = await fetch(`${base}/render`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ kind, source }),
          credentials: 'same-origin',
        })
        if (!res.ok) {
          const body = await res.json().catch(() => null)
          throw new ApiError(res.status, body?.error?.code ?? 'error', body?.error?.message ?? res.statusText, body)
        }
        return res.text()
      },
      linkGoogleDoc: (folder: string, url: string, returnTo: string) => request<{ path: string }>('POST', `${base}/google/link`, { folder, url, return: returnTo }),
      refreshGoogleDoc: (path: string, returnTo: string, takeOver = false) =>
        request<{ changed: boolean }>('POST', `${base}/google/refresh`, { path, return: returnTo, take_over: takeOver }),
      upload: (dir: string, file: File) => {
        const form = new FormData()
        form.set('dir', dir)
        form.set('file', file, file.name)
        return request<{ path: string; commit: string }>('POST', `${base}/uploads`, form)
      },

      proposals: (status?: string) => request<{ proposals: Proposal[] | null }>('GET', `${base}/proposals${query({ status })}`),
      proposal: (id: string | number) => request<{ proposal: Proposal; review: ReviewState }>('GET', `${base}/proposals/${id}`),
      /** commit: the version of the proposal the person looked at; refused (409 proposal_changed) if it is no longer the newest. */
      reviewProposal: (id: string | number, state: 'approved' | 'changes_requested', commit: string) =>
        request<{ review: ReviewState }>('POST', `${base}/proposals/${id}/reviews`, { state, commit }),
      proposalCommit: (id: string | number, baseCommit: string, message: string, changes: Change[]) =>
        request<{ commit: string }>('POST', `${base}/proposals/${id}/commits`, { base_commit: baseCommit, message, changes }),
      /** Opens a proposal with these changes, for a change that needs review. */
      propose: (title: string, description: string, baseCommit: string, changes: Change[]) =>
        request<{ proposal: Proposal }>('POST', `${base}/propose`, { title, description, base_commit: baseCommit, changes }),
      reviewersOf: (paths: string[]) =>
        request<{ required: Requirement[]; needs_review: boolean }>('GET', `${base}/reviewers?${paths.map(p => `path=${encodeURIComponent(p)}`).join('&')}`),
      reviewRules: () => request<ReviewRules>('GET', `${base}/reviewers`),
      saveReviewRules: (content: string) => request<{ commit: string }>('PUT', `${base}/reviewers`, { content }),

      threads: (where: { path?: string; proposal?: string | number }) =>
        request<{ threads: Thread[] }>('GET', `${base}/threads${query({ path: where.path, proposal: where.proposal })}`),
      createThread: (t: NewThread) => request<{ thread: Thread }>('POST', `${base}/threads`, t),
      reply: (threadId: string, body: string) => request<{ thread: Thread }>('POST', `${base}/threads/${threadId}/comments`, { body }),
      resolveThread: (threadId: string, resolved: boolean) => request<{ thread: Thread }>('POST', `${base}/threads/${threadId}/resolve`, { resolved }),
      editComment: (commentId: string, body: string) => request<{ thread: Thread }>('PATCH', `${base}/comments/${commentId}`, { body }),
      deleteComment: (commentId: string) => request<{ thread: Thread | null }>('DELETE', `${base}/comments/${commentId}`),
      inbox: () => request<Inbox>('GET', `${base}/inbox`),
      mergeProposal: (id: string | number, commit: string) => request<{ commit: string }>('POST', `${base}/proposals/${id}/merge`, { commit }),
      discardProposal: (id: string | number) => request<void>('POST', `${base}/proposals/${id}/discard`),

      codeRepos: () => request<{ repos: CodeRepo[]; hook_url: string }>('GET', `${base}/code-repos`),
      addCodeRepo: (name: string, branch: string) => request<{ repo: CodeRepo; secret: string; hook_url: string }>('POST', `${base}/code-repos`, { name, branch }),
      deleteCodeRepo: (id: string) => request<void>('DELETE', `${base}/code-repos/${id}`),
      setCodeLinks: (path: string, links: CodeLinks, baseCommit: string) =>
        request<{ commit?: string; proposal?: Proposal }>('PUT', `${base}/covers`, { path, ...links, base_commit: baseCommit }),
      /** Says a page still matches the code it covers. */
      confirmCode: (path: string) => request<void>('POST', `${base}/code-confirm`, { path }),
      /** Adds (index -1), changes or, with pin null, removes a pinned design, with new pictures by frame number. */
      savePin: (path: string, index: number, pin: DesignPin | null, images: Map<number, File>, baseCommit: string) => {
        const form = new FormData()
        form.set('path', path)
        form.set('index', String(index))
        form.set('base_commit', baseCommit)
        if (pin) form.set('pin', JSON.stringify(pin))
        for (const [frame, file] of images) form.set(`frame-${frame}`, file, file.name)
        return request<{ commit?: string; proposal?: Proposal }>('POST', `${base}/design-pins`, form)
      },
      /** The pages that pin a design of the Figma file a link is to. */
      designPins: (link: string) => request<{ ref: FigmaRef; pins: PinnedDesign[] | null }>('GET', `${base}/design-pins${query({ link })}`),
      remotes: () => request<{ remotes: Remote[] | null; webhook_url: string }>('GET', `${base}/remotes`),
      addRemote: (remote: { name: string; url: string; branch: string; username: string; token: string; webhook_secret: string }) =>
        request<{ remote: Remote }>('POST', `${base}/remotes`, remote),
      syncRemote: (id: string) => request<{ status: string; detail: string }>('POST', `${base}/remotes/${id}/sync`),
      deleteRemote: (id: string) => request<void>('DELETE', `${base}/remotes/${id}`),
    }
  },
}

export type WorkspaceApi = ReturnType<typeof api.workspace>
