// Paths inside a workspace, heading ids and the navigation tree built from the file list.
import type { Kind, TreeEntry } from './api'
import type { DiagramKind } from './markdown/diagrams'

export const dirname = (path: string) => (path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '')
export const basename = (path: string) => path.slice(path.lastIndexOf('/') + 1)
export const extension = (path: string) => {
  const name = basename(path)
  return name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : ''
}
export const joinPath = (...parts: string[]) => parts.filter(Boolean).join('/')

/** Resolves a link written in the document at `from` to a workspace path. Returns null if it leaves the workspace. */
export function resolvePath(from: string, href: string): string | null {
  const parts = href.startsWith('/') ? [] : dirname(from).split('/').filter(Boolean)
  for (const part of href.split('/')) {
    if (part === '' || part === '.') continue
    if (part === '..') {
      if (!parts.length) return null
      parts.pop()
    } else parts.push(part)
  }
  return parts.join('/')
}

/** The path from the document at `from` to `target`, for writing a relative link. */
export function relativePath(from: string, target: string): string {
  const a = dirname(from).split('/').filter(Boolean)
  const b = target.split('/')
  let i = 0
  while (i < a.length && i < b.length - 1 && a[i] === b[i]) i++
  return [...a.slice(i).map(() => '..'), ...b.slice(i)].join('/')
}

/**
 * Percent-encodes what cannot stand in a Markdown link as it is (a space, a
 * bracket), and nothing else: "Q3 plans/café.md" becomes "Q3%20plans/café.md".
 * The server writes links the same way when it moves a page.
 */
export const encodeLink = (path: string) => path.replace(/[\x00-\x20\x7f%()<>"\\#?]/g, ch => `%${ch.charCodeAt(0).toString(16).toUpperCase().padStart(2, '0')}`)

/** Undoes percent-encoding in a link; a link that is not validly encoded is taken as written. */
export function decodeLink(href: string) {
  try {
    return decodeURIComponent(href)
  } catch {
    return href
  }
}

export const isExternal = (href: string) => /^[a-z][a-z0-9+.-]*:/i.test(href) || href.startsWith('//')

/**
 * Heading ids as GitHub makes them, and as the server does (internal/markdown):
 * lower case, punctuation dropped, spaces to hyphens, a number added to repeats.
 */
export function slugger() {
  const seen = new Map<string, number>()
  return (heading: string) => {
    let base = ''
    for (const ch of heading.trim().toLowerCase()) {
      if (ch === ' ') base += '-'
      else if (/[-_0-9a-z]/.test(ch) || ch.codePointAt(0)! > 127) base += ch
    }
    const n = seen.get(base) ?? 0
    seen.set(base, n + 1)
    return n === 0 ? base : `${base}-${n}`
  }
}

const diagramKinds: Record<string, DiagramKind> = {
  mmd: 'mermaid',
  mermaid: 'mermaid',
  dot: 'graphviz',
  gv: 'graphviz',
  d2: 'd2',
  puml: 'plantuml',
  plantuml: 'plantuml',
  pu: 'plantuml',
  iuml: 'plantuml',
  dbml: 'dbml',
}
/** The diagram language of a file, by its extension. */
export const diagramKindOf = (path: string) => diagramKinds[extension(path)]

export function titleFromPath(path: string) {
  const name = basename(path).replace(/\.[^.]+$/, '')
  const words = name.replace(/[-_]+/g, ' ').trim()
  return words ? words[0].toUpperCase() + words.slice(1) : name
}

// ---- names --------------------------------------------------------------------

/** The empty file that keeps a folder in git while nothing else is in it. */
export const keepFile = '.gitkeep'

/** Files that may be artifacts (pages or React components that run): listed with the pages. */
export const isArtifactPath = (path: string) => /\.(html?|[jt]sx)$/i.test(path)

/** Says what is wrong with a name for a file or folder, or returns '' if it is fine. */
export function nameProblem(name: string): string {
  if (!name) return 'Enter a name.'
  const bad = name.match(/[\\/:*?"<>|#%]/)
  if (bad) return `A name cannot contain ${bad[0]}`
  if (name.startsWith('.')) return 'A name cannot start with a dot.'
  if (name.endsWith('.')) return 'A name cannot end with a dot.'
  if (name.length > 100) return 'That name is too long.'
  return ''
}

// Endings that mean "this is a file name", not a title that happens to end in ".0".
const fileEndings = /\.(md|markdown|mdx|mmd|mermaid|dot|gv|d2|txt|json|ya?ml|csv|html?|[jt]sx|xml|toml|sql|sh)$/i

export const hasFileEnding = (name: string) => fileEndings.test(name)

/**
 * The file name for a new page with this title: "Setup guide" gives
 * "setup-guide.md". Someone who types a file name ("flow.mmd") gets that name.
 */
export function pageFileName(typed: string): string {
  const name = typed.trim()
  if (fileEndings.test(name)) return name
  const slug = name
    .toLowerCase()
    .replace(/[^\p{L}\p{N}_]+/gu, '-')
    .replace(/^-+|-+$/g, '')
  return slug ? `${slug}.md` : ''
}

// ---- navigation ---------------------------------------------------------------

export interface NavNode {
  path: string // a file's path, or a folder's path
  title: string
  kind: Kind | 'folder'
  order?: number
  index?: string // a folder's own page (README.md or index.md)
  children: NavNode[]
}

/** Whether a file name makes the file its folder's own page. */
export const isIndexName = (name: string) => /^(readme|index)\.(md|markdown|mdx)$/i.test(name)

function sortNodes(nodes: NavNode[]) {
  nodes.sort((a, b) => {
    if ((a.order ?? Infinity) !== (b.order ?? Infinity)) return (a.order ?? Infinity) - (b.order ?? Infinity)
    return a.title.localeCompare(b.title, undefined, { numeric: true, sensitivity: 'base' })
  })
  nodes.forEach(n => sortNodes(n.children))
}

/**
 * Builds the navigation from the flat file list. Folders come from the paths.
 * A folder's README.md or index.md is the folder's own page and gives it its
 * title and position. With `pagesOnly`, files that are not pages are left out,
 * and so are folders that hold none, unless the folder is empty on purpose.
 */
export function buildNav(entries: TreeEntry[], pagesOnly: boolean): NavNode[] {
  const root: NavNode = { path: '', title: '', kind: 'folder', children: [] }
  const folders = new Map<string, NavNode>([['', root]])
  const folder = (path: string): NavNode => {
    let node = folders.get(path)
    if (!node) {
      node = { path, title: titleFromPath(path), kind: 'folder', children: [] }
      folders.set(path, node)
      folder(dirname(path)).children.push(node)
    }
    return node
  }
  for (const entry of entries) {
    const dir = dirname(entry.path)
    // A folder someone made, or emptied, is kept with a placeholder file: show the folder, not the file.
    if (basename(entry.path) === keepFile && dir) folder(dir)
    // Hidden files and folders (.gitkeep, .seealso/reviewers) are the app's, not pages.
    if (entry.path.split('/').some(part => part.startsWith('.'))) continue
    if (pagesOnly && entry.kind !== 'markdown' && !isArtifactPath(entry.path)) continue
    if (dir !== '' && entry.kind === 'markdown' && isIndexName(basename(entry.path))) {
      const node = folder(dir)
      node.index = entry.path
      node.title = entry.title
      node.order = entry.nav_order
      continue
    }
    folder(dir).children.push({ path: entry.path, title: entry.title, kind: entry.kind, order: entry.nav_order, children: [] })
  }
  // The workspace's own front page goes first.
  for (const node of root.children) if (node.kind !== 'folder' && isIndexName(basename(node.path)) && node.order === undefined) node.order = -1
  sortNodes(root.children)
  return root.children
}

/** Pages in reading order, for the previous and next links. */
export function readingOrder(nodes: NavNode[]): { path: string; title: string }[] {
  return nodes.flatMap(node => {
    if (node.kind === 'folder') return [...(node.index ? [{ path: node.index, title: node.title }] : []), ...readingOrder(node.children)]
    return node.kind === 'markdown' ? [{ path: node.path, title: node.title }] : []
  })
}

/** The folders above a path, outermost first, with their titles. */
export function breadcrumbs(nodes: NavNode[], path: string): NavNode[] {
  const trail: NavNode[] = []
  let level = nodes
  const parts = dirname(path).split('/').filter(Boolean)
  let current = ''
  for (const part of parts) {
    current = joinPath(current, part)
    const node = level.find(n => n.kind === 'folder' && n.path === current)
    if (!node) break
    trail.push(node)
    level = node.children
  }
  return trail
}

export function findFolder(nodes: NavNode[], path: string): NavNode | undefined {
  for (const node of nodes) {
    if (node.kind !== 'folder') continue
    if (node.path === path) return node
    if (path.startsWith(node.path + '/')) return findFolder(node.children, path)
  }
  return undefined
}
