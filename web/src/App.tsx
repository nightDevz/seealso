// Signing in, choosing a workspace, and the routes inside one.
import { Suspense, lazy, useEffect, useState, type FormEvent } from 'react'
import { api, ApiError, type AuthConfig, type User, type Workspace } from './api'
import { InstanceAdmins } from './components/people'
import { Shell } from './components/Shell'
import { Notices, messageOf } from './components/ui'
import { DocPage } from './pages/DocPage'
import { HistoryPage } from './pages/HistoryPage'
import { LandingPage } from './pages/LandingPage'
import { GuidePage } from './pages/GuidePage'
import { ProposalsPage } from './pages/ProposalsPage'
import { SearchPage } from './pages/SearchPage'
import { SettingsPage } from './pages/SettingsPage'
import { Link, navigate, routes, useLocation } from './router'
import { WorkspaceProvider, useWorkspace } from './workspace'

// The editors are large and only needed when someone edits.
const EditPage = lazy(() => import('./pages/EditPage').then(m => ({ default: m.EditPage })))
const ScratchPage = lazy(() => import('./pages/ScratchPage').then(m => ({ default: m.ScratchPage })))
const ScratchpadPage = lazy(() => import('./pages/ScratchPage').then(m => ({ default: m.ScratchpadPage })))
const ProposalEditPage = lazy(() => import('./pages/ProposalEditPage').then(m => ({ default: m.ProposalEditPage })))

// Why a Google sign-in did not work, by the code the server sends back.
const signInErrors: Record<string, string> = {
  expired: 'The sign-in attempt expired. Please try again.',
  rejected: 'Google did not confirm the sign-in. Please try again.',
  unverified: 'That Google account has no verified email address.',
  domain: 'That Google account is not from the organization this server is set up for.',
  disabled: 'This account has been deactivated. Ask an administrator if you need access again.',
}

function SignIn({ onSignedIn }: { onSignedIn(user: User): void }) {
  const [config, setConfig] = useState<AuthConfig | null>(null)
  const [email, setEmail] = useState('')
  const [name, setName] = useState('')
  const [error, setError] = useState(() => signInErrors[new URLSearchParams(location.search).get('error') ?? ''] ?? '')
  useEffect(() => {
    document.title = 'Sign in · SeeAlso'
    api.authConfig().then(setConfig, e => setError(messageOf(e)))
  }, [])
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      onSignedIn((await api.devLogin(email.trim(), name.trim() || email.split('@')[0])).user)
    } catch (err) {
      setError(messageOf(err))
    }
  }
  return (
    <main className="sign-in">
      <div className="sign-in-card">
        <img src="/favicon.svg" alt="" width={44} height={44} />
        <h1>SeeAlso</h1>
        <p className="muted">Documentation your whole team can write, with its history kept in git.</p>
        {error && <p className="form-error">{error}</p>}
        {config?.google && (
          <a className="button primary block" href="/api/auth/google/start">
            Sign in with Google{config.google_domain ? ` (${config.google_domain})` : ''}
          </a>
        )}
        {config?.dev_login && (
          <form onSubmit={submit}>
            {config.google && <p className="divider">or, for development</p>}
            <label className="field">
              <span>Email</span>
              <input type="email" value={email} onChange={e => setEmail(e.target.value)} required autoFocus autoComplete="email" />
            </label>
            <label className="field">
              <span>Name</span>
              <input value={name} onChange={e => setName(e.target.value)} placeholder="Shown next to your changes" autoComplete="name" />
            </label>
            <button type="submit" className="button primary block">
              Sign in
            </button>
            <p className="hint">Development sign-in is on: anyone who can reach this server can sign in as anyone. Turn it off before others use it.</p>
          </form>
        )}
        {config && !config.google && !config.dev_login && <p className="form-error">No way to sign in is set up on this server.</p>}
      </div>
    </main>
  )
}

function Workspaces({ user }: { user: User }) {
  const [workspaces, setWorkspaces] = useState<Workspace[] | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    document.title = 'Workspaces · SeeAlso'
    api.workspaces().then(r => {
      // With one workspace there is nothing to choose, unless the list was asked for.
      if (r.workspaces.length === 1 && !new URLSearchParams(location.search).has('all')) navigate(routes.workspace(r.workspaces[0].slug), { replace: true })
      else setWorkspaces(r.workspaces)
    }, e => setError(messageOf(e)))
  }, [])
  const autoSlug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '')
  const create = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const made = await api.createWorkspace(slug || autoSlug, name.trim())
      navigate(routes.workspace(made.workspace.slug))
    } catch (err) {
      setError(messageOf(err))
    }
  }
  if (!workspaces) return <div className="center-message muted">{error || 'Loading…'}</div>
  return (
    <main className="sign-in">
      <div className="sign-in-card">
        <h1>Workspaces</h1>
        {workspaces.length === 0 && <p className="muted">{user.is_admin ? 'A workspace holds one set of documentation. Create the first one.' : 'There is no workspace you can open yet. Ask an administrator.'}</p>}
        <ul className="workspace-list">
          {workspaces.map(w => (
            <li key={w.id}>
              <Link to={routes.workspace(w.slug)}>
                <strong>{w.name}</strong>
                <span className="muted">/{w.slug}</span>
              </Link>
            </li>
          ))}
        </ul>
        {user.is_admin && (
          <p className="workspace-people">
            <Link to="/people">People and administrators</Link>
          </p>
        )}
        {user.is_admin && (
          <form onSubmit={create}>
            {workspaces.length > 0 && <p className="divider">new workspace</p>}
            <label className="field">
              <span>Name</span>
              <input value={name} onChange={e => setName(e.target.value)} placeholder="Engineering handbook" required />
            </label>
            <label className="field">
              <span>Address</span>
              <input value={slug || autoSlug} onChange={e => setSlug(e.target.value.toLowerCase())} placeholder="handbook" pattern="[a-z0-9][a-z0-9\-]*" required />
            </label>
            <p className="hint">Used in links and as the name of the git repository. Lower-case letters, digits and hyphens.</p>
            {error && <p className="form-error">{error}</p>}
            <button type="submit" className="button primary block">
              Create workspace
            </button>
          </form>
        )}
        <p className="signed-in-as muted">
          Signed in as {user.email} ·{' '}
          <button type="button" className="link-button" onClick={() => api.logout().finally(() => (location.href = '/'))}>
            Sign out
          </button>
        </p>
      </div>
    </main>
  )
}

/** Everyone who has signed in, and who administers the installation. */
function PeoplePage({ user }: { user: User }) {
  useEffect(() => {
    document.title = 'People · SeeAlso'
  }, [])
  return (
    <main className="standalone">
      <nav className="breadcrumbs">
        <Link to="/?all">Workspaces</Link>
        <span className="crumb-sep">/</span>
        <span className="crumb-last">People</span>
      </nav>
      {user.is_admin ? (
        <InstanceAdmins me={user.id} />
      ) : (
        <p>Only an administrator of the installation can see this page. Ask one to give you a role in a workspace, under its Settings.</p>
      )}
    </main>
  )
}

function WorkspaceRoutes({ rest }: { rest: string }) {
  const { search, hash } = useLocation()
  const ws = useWorkspace()
  const [section, ...tail] = rest.split('/')
  const path = tail.join('/')
  switch (section) {
    case '':
    case 'doc':
      return (
        <Shell activePath={path}>
          <DocPage path={section === 'doc' ? path : ''} refAt={search.get('ref') ?? undefined} hash={hash} />
        </Shell>
      )
    case 'edit':
      if (!ws.canEdit) break
      return (
        <Shell activePath={path}>
          <Suspense fallback={<div className="center-message muted">Opening the editor…</div>}>
            {search.get('proposal') ? (
              <ProposalEditPage key={`${search.get('proposal')}:${path}`} path={path} number={search.get('proposal')!} />
            ) : (
              <EditPage key={path} path={path} />
            )}
          </Suspense>
        </Shell>
      )
    case 'history':
      return (
        <Shell activePath={path}>
          <HistoryPage path={path} selected={search.get('v') ?? undefined} />
        </Shell>
      )
    case 'search':
      return (
        <Shell activePath="">
          <SearchPage q={search.get('q') ?? ''} />
        </Shell>
      )
    case 'proposals':
      return (
        <Shell activePath="">
          <ProposalsPage id={tail[0]} />
        </Shell>
      )
    case 'scratch':
      return (
        <Shell activePath={tail[0] ? `~scratch/${tail[0]}` : '~scratch'}>
          <Suspense fallback={<div className="center-message muted">Opening the Scratchpad…</div>}>
            {tail[0] ? <ScratchPage key={tail[0]} id={tail[0]} /> : <ScratchpadPage />}
          </Suspense>
        </Shell>
      )
    case 'settings':
      return (
        <Shell activePath="">
          <SettingsPage />
        </Shell>
      )
  }
  return (
    <Shell activePath="">
      <div className="center-message">
        <h1>{section === 'edit' ? 'You can read this workspace, but not change it' : 'There is nothing at this address'}</h1>
        <Link to={routes.workspace(ws.slug)}>Go to the front page</Link>
      </div>
    </Shell>
  )
}

export function App() {
  const { pathname } = useLocation()
  const [user, setUser] = useState<User | null | undefined>(undefined)
  const [error, setError] = useState('')
  const signedIn = setUser
  // Signed in, the sign-in address goes on to the workspaces; a page's address stays where it is.
  useEffect(() => {
    if (user && pathname === '/sign-in') navigate('/', { replace: true })
  }, [user, pathname])
  useEffect(() => {
    api.me().then(
      r => setUser(r.user),
      (e: ApiError) => (e.status === 401 ? setUser(null) : setError(e.message)),
    )
  }, [])

  let page
  if (error) page = <div className="center-message">{error}</div>
  else if (user === undefined) page = <div className="center-message muted">Loading…</div>
  else if (pathname === '/guide') page = <GuidePage signedIn={!!user} />
  else if (pathname === '/about' || (user === null && pathname === '/' && !location.search.includes('error=')))
    // The front door: what SeeAlso is. Links to pages, and a failed Google sign-in, go straight to signing in.
    page = <LandingPage signedIn={!!user} />
  else if (user === null) page = <SignIn onSignedIn={signedIn} />
  else {
    const m = /^\/w\/([^/]+)(?:\/(.*))?$/.exec(pathname)
    page = m ? (
      <WorkspaceProvider key={m[1]} slug={m[1]} user={user}>
        <WorkspaceRoutes rest={(m[2] ?? '').replace(/\/+$/, '')} />
      </WorkspaceProvider>
    ) : pathname === '/people' ? (
      <PeoplePage user={user} />
    ) : (
      <Workspaces user={user} />
    )
  }
  return (
    <>
      {page}
      <Notices />
    </>
  )
}
