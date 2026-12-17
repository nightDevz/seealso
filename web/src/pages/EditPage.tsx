// Editing a page.
//
// What is typed goes into the page's draft on the server every second or so.
// The draft is shared: in the rich editor, everyone who opens the page writes
// the same live document (editor/collab.ts) and sees the others' cursors. The
// Markdown source editor, and settling clashes, are done by one person at a
// time: they hold the draft alone, and the others wait or take over. A change
// saved elsewhere (a git push, an agent, another page editor) is merged into
// the draft by the server. "Save" turns the draft into a new version of the page.
import { useCallback, useEffect, useRef, useState } from 'react'
import { AlertTriangle, Check, Eye, GitPullRequestArrow, Loader2, Lock, PenLine, Users } from 'lucide-react'
import { type EditorRef, type Requirement } from '../api'
import { Breadcrumbs } from './DocPage'
import { Avatar, ConfirmDialog, Modal, avatarColour, isStatus, messageOf, notify, notifyError } from '../components/ui'
import { CollabProvider, LockedByError } from '../editor/collab'
import { ConflictResolver } from '../editor/ConflictResolver'
import { countConflicts } from '../editor/engine'
import { RichEditor, type RichEditorHandle } from '../editor/RichEditor'
import { SourceEditor, type SourceEditorHandle } from '../editor/SourceEditor'
import { MarkdownView } from '../markdown/render'
import { basename, titleFromPath } from '../paths'
import { navigate, routes } from '../router'
import { useLiveEvent, useWorkspace } from '../workspace'

type Mode = 'rich' | 'source'
type Phase =
  | { kind: 'loading' }
  | { kind: 'error'; message: string }
  | { kind: 'locked'; editor: EditorRef | null; content: string; exclusive: boolean }
  | { kind: 'editing' }
type Status = 'saved' | 'unsaved' | 'saving' | 'error'
type Peer = { id: number; name: string; color: string }

const isMarkdown = (path: string) => /\.(md|markdown|mdx)$/i.test(path)

/** Who approves changes here, for a sentence: "ana@example.com or ben@example.com". */
export function reviewersText(required: Requirement[]) {
  const names = new Set<string>()
  for (const r of required) {
    if (r.admin_only || r.reviewers.length === 0) names.add('a workspace administrator')
    else names.add(r.reviewers.join(' or '))
  }
  return [...names].join(', and ')
}
const autosaveMs = 1200

export function EditPage({ path }: { path: string }) {
  const ws = useWorkspace()
  const { slug, api, user } = ws
  const markdown = isMarkdown(path)
  const [phase, setPhase] = useState<Phase>({ kind: 'loading' })
  const [mode, setMode] = useState<Mode>(() => (markdown && localStorage.getItem('seealso.mode') !== 'source' ? 'rich' : 'source'))
  // The text handed to the editor. A new key remounts it, which is how a merged draft is loaded.
  const [doc, setDoc] = useState({ text: '', key: 0 })
  const [status, setStatus] = useState<Status>('saved')
  const [conflicts, setConflicts] = useState(0)
  // Clashes are settled with choices (the resolver) unless the person asks to edit the markers by hand.
  const [resolving, setResolving] = useState(true)
  const [dialog, setDialog] = useState<null | { type: 'save' } | { type: 'discard' } | { type: 'source' } | { type: 'differs'; blocks: number[]; message: string }>(null)
  const [message, setMessage] = useState('')
  const [description, setDescription] = useState('')
  const [saving, setSaving] = useState(false)
  // Changes in a reviewed folder are proposed, not saved, unless this person reviews it.
  const [review, setReview] = useState<{ needs: boolean; who: string }>({ needs: false, who: '' })
  const [proposing, setProposing] = useState(false)
  // Editing together: the others here, and whether the shared document has arrived.
  const [peers, setPeers] = useState<Peer[]>([])
  const [joining, setJoining] = useState(false)

  const rich = useRef<RichEditorHandle>(null)
  const source = useRef<SourceEditorHandle>(null)
  const collab = useRef<CollabProvider | null>(null)
  const s = useRef({
    base: '', // the version the draft is based on
    fileText: null as string | null, // the saved page; null when the page is new
    sent: '', // the text of the last draft the server accepted
    known: '', // the text last read from the editor
    busy: null as Promise<void> | null,
    timer: undefined as ReturnType<typeof setTimeout> | undefined,
    finished: false, // saved or discarded: nothing more to store
    editing: false,
  })

  const currentText = useCallback(() => {
    const handle = mode === 'rich' ? rich.current : source.current
    if (handle) s.current.known = handle.getText()
    return s.current.known
  }, [mode])

  const dropCollab = useCallback(() => {
    collab.current?.destroy()
    collab.current = null
    setPeers([])
    setJoining(false)
  }, [])

  const showLocked = useCallback(
    (editor: EditorRef | null, content: string, exclusive: boolean) => {
      s.current.editing = false
      clearTimeout(s.current.timer)
      dropCollab()
      setPhase({ kind: 'locked', editor, content, exclusive })
    },
    [dropCollab],
  )

  const startEditing = useCallback((text: string, base: string, conflictCount: number) => {
    const st = s.current
    st.base = base
    st.sent = text
    st.known = text
    st.editing = true
    setConflicts(conflictCount)
    if (conflictCount > 0) {
      setMode('source')
      setResolving(true)
    }
    setDoc(d => ({ text, key: d.key + 1 }))
    setStatus('saved')
    setPhase({ kind: 'editing' })
  }, [])

  // Stores the draft. `force` sends it even when the text is unchanged, which
  // makes the server merge in anything saved elsewhere since.
  const store = useRef((_force = false): Promise<void> => Promise.resolve())

  /**
   * Holds the page alone, for the source editor or the resolver: leaves the
   * shared document (sending the others away) and stores the draft as held.
   */
  const enterExclusive = useCallback(
    async (text: string, base: string, takeOver: boolean) => {
      const shared = collab.current
      collab.current = null
      setPeers([])
      setJoining(false)
      if (shared) {
        shared.reset()
        takeOver = true // the draft's last writer may be one of the others
      }
      const mine = await api.putDraft(path, text, base, { takeOver, shared: false })
      // The server counts clashes only when it merges; the text may hold markers from before.
      startEditing(mine.content, mine.base_commit, Math.max(mine.conflicts, countConflicts(mine.content)))
    },
    [api, path, startEditing],
  )

  /**
   * Joins the page's shared document (or starts it, from `text`, when nobody
   * is there), and shows the rich editor on it.
   */
  const enterShared = useCallback(
    async (text: string, base: string, takeOver: boolean) => {
      const st = s.current
      collab.current?.destroy()
      const provider = new CollabProvider(api.collabUrl(path), { name: user.name, color: avatarColour(user.name) })
      collab.current = provider
      provider.on('locked', editor => {
        if (collab.current !== provider) return
        showLocked(editor, st.known, true)
      })
      provider.on('gone', actor => {
        if (collab.current !== provider || st.finished) return
        st.finished = true
        notify(actor ? `${actor} discarded the draft of this page.` : 'The draft of this page was discarded.')
        navigate(st.fileText === null ? routes.workspace(slug) : routes.doc(slug, path))
      })
      provider.on('leader', () => collab.current === provider && void store.current(true))
      provider.on('synced', () => collab.current === provider && setJoining(false))
      // The version the shared text is based on travels with it, so everyone stores against the same one.
      provider.meta.observe(() => {
        const base = provider.meta.get('base')
        if (collab.current === provider && typeof base === 'string' && base) st.base = base
      })
      provider.awareness.on('change', () => collab.current === provider && setPeers(provider.peers()))
      provider.connect()
      let hello
      try {
        hello = await provider.ready
      } catch (e) {
        if (collab.current === provider) dropCollab()
        if (e instanceof LockedByError) return showLocked(e.editor, text, true)
        throw e
      }
      if (collab.current !== provider) return
      if (hello.init) {
        // Nobody is here: the text goes in, and the draft is stored as shared.
        const mine = await api.putDraft(path, text, base, { takeOver, shared: true })
        if (mine.conflicts > 0 || countConflicts(mine.content) > 0) return enterExclusive(mine.content, mine.base_commit, true)
        text = mine.content
        base = mine.base_commit
      } else setJoining(true)
      setPeers(provider.peers())
      startEditing(text, base, 0)
      setMode('rich')
    },
    [api, path, slug, user.name, showLocked, dropCollab, enterExclusive, startEditing],
  )

  // Opens the page for editing: reads the page and its draft, then joins or holds it.
  const open = useCallback(
    async (takeOver: boolean) => {
      const st = s.current
      try {
        const [file, draft, reviewers] = await Promise.all([
          api.file(path).catch(e => (isStatus(e, 404) ? null : Promise.reject(e))),
          api.draft(path).catch(e => (isStatus(e, 404) ? null : Promise.reject(e))),
          api.reviewersOf([path]).catch(() => null),
        ])
        if (reviewers) setReview({ needs: reviewers.needs_review, who: reviewersText(reviewers.required) })
        if (file && file.content === null) return setPhase({ kind: 'error', message: `${basename(path)} is not a text file, so it cannot be edited here.` })
        if (file?.google)
          return setPhase({ kind: 'error', message: `${basename(path)} is a copy of a Google Doc. Edit it in Google Docs; the copy here follows within a few minutes.` })
        st.fileText = file ? file.content : null
        const text = draft?.content ?? file?.content ?? (markdown ? `# ${titleFromPath(path)}\n\n` : '')
        const base = draft?.base_commit ?? file?.commit ?? ws.head
        if (draft?.editor && draft.editor.id !== user.id && draft.exclusive && !takeOver) return showLocked(draft.editor, draft.content, true)
        const shared = markdown && mode === 'rich' && !(draft && draft.conflicts > 0)
        if (shared) await enterShared(text, base, takeOver)
        else await enterExclusive(text, base, takeOver)
      } catch (e) {
        if (isStatus(e, 423)) return showLocked((e.body.editor as EditorRef) ?? null, '', true)
        setPhase({ kind: 'error', message: messageOf(e) })
      }
    },
    // ws.head and mode are read once, when opening
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [api, path, markdown, user.id, showLocked, enterShared, enterExclusive],
  )

  store.current = (force = false): Promise<void> => {
    const st = s.current
    clearTimeout(st.timer)
    const run = async (): Promise<void> => {
      if (!st.editing || st.finished) return
      const text = currentText()
      if (text === st.sent && !force) return setStatus('saved')
      setStatus('saving')
      const shared = collab.current
      try {
        const draft = await api.putDraft(path, text, st.base, { shared: !!shared })
        if (st.finished || collab.current !== shared) return
        const typedSince = currentText() !== text
        if (draft.merged && shared && !shared.leader) {
          // Something saved elsewhere was merged into the stored draft. The leader folds it
          // into the shared document; this browser keeps its base, so that its next store
          // merges again until the document has it.
          setStatus(typedSince ? 'unsaved' : 'saved')
          if (typedSince) st.timer = setTimeout(() => store.current(), autosaveMs)
          return
        }
        if (draft.merged && typedSince && !shared) {
          // The merge result would wipe out what was typed while it was on its way.
          // Keep the old base and send again, so the server merges into the newer text.
          return run()
        }
        st.base = draft.base_commit
        st.sent = draft.merged ? draft.content : text
        setConflicts(draft.conflicts)
        if (draft.merged) {
          st.known = draft.content
          if (draft.conflicts > 0) {
            if (shared) await enterExclusive(draft.content, draft.base_commit, true)
            else {
              setMode('source')
              setResolving(true)
              setDoc(d => ({ text: draft.content, key: d.key + 1 }))
            }
          } else if (shared) rich.current?.replace(draft.content, draft.base_commit)
          else setDoc(d => ({ text: draft.content, key: d.key + 1 }))
          notify(
            draft.conflicts > 0
              ? 'This page was changed elsewhere, and some of it clashes with your draft. Choose what to keep in each clash.'
              : shared
                ? 'This page was changed elsewhere. The change was merged into the shared draft.'
                : 'This page was changed elsewhere. The changes were merged into your draft.',
          )
        }
        setStatus(typedSince ? 'unsaved' : 'saved')
        if (typedSince) st.timer = setTimeout(() => store.current(), autosaveMs)
      } catch (e) {
        if (isStatus(e, 423)) return showLocked((e.body.editor as EditorRef) ?? null, text, true)
        setStatus('error')
        st.timer = setTimeout(() => store.current(), 5000)
      }
    }
    // One request at a time, in order.
    const next = (st.busy ?? Promise.resolve()).then(run)
    st.busy = next.finally(() => {
      if (st.busy === queued) st.busy = null
    })
    const queued = st.busy
    return next
  }

  const onChange = useCallback(() => {
    const st = s.current
    setStatus('unsaved')
    clearTimeout(st.timer)
    st.timer = setTimeout(() => store.current(), autosaveMs)
  }, [])

  useEffect(() => {
    open(false)
  }, [open])

  // Leaving the editor: keep what was typed, or give the page back if nothing was.
  const leave = useRef(() => {})
  leave.current = () => {
    const st = s.current
    const shared = collab.current
    if (!st.editing || st.finished) return
    let text = st.known
    try {
      text = currentText()
    } catch {
      // the editor is already gone; use what was last read from it
    }
    const untouched = text === (st.fileText ?? (markdown ? `# ${titleFromPath(path)}\n\n` : ''))
    const alone = !shared || shared.peers().length === 0
    if (untouched && alone) api.deleteDraft(path).catch(() => {})
    else if (text !== st.sent) api.putDraft(path, text, st.base, { shared: !!shared }).catch(() => {})
  }
  useEffect(() => {
    const st = s.current
    return () => {
      leave.current()
      clearTimeout(st.timer)
      st.editing = false
      dropCollab()
    }
  }, [dropCollab])

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (status === 'unsaved' || status === 'saving' || status === 'error') e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [status])

  useEffect(() => ws.setWhere(path, phase.kind === 'editing'), [ws.setWhere, path, phase.kind])
  useEffect(() => {
    document.title = `Editing ${basename(path)} · ${ws.workspace.name}`
  }, [path, ws.workspace.name])

  // Saved elsewhere while this page is open for editing: merge it into the draft now.
  // In a shared document the leader does that for everyone; the others are told.
  useLiveEvent(
    e => e.type === 'head' && s.current.editing && !s.current.finished && (!e.paths || e.paths.includes(path)),
    e => {
      const shared = collab.current
      if (!shared || shared.leader) void store.current(true)
      if (shared && e.actor_id && e.actor_id !== user.id && e.paths?.includes(path))
        notify(`${e.actor} saved this page as a new version. ${shared.leader ? 'You are' : 'You are all'} still editing it.`)
    },
  )

  // While someone else holds the page, show their draft as it grows, and notice when they let go.
  const lockedBy = phase.kind === 'locked' ? (phase.editor?.id ?? '') : null
  useEffect(() => {
    if (lockedBy === null) return
    const poll = setInterval(async () => {
      try {
        const draft = await api.draft(path)
        setPhase(p =>
          p.kind === 'locked' ? { kind: 'locked', editor: draft.editor && draft.editor.id !== user.id ? draft.editor : null, content: draft.content, exclusive: draft.exclusive } : p,
        )
      } catch (e) {
        if (isStatus(e, 404)) setPhase(p => (p.kind === 'locked' ? { ...p, editor: null, exclusive: false } : p))
      }
    }, 4000)
    return () => clearInterval(poll)
  }, [lockedBy, api, path, user.id])

  const preferRich = () => markdown && localStorage.getItem('seealso.mode') !== 'source'

  // A choice in the resolver: the draft changes, and once no clash is left the editor comes back.
  const resolved = (next: string) => {
    const st = s.current
    st.known = next
    const left = countConflicts(next)
    setConflicts(left)
    if (left === 0 && preferRich()) {
      enterShared(next, st.base, true).catch(notifyError)
      return
    }
    setDoc(d => ({ text: next, key: d.key + 1 }))
    onChange()
  }

  const switchMode = async (to: Mode, confirmed = false) => {
    if (to === mode) return
    const st = s.current
    const text = currentText()
    if (to === 'source' && collab.current && peers.length > 0 && !confirmed) return setDialog({ type: 'source' })
    setDialog(null)
    localStorage.setItem('seealso.mode', to)
    try {
      if (to === 'source') {
        if (collab.current) await enterExclusive(text, st.base, true)
        else setDoc(d => ({ text, key: d.key + 1 }))
        setMode('source')
      } else await enterShared(text, st.base, true)
    } catch (e) {
      if (isStatus(e, 423)) return showLocked((e.body.editor as EditorRef) ?? null, text, true)
      notifyError(e)
    }
  }

  const exit = () => navigate(s.current.fileText === null ? routes.workspace(slug) : routes.doc(slug, path))

  const commit = async (commitMessage: string, acceptDifference = false) => {
    const st = s.current
    setSaving(true)
    try {
      await store.current(true) // the draft now includes everything saved elsewhere
      if (!st.editing) return setDialog(null)
      const text = currentText()
      if (countConflicts(text) > 0) {
        setDialog(null)
        if (collab.current) await enterExclusive(text, st.base, true)
        else {
          setMode('source')
          setConflicts(countConflicts(text))
          setResolving(true)
        }
        return notify('Settle the clashes first: choose what to keep in each.', 'error')
      }
      if (mode === 'rich' && !acceptDifference) {
        const verdict = rich.current!.check()
        if (!verdict.ok) return setDialog({ type: 'differs', blocks: verdict.changed, message: commitMessage })
      }
      // From here nothing more goes into the draft: it is becoming the version.
      // (Without this, the "page changed" event for this very save would store the draft again.)
      st.finished = true
      const fallback = `${st.fileText === null ? 'Add' : 'Update'} ${path}`
      if (proposing) {
        let made
        try {
          made = await api.propose(commitMessage.trim() || fallback, description.trim(), st.base, [{ path, content: text }])
        } catch (e) {
          st.finished = false
          throw e
        }
        notify(review.needs ? `Proposed. ${review.who} will be asked to approve it.` : 'Proposed. It waits under Proposals until someone accepts it.')
        navigate(routes.proposal(slug, made.proposal.number))
        return
      }
      try {
        await api.commit(st.base, commitMessage.trim() || fallback, [{ path, content: text }])
      } catch (e) {
        st.finished = false
        throw e
      }
      await ws.refresh().catch(() => {})
      notify(st.fileText === null ? 'The page was created.' : 'Saved as a new version.')
      navigate(routes.doc(slug, path))
    } catch (e) {
      if (isStatus(e, 403) && e.code === 'review_required') {
        // The rules changed while this page was open: propose instead.
        setReview({ needs: true, who: reviewersText((e.body.unmet as Requirement[]) ?? []) })
        setProposing(true)
        notify(e.message, 'error')
      } else if (isStatus(e, 409)) {
        // Someone saved between the merge and this save: merge again and let the person look.
        setDialog(null)
        await store.current(true)
        notify('The page changed while you were saving. Look over the merged text and save again.', 'error')
      } else notifyError(e)
    } finally {
      setSaving(false)
    }
  }

  const openSave = useCallback(() => {
    setProposing(review.needs)
    setDialog(d => d ?? { type: 'save' })
  }, [review.needs])

  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === 's' && (e.metaKey || e.ctrlKey) && s.current.editing) {
        e.preventDefault()
        openSave()
      }
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [openSave])

  if (phase.kind === 'loading') return <div className="center-message muted">Opening the page…</div>
  if (phase.kind === 'error') {
    return (
      <div className="center-message">
        <h1>This page could not be opened for editing</h1>
        <p>{phase.message}</p>
        <button type="button" className="button" onClick={exit}>
          Back
        </button>
      </div>
    )
  }
  if (phase.kind === 'locked') {
    return (
      <article className="page">
        <Breadcrumbs path={path} last={basename(path)} />
        <div className="banner banner-draft">
          <span>
            <Lock size={15} />{' '}
            {phase.editor && phase.exclusive ? (
              <>
                <strong>{phase.editor.name}</strong> is editing the Markdown source of this page, which one person does at a time. Below is their draft as it stands.
              </>
            ) : phase.editor ? (
              <>
                <strong>{phase.editor.name}</strong> is editing this page. Below is their draft as it stands.
              </>
            ) : (
              'No one is editing this page now.'
            )}
          </span>
          <span className="row">
            <button type="button" className="button small" onClick={exit}>
              Back to the page
            </button>
            {ws.canEdit && (
              <button type="button" className="button small primary" onClick={() => open(!!phase.editor && phase.exclusive)}>
                {phase.editor && phase.exclusive ? 'Take over editing' : phase.editor ? 'Edit with them' : 'Edit'}
              </button>
            )}
          </span>
        </div>
        {phase.editor && phase.exclusive && <p className="hint">Taking over continues from their draft and stops their editing. Nothing they wrote is lost.</p>}
        {markdown ? <MarkdownView source={phase.content} path={path} /> : <pre className="code-file">{phase.content}</pre>}
      </article>
    )
  }

  const statusLine = joining
    ? (
        <>
          <Loader2 size={14} className="spin" /> Joining…
        </>
      )
    : {
        saved: (
          <>
            <Check size={14} /> Draft stored
          </>
        ),
        unsaved: (
          <>
            <PenLine size={14} /> Typing…
          </>
        ),
        saving: (
          <>
            <Loader2 size={14} className="spin" /> Storing draft…
          </>
        ),
        error: (
          <>
            <AlertTriangle size={14} /> Draft not stored. Trying again…
          </>
        ),
      }[status]

  return (
    <div className="edit-page">
      <header className="edit-head">
        <div className="edit-title">
          <Breadcrumbs path={path} last={basename(path)} />
          <span className={`edit-status edit-status-${status}`} role="status">
            {statusLine}
          </span>
          {peers.length > 0 && (
            <span className="edit-peers" title={`Editing with ${peers.map(p => p.name).join(', ')}`} aria-label={`Editing with ${peers.map(p => p.name).join(', ')}`}>
              <Users size={14} />
              {peers.slice(0, 4).map(p => (
                <Avatar key={p.id} name={p.name} />
              ))}
              {peers.length > 4 && <span className="people-more">+{peers.length - 4}</span>}
            </span>
          )}
        </div>
        <div className="page-actions">
          {markdown && !(conflicts > 0 && resolving) && (
            <div className="segmented" role="group" aria-label="Editor">
              <button type="button" aria-pressed={mode === 'rich'} onClick={() => switchMode('rich')} disabled={conflicts > 0}>
                <Eye size={14} /> Rich
              </button>
              <button type="button" aria-pressed={mode === 'source'} onClick={() => switchMode('source')}>
                Markdown
              </button>
            </div>
          )}
          <button type="button" className="button quiet" onClick={() => setDialog({ type: 'discard' })}>
            Discard draft
          </button>
          <button
            type="button"
            className="button"
            onClick={async () => {
              await store.current()
              exit()
            }}
          >
            Close
          </button>
          <button type="button" className="button primary" onClick={openSave}>
            {review.needs ? (
              <>
                <GitPullRequestArrow size={15} /> Propose…
              </>
            ) : (
              'Save…'
            )}
          </button>
        </div>
      </header>

      {conflicts > 0 && !resolving && (
        <div className="banner banner-warning">
          <span>
            <AlertTriangle size={15} /> This page was changed elsewhere in {conflicts === 1 ? 'a place' : `${conflicts} places`} you also changed. Each clash is marked: your
            text is between <code>&lt;&lt;&lt;&lt;&lt;&lt;&lt; your draft</code> and <code>=======</code>, the other text is between <code>=======</code> and{' '}
            <code>&gt;&gt;&gt;&gt;&gt;&gt;&gt; saved elsewhere</code>. Keep what is right and delete the three marker lines.
          </span>
          <span className="row">
            <button type="button" className="button small" onClick={() => source.current?.find(/^<{7}( |$)/)}>
              Show the first one
            </button>
            <button
              type="button"
              className="button small"
              onClick={() => {
                setDoc(d => ({ text: currentText(), key: d.key + 1 }))
                setResolving(true)
              }}
            >
              Choose what to keep
            </button>
          </span>
        </div>
      )}

      {conflicts > 0 && resolving ? (
        <ConflictResolver text={doc.text} onChange={resolved} onEditByHand={() => setResolving(false)} />
      ) : mode === 'rich' ? (
        <RichEditor key={`rich-${doc.key}`} ref={rich} initial={doc.text} base={s.current.base} path={path} onChange={onChange} collab={collab.current} />
      ) : (
        <SourceEditor
          key={`source-${doc.key}`}
          ref={source}
          initial={doc.text}
          path={path}
          onChange={() => {
            onChange()
            if (conflicts > 0) setConflicts(countConflicts(source.current?.getText() ?? ''))
          }}
        />
      )}

      {dialog?.type === 'save' && (
        <Modal
          title={proposing ? 'Propose this change' : s.current.fileText === null ? 'Create this page' : 'Save a new version'}
          onClose={() => !saving && setDialog(null)}
        >
          <form
            className="modal-body"
            onSubmit={e => {
              e.preventDefault()
              commit(message)
            }}
          >
            {proposing && (
              <p className="modal-intro">
                {review.needs ? (
                  <>
                    Changes here are approved by <strong>{review.who}</strong>. The page stays as it is until the change is accepted; your draft becomes the proposal.
                  </>
                ) : (
                  'The page stays as it is until someone accepts the proposal; your draft becomes the proposal.'
                )}
              </p>
            )}
            {peers.length > 0 && !proposing && (
              <p className="modal-intro">
                You are editing this page with {peers.map(p => p.name).join(' and ')}. The version saved is the shared draft as it is now, with their changes in it.
              </p>
            )}
            <label className="field">
              <span>{proposing ? 'Title' : 'What changed? (optional)'}</span>
              <input value={message} onChange={e => setMessage(e.target.value)} placeholder={`${s.current.fileText === null ? 'Add' : 'Update'} ${path}`} autoFocus maxLength={200} />
            </label>
            {proposing ? (
              <label className="field">
                <span>Why, for the reviewer (optional)</span>
                <textarea value={description} onChange={e => setDescription(e.target.value)} rows={3} maxLength={4000} />
              </label>
            ) : (
              <p className="hint">This note appears in the page’s history, and in git for those who use it.</p>
            )}
            {!review.needs && (
              <label className="check">
                <input type="checkbox" checked={proposing} onChange={e => setProposing(e.target.checked)} /> Propose it for review instead of saving
              </label>
            )}
            <div className="modal-actions">
              <button type="button" className="button" onClick={() => setDialog(null)} disabled={saving}>
                Cancel
              </button>
              <button type="submit" className="button primary" disabled={saving}>
                {saving ? (proposing ? 'Proposing…' : 'Saving…') : proposing ? 'Propose' : 'Save'}
              </button>
            </div>
          </form>
        </Modal>
      )}
      {dialog?.type === 'differs' && (
        <Modal title="Some formatting will not be saved exactly" onClose={() => setDialog(null)}>
          <div className="modal-body">
            <p>
              {dialog.blocks.length === 1 ? 'One part' : `${dialog.blocks.length} parts`} of this page cannot be written to Markdown exactly as shown, so {dialog.blocks.length === 1 ? 'it' : 'they'}{' '}
              would look different after saving. The rest of the page is not affected.
            </p>
            <p className="hint">You can look at the part and change it, fix it in the Markdown source, or save it as it is.</p>
            <div className="modal-actions">
              <button
                type="button"
                className="button"
                onClick={() => {
                  setDialog(null)
                  rich.current?.reveal(dialog.blocks[0])
                }}
              >
                Show me
              </button>
              <button
                type="button"
                className="button"
                onClick={() => {
                  setDialog(null)
                  switchMode('source')
                }}
              >
                Open the Markdown
              </button>
              <button type="button" className="button primary" disabled={saving} onClick={() => commit(dialog.message, true)}>
                Save anyway
              </button>
            </div>
          </div>
        </Modal>
      )}
      {dialog?.type === 'source' && (
        <ConfirmDialog title="Edit the Markdown alone?" action="Open the Markdown" onClose={() => setDialog(null)} onConfirm={() => switchMode('source', true)}>
          <p>
            The Markdown source is edited by one person at a time. {peers.map(p => p.name).join(' and ')} will be asked to wait, and can carry on in the rich editor once you
            switch back. Nothing anyone wrote is lost.
          </p>
        </ConfirmDialog>
      )}
      {dialog?.type === 'discard' && (
        <ConfirmDialog
          title="Discard this draft?"
          action="Discard"
          danger
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            s.current.finished = true
            clearTimeout(s.current.timer)
            await api.deleteDraft(path)
            exit()
          }}
        >
          <p>
            Everything typed since the last saved version will be thrown away{peers.length > 0 ? `, also what ${peers.map(p => p.name).join(' and ')} typed` : ''}
            {s.current.fileText === null ? ', and the page will not be created' : ''}. This cannot be undone.
          </p>
        </ConfirmDialog>
      )}
    </div>
  )
}
