// A small router on the History API: enough for links, back/forward and deep links.
import { useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react'
import { encodePath } from './api'

const listeners = new Set<() => void>()
const notify = () => listeners.forEach(l => l())
window.addEventListener('popstate', notify)

export function navigate(to: string, options: { replace?: boolean } = {}) {
  if (to === location.pathname + location.search + location.hash) return
  if (options.replace) history.replaceState(null, '', to)
  else history.pushState(null, '', to)
  notify()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useLocation() {
  const href = useSyncExternalStore(subscribe, () => location.pathname + location.search + location.hash)
  const url = new URL(href, location.origin)
  return { pathname: decodeURI(url.pathname), search: url.searchParams, hash: decodeURIComponent(url.hash.slice(1)) }
}

export function Link({ to, onClick, ...props }: { to: string } & AnchorHTMLAttributes<HTMLAnchorElement>) {
  const click = (e: MouseEvent<HTMLAnchorElement>) => {
    onClick?.(e)
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    e.preventDefault()
    navigate(to)
  }
  return <a href={to} onClick={click} {...props} />
}

/** Addresses inside a workspace. */
export const routes = {
  workspace: (ws: string) => `/w/${ws}`,
  doc: (ws: string, path: string, options: { ref?: string; hash?: string } = {}) =>
    `/w/${ws}/doc/${encodePath(path)}${options.ref ? `?ref=${options.ref}` : ''}${options.hash ? `#${encodeURIComponent(options.hash)}` : ''}`,
  edit: (ws: string, path: string, proposal?: number) => `/w/${ws}/edit/${encodePath(path)}${proposal ? `?proposal=${proposal}` : ''}`,
  history: (ws: string, path: string, version?: string) => `/w/${ws}/history/${encodePath(path)}${version ? `?v=${version}` : ''}`,
  search: (ws: string, q: string) => `/w/${ws}/search?q=${encodeURIComponent(q)}`,
  proposals: (ws: string) => `/w/${ws}/proposals`,
  proposal: (ws: string, n: number) => `/w/${ws}/proposals/${n}`,
  settings: (ws: string) => `/w/${ws}/settings`,
  scratchpad: (ws: string) => `/w/${ws}/scratch`,
  scratch: (ws: string, id: string) => `/w/${ws}/scratch/${id}`,
}
