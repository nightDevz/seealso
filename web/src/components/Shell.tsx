// The frame around every page of a workspace: top bar, navigation, content.
import { ThemeMenu } from './ThemeMenu'
import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { CircleHelp, GitPullRequestArrow, LayoutGrid, LogOut, Menu as MenuIcon, Search, Settings, Users, WifiOff } from 'lucide-react'
import { api, type SearchHit } from '../api'
import { Link, navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { GoogleReturn } from './google'
import { InboxMenu } from './InboxMenu'
import { QuickSwitcher, useRecentPages } from './QuickSwitcher'
import { Sidebar } from './Sidebar'
import { SidebarResizer, useSidebarWidth } from './SidebarResizer'
import { Avatar, Menu } from './ui'

/** A search snippet: the server marks the matching words with « and ». */
export function Snippet({ text }: { text: string }) {
  const parts = text.split(/[«»]/)
  return <>{parts.map((part, i) => (i % 2 ? <mark key={i}>{part}</mark> : part))}</>
}

function SearchBox() {
  const { slug, api: wsApi } = useWorkspace()
  const [q, setQ] = useState('')
  const [hits, setHits] = useState<SearchHit[] | null>(null)
  const [selected, setSelected] = useState(0)
  const [open, setOpen] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const text = q.trim()
    if (!text) return setHits(null)
    let cancelled = false
    const timer = setTimeout(() => {
      wsApi.search(text, 8).then(
        r => !cancelled && (setHits(r.hits ?? []), setSelected(0)),
        () => !cancelled && setHits([]),
      )
    }, 150)
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [q, wsApi])

  useEffect(() => {
    const focus = (e: globalThis.KeyboardEvent) => {
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test((e.target as HTMLElement).tagName) || (e.target as HTMLElement).isContentEditable
      if (e.key === '/' && !typing) {
        e.preventDefault()
        input.current?.focus()
        input.current?.select()
      }
    }
    document.addEventListener('keydown', focus)
    return () => document.removeEventListener('keydown', focus)
  }, [])

  const go = (to: string) => {
    setOpen(false)
    input.current?.blur()
    navigate(to)
  }
  const keyDown = (e: KeyboardEvent) => {
    if (e.key === 'Escape') input.current?.blur()
    else if (e.key === 'ArrowDown' && hits?.length) {
      e.preventDefault()
      setSelected((selected + 1) % hits.length)
    } else if (e.key === 'ArrowUp' && hits?.length) {
      e.preventDefault()
      setSelected((selected - 1 + hits.length) % hits.length)
    } else if (e.key === 'Enter' && q.trim()) {
      e.preventDefault()
      const hit = open && hits?.[selected]
      go(hit ? routes.doc(slug, hit.path) : routes.search(slug, q.trim()))
    }
  }

  return (
    <div className="search" role="search">
      <Search size={16} className="search-icon" />
      <input
        ref={input}
        type="search"
        placeholder="Search this workspace"
        title="Search this workspace (/). To jump to a page by name, press ⌘K or Ctrl+K"
        aria-label="Search this workspace"
        value={q}
        onChange={e => {
          setQ(e.target.value)
          setOpen(true)
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setTimeout(() => setOpen(false), 150)}
        onKeyDown={keyDown}
      />
      <kbd className="search-key">/</kbd>
      {open && hits && q.trim() && (
        <div className="search-results">
          {hits.length === 0 && <p className="search-none">Nothing found for “{q.trim()}”.</p>}
          {hits.map((hit, i) => (
            <a
              key={hit.path}
              href={routes.doc(slug, hit.path)}
              className={i === selected ? 'selected' : undefined}
              onMouseEnter={() => setSelected(i)}
              onMouseDown={e => {
                e.preventDefault()
                go(routes.doc(slug, hit.path))
              }}
            >
              <strong>{hit.title}</strong>
              <span className="search-path">{hit.path}</span>
              <span className="search-snippet">
                <Snippet text={hit.snippet} />
              </span>
            </a>
          ))}
          {hits.length > 0 && (
            <a
              href={routes.search(slug, q.trim())}
              className="search-all"
              onMouseDown={e => {
                e.preventDefault()
                go(routes.search(slug, q.trim()))
              }}
            >
              All results for “{q.trim()}”
            </a>
          )}
        </div>
      )}
    </div>
  )
}

export function Shell({ activePath, children }: { activePath: string; children: ReactNode }) {
  const ws = useWorkspace()
  const [navOpen, setNavOpen] = useState(false)
  const [switcher, setSwitcher] = useState(false)
  useEffect(() => setNavOpen(false), [activePath])
  useRecentPages(ws.slug)
  useEffect(() => {
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'k' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault()
        setSwitcher(s => !s)
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [])

  // One entry per person; someone editing is shown as editing.
  const people = new Map<string, { name: string; path: string; editing: boolean }>()
  for (const p of ws.presence) {
    if (p.id === ws.user.id) continue
    const seen = people.get(p.id)
    if (!seen || (p.editing && !seen.editing)) people.set(p.id, p)
  }

  const [sidebarWidth, setSidebarWidth] = useSidebarWidth()

  const signOut = async () => {
    await api.logout()
    location.href = '/'
  }

  return (
    <div className={`app${navOpen ? ' nav-open' : ''}`}>
      <GoogleReturn />
      {switcher && <QuickSwitcher onClose={() => setSwitcher(false)} />}
      <header className="topbar">
        <button type="button" className="icon-button nav-button" onClick={() => setNavOpen(!navOpen)} aria-label="Pages">
          <MenuIcon size={19} />
        </button>
        <Link to={routes.workspace(ws.slug)} className="brand">
          <img src="/favicon.svg" alt="" width={22} height={22} />
          <span>{ws.workspace.name}</span>
        </Link>
        <SearchBox />
        <div className="topbar-right">
          {!ws.connected && (
            <span className="offline" title="Reconnecting: changes by others will show when the connection is back">
              <WifiOff size={15} /> Reconnecting
            </span>
          )}
          <div className="people" aria-label="People here now">
            {[...people.entries()].slice(0, 5).map(([id, p]) => (
              <Avatar key={id} name={p.name} editing={p.editing} title={`${p.name}${p.path ? ` is ${p.editing ? 'editing' : 'reading'} ${p.path.startsWith('~scratch/') ? 'a Scratchpad note' : p.path}` : ' is here'}`} />
            ))}
            {people.size > 5 && <span className="people-more">+{people.size - 5}</span>}
          </div>
          <Link to={routes.proposals(ws.slug)} className="topbar-link" title="Changes waiting for review">
            <GitPullRequestArrow size={16} />
            <span>Proposals</span>
            {ws.openProposals > 0 && <span className="count">{ws.openProposals}</span>}
          </Link>
          <InboxMenu />
          <ThemeMenu />
          <Link to={`/guide`} className="icon-button" aria-label="Guide" title="How to use SeeAlso">
            <CircleHelp size={18} />
          </Link>
          <Link to={routes.settings(ws.slug)} className="icon-button" aria-label="Settings" title="Settings">
            <Settings size={18} />
          </Link>
          <Menu
            label={`Account: ${ws.user.name}`}
            trigger={<Avatar name={ws.user.name} title={`${ws.user.name} (${ws.user.email})`} />}
            items={[
              { label: 'All workspaces', icon: <LayoutGrid size={15} />, onSelect: () => navigate('/?all') },
              ...(ws.user.is_admin ? [{ label: 'People and administrators', icon: <Users size={15} />, onSelect: () => navigate('/people') }] : []),
              { label: 'Sign out', icon: <LogOut size={15} />, onSelect: signOut },
            ]}
          />
        </div>
      </header>
      <div className="body" style={{ '--sidebar-width': `${sidebarWidth}px` } as CSSProperties}>
        <Sidebar activePath={activePath} />
        <SidebarResizer width={sidebarWidth} onChange={setSidebarWidth} />
        <div className="nav-scrim" onClick={() => setNavOpen(false)} />
        <main className="main" id="main">
          {children}
        </main>
      </div>
    </div>
  )
}
