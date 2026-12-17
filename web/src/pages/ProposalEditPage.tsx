// Changing a page inside a proposal: what its author does after a reviewer
// asks for changes. The page is edited as it is in the proposal, and saving
// adds a version to the proposal, not to the workspace. There is no shared
// draft here: a proposal has one author.
import { useEffect, useRef, useState } from 'react'
import { Eye, GitPullRequestArrow } from 'lucide-react'
import type { Proposal } from '../api'
import { isStatus, messageOf, Modal, notify, notifyError } from '../components/ui'
import { RichEditor, type RichEditorHandle } from '../editor/RichEditor'
import { SourceEditor, type SourceEditorHandle } from '../editor/SourceEditor'
import { basename, titleFromPath } from '../paths'
import { Link, navigate, routes } from '../router'
import { useWorkspace } from '../workspace'

const isMarkdown = (path: string) => /\.(md|markdown|mdx)$/i.test(path)

export function ProposalEditPage({ path, number }: { path: string; number: string }) {
  const ws = useWorkspace()
  const { api, slug } = ws
  const markdown = isMarkdown(path)
  const [state, setState] = useState<{ proposal: Proposal; text: string; base: string } | { error: string } | null>(null)
  const [mode, setMode] = useState<'rich' | 'source'>(markdown ? 'rich' : 'source')
  const [doc, setDoc] = useState({ text: '', key: 0 })
  const [changed, setChanged] = useState(false)
  const [saving, setSaving] = useState(false)
  const [asking, setAsking] = useState(false)
  const [message, setMessage] = useState('')
  const rich = useRef<RichEditorHandle>(null)
  const source = useRef<SourceEditorHandle>(null)

  useEffect(() => {
    let cancelled = false
    ;(async () => {
      const { proposal, review } = await api.proposal(number)
      if (proposal.status !== 'open') throw new Error(`Proposal #${proposal.number} is closed.`)
      if (!review.is_author && !ws.isAdmin) throw new Error(`Only ${proposal.author}, who opened proposal #${proposal.number}, can change it.`)
      const file = await api.file(path, proposal.branch).catch(e => (isStatus(e, 404) ? null : Promise.reject(e)))
      if (file && file.content === null) throw new Error(`${basename(path)} is not a text file.`)
      const text = file?.content ?? (markdown ? `# ${titleFromPath(path)}\n\n` : '')
      if (cancelled) return
      setState({ proposal, text, base: proposal.head })
      setDoc({ text, key: 1 })
    })().catch(e => !cancelled && setState({ error: messageOf(e) }))
    return () => {
      cancelled = true
    }
  }, [api, number, path, markdown, ws.isAdmin])

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => changed && e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [changed])
  useEffect(() => {
    document.title = `Editing ${basename(path)} in proposal #${number} · ${ws.workspace.name}`
  }, [path, number, ws.workspace.name])

  const text = () => (mode === 'rich' ? rich.current?.getText() : source.current?.getText()) ?? doc.text
  const back = () => navigate(routes.proposal(slug, Number(number)))

  if (!state) return <div className="center-message muted">Opening the page…</div>
  if ('error' in state) {
    return (
      <div className="center-message">
        <h1>This page could not be opened</h1>
        <p>{state.error}</p>
        <Link to={routes.proposal(slug, Number(number))} className="button">
          Back to the proposal
        </Link>
      </div>
    )
  }

  const save = async () => {
    setSaving(true)
    try {
      await api.proposalCommit(number, state.base, message.trim() || `Update ${path}`, [{ path, content: text() }])
      setChanged(false)
      notify('The proposal has the new version. Reviewers are asked to look again.')
      back()
    } catch (e) {
      notifyError(e)
      setSaving(false)
    }
  }

  const switchMode = (to: 'rich' | 'source') => {
    if (to === mode) return
    const current = text()
    setDoc(d => ({ text: current, key: d.key + 1 }))
    setMode(to)
  }

  return (
    <div className="edit-page">
      <header className="edit-head">
        <div className="edit-title">
          <nav className="breadcrumbs">
            <Link to={routes.proposals(slug)}>Proposals</Link>
            <span className="crumb-sep">/</span>
            <Link to={routes.proposal(slug, state.proposal.number)}>#{state.proposal.number}</Link>
            <span className="crumb-sep">/</span>
            <span className="crumb-last">{basename(path)}</span>
          </nav>
          <span className="edit-status">
            <GitPullRequestArrow size={14} /> Editing in the proposal, not the workspace
          </span>
        </div>
        <div className="page-actions">
          {markdown && (
            <div className="segmented" role="group" aria-label="Editor">
              <button type="button" aria-pressed={mode === 'rich'} onClick={() => switchMode('rich')}>
                <Eye size={14} /> Rich
              </button>
              <button type="button" aria-pressed={mode === 'source'} onClick={() => switchMode('source')}>
                Markdown
              </button>
            </div>
          )}
          <button type="button" className="button" onClick={back}>
            Close
          </button>
          <button type="button" className="button primary" onClick={() => setAsking(true)} disabled={!changed}>
            Save to the proposal…
          </button>
        </div>
      </header>
      {mode === 'rich' ? (
        <RichEditor key={`rich-${doc.key}`} ref={rich} initial={doc.text} base="" path={path} onChange={() => setChanged(true)} />
      ) : (
        <SourceEditor key={`source-${doc.key}`} ref={source} initial={doc.text} path={path} onChange={() => setChanged(true)} />
      )}
      {asking && (
        <Modal title="Save to the proposal" onClose={() => !saving && setAsking(false)}>
          <form
            className="modal-body"
            onSubmit={e => {
              e.preventDefault()
              save()
            }}
          >
            <label className="field">
              <span>What changed? (optional)</span>
              <input value={message} onChange={e => setMessage(e.target.value)} placeholder={`Update ${path}`} autoFocus maxLength={200} />
            </label>
            <p className="hint">Approvals given so far were for the earlier version, so reviewers will be asked again.</p>
            <div className="modal-actions">
              <button type="button" className="button" onClick={() => setAsking(false)} disabled={saving}>
                Cancel
              </button>
              <button type="submit" className="button primary" disabled={saving}>
                {saving ? 'Saving…' : 'Save'}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  )
}
