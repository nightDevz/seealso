// Google Docs in a workspace: linking one, the banner on its copy, and coming
// back from Google after giving the app access to your Docs.
//
// A linked Google Doc is kept as a Markdown copy, refreshed by the server with
// the access of the person who linked it. Before someone's first link, Google
// asks them to let the app read their Docs; the link they were making is kept
// in this tab while they are away and finished when they come back.
import { useEffect, useState } from 'react'
import { ExternalLink, RefreshCw } from 'lucide-react'
import { ApiError, type GoogleLink } from '../api'
import { navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { folderLabel } from './organize'
import { messageOf, notify, notifyError, PromptDialog, When } from './ui'

const pendingKey = 'seealso-google-pending'

interface Pending {
  slug: string
  action: 'link' | 'take-over'
  folder?: string
  url?: string
  path?: string
}

/** Where to come back to after Google: this page, without an earlier answer. */
function here() {
  const u = new URL(location.href)
  u.searchParams.delete('google')
  return u.pathname + u.search + u.hash
}

/**
 * Runs `act`; when the server says Google has not been given access yet,
 * remembers what was being done and goes to Google to ask. Returns false then.
 */
async function withGoogleAccess<T>(pending: Pending, act: () => Promise<T>): Promise<T | false> {
  try {
    return await act()
  } catch (e) {
    if (e instanceof ApiError && e.status === 428 && typeof e.body.start === 'string') {
      sessionStorage.setItem(pendingKey, JSON.stringify(pending))
      location.assign(e.body.start)
      return false
    }
    throw e
  }
}

export function LinkGoogleDocDialog({ folder, onClose }: { folder: string; onClose(): void }) {
  const ws = useWorkspace()
  return (
    <PromptDialog
      title="Link a Google Doc"
      label="Address of the Google Doc"
      intro={
        <>
          A copy is kept in <strong>{folderLabel(ws.nav, folder)}</strong> as a page, and refreshed every few minutes while the Doc changes. People edit it in Google Docs;
          the copy here is for reading, searching and linking.
        </>
      }
      hint="Paste the address from your browser, like https://docs.google.com/document/d/…/edit. Google Sheets and Slides cannot be linked."
      action="Link"
      onClose={onClose}
      onSubmit={async url => {
        const done = await withGoogleAccess({ slug: ws.slug, action: 'link', folder, url }, () => ws.api.linkGoogleDoc(folder, url, here()))
        if (done === false) return
        await ws.refresh()
        notify('The Google Doc is linked.')
        navigate(routes.doc(ws.slug, done.path))
      }}
    />
  )
}

/**
 * Finishes what was being done before going to Google, once back. Mounted
 * once in the workspace.
 */
export function GoogleReturn() {
  const ws = useWorkspace()
  useEffect(() => {
    const params = new URLSearchParams(location.search)
    const answer = params.get('google')
    if (!answer) return
    history.replaceState(history.state, '', here())
    const saved = sessionStorage.getItem(pendingKey)
    sessionStorage.removeItem(pendingKey)
    const pending: Pending | null = saved ? JSON.parse(saved) : null
    if (answer === 'declined') {
      notify('Google Docs were not linked: access to your Docs was not given.', 'error')
      return
    }
    if (answer === 'wrong_account') {
      notify('Google Docs were not linked: choose the same Google account you sign in here with.', 'error')
      return
    }
    if (answer !== 'connected' || !pending || pending.slug !== ws.slug) {
      if (answer === 'connected') notify('Your Google Docs can now be linked.')
      return
    }
    ;(async () => {
      if (pending.action === 'link' && pending.url !== undefined) {
        const { path } = await ws.api.linkGoogleDoc(pending.folder ?? '', pending.url, here())
        await ws.refresh()
        notify('The Google Doc is linked.')
        navigate(routes.doc(ws.slug, path))
      } else if (pending.action === 'take-over' && pending.path) {
        await ws.api.refreshGoogleDoc(pending.path, here(), true)
        notify('This copy is now refreshed with your access.')
      }
    })().catch(notifyError)
  }, [ws])
  return null
}

/** The address of a Google Doc, to open it in Google Docs. */
export const googleDocUrl = (fileId: string) => `https://docs.google.com/document/d/${encodeURIComponent(fileId)}/edit`

/** Says where a page comes from, and when it was last refreshed. */
export function GoogleBanner({ path, link, onRefreshed }: { path: string; link: GoogleLink; onRefreshed(): void }) {
  const ws = useWorkspace()
  const [busy, setBusy] = useState(false)
  const refresh = async (takeOver: boolean) => {
    setBusy(true)
    try {
      const done = await withGoogleAccess({ slug: ws.slug, action: 'take-over', path }, () => ws.api.refreshGoogleDoc(path, here(), takeOver))
      if (done === false) return
      notify(done.changed ? 'The copy is up to date with the Google Doc.' : 'Nothing has changed in the Google Doc.')
      onRefreshed()
    } catch (e) {
      notify(messageOf(e), 'error')
    } finally {
      setBusy(false)
    }
  }
  const linked = !!link.linked_by
  const failing = link.error
  return (
    <div className={`banner banner-google${failing ? ' banner-warning' : ''}`}>
      <span>
        A copy of a Google Doc{linked ? <>, linked by {link.linked_by}</> : null}.{' '}
        {link.checked_at && (
          <>
            Checked <When date={link.checked_at} />.{' '}
          </>
        )}
        {failing && <strong className="banner-problem">{failing}</strong>}
      </span>
      <span className="row">
        <a href={googleDocUrl(link.file_id)} target="_blank" rel="noreferrer" className="button small">
          <ExternalLink size={14} /> Edit in Google Docs
        </a>
        {ws.canEdit && linked && ws.features.google_docs && (
          <button type="button" className="button small" disabled={busy} onClick={() => refresh(false)}>
            <RefreshCw size={14} /> Refresh now
          </button>
        )}
        {ws.canEdit && failing && ws.features.google_docs && (
          <button type="button" className="button small" disabled={busy} onClick={() => refresh(true)} title="Refresh this copy with your Google access from now on">
            Use my access
          </button>
        )}
      </span>
    </div>
  )
}
