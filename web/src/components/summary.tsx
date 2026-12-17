// Summaries: a few sentences in a page's front matter saying what it covers.
// Agents read them before deciding to read a page, so whether a page has one,
// and whether it is still current, is shown wherever pages are listed.
import { useState } from 'react'
import { AlertTriangle, Check, NotebookText, Pencil, Plus } from 'lucide-react'
import type { TreeEntry } from '../api'
import { navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { Modal, messageOf, notify } from './ui'

export type SummaryState = 'current' | 'stale' | 'missing'

export const summaryState = (e: { summary?: string; summary_stale?: boolean }): SummaryState => (!e.summary ? 'missing' : e.summary_stale ? 'stale' : 'current')

const words: Record<SummaryState, string> = {
  current: 'Has a summary',
  stale: 'Summary may be out of date: the page changed after it was written',
  missing: 'No summary yet',
}

/** Whether a page in a list has a summary, as a small mark with the summary in its tooltip. */
export function SummaryMark({ entry }: { entry: Pick<TreeEntry, 'summary' | 'summary_stale'> }) {
  const state = summaryState(entry)
  const label = entry.summary ? `${words[state]}: ${entry.summary}` : words[state]
  return <span className={`summary-mark summary-${state}`} title={label} aria-label={words[state]} role="img" />
}

/** What the marks mean. */
export function SummaryLegend() {
  return (
    <p className="summary-legend">
      <span>
        <span className="summary-mark summary-current" aria-hidden /> has a summary
      </span>
      <span>
        <span className="summary-mark summary-stale" aria-hidden /> summary may be out of date
      </span>
      <span>
        <span className="summary-mark summary-missing" aria-hidden /> no summary yet
      </span>
    </p>
  )
}

/** The page's summary above its text, or a note that it has none, with a way to write it. */
export function SummaryBox({ path, summary, stale, commit, readOnly, onSaved }: { path: string; summary?: string; stale?: boolean; commit: string; readOnly?: boolean; onSaved(): void }) {
  const ws = useWorkspace()
  const [editing, setEditing] = useState(false)
  const state = summaryState({ summary, summary_stale: stale })
  if (readOnly && !summary) return null
  return (
    <aside className={`doc-summary summary-box-${state}`} aria-label="Summary">
      <div className="doc-summary-head">
        <span className="doc-summary-label">
          <NotebookText size={13} /> Summary
        </span>
        {ws.canEdit && !readOnly && (
          <button type="button" className="button small quiet" onClick={() => setEditing(true)}>
            {state === 'missing' ? (
              <>
                <Plus size={13} /> Add a summary
              </>
            ) : state === 'stale' ? (
              <>
                <Check size={13} /> Review summary
              </>
            ) : (
              <>
                <Pencil size={13} /> Edit
              </>
            )}
          </button>
        )}
      </div>
      {summary ? <p>{summary}</p> : <p className="muted">This page has no summary yet. AI agents read a page’s summary to decide whether to read it, so pages without one are harder for them to find.</p>}
      {state === 'stale' && (
        <p className="doc-summary-stale">
          <AlertTriangle size={13} /> Written before the latest change to the page, so it may be out of date. Agents are told so too.
        </p>
      )}
      {editing && <SummaryDialog path={path} initial={summary ?? ''} stale={state === 'stale'} commit={commit} onClose={() => setEditing(false)} onSaved={onSaved} />}
    </aside>
  )
}

const maxLength = 1000

function SummaryDialog({ path, initial, stale, commit, onClose, onSaved }: { path: string; initial: string; stale: boolean; commit: string; onClose(): void; onSaved(): void }) {
  const ws = useWorkspace()
  const [text, setText] = useState(initial)
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const unchanged = text.trim().replace(/\s+/g, ' ') === initial
  const save = async () => {
    setBusy(true)
    setProblem('')
    try {
      const res = await ws.api.setSummary(path, text, commit)
      onClose()
      if (res.proposal) {
        notify('Pages here are reviewed, so the summary was proposed. It shows once the proposal is accepted.')
        navigate(routes.proposal(ws.slug, res.proposal.number))
        return
      }
      notify(res.confirmed ? 'The summary is marked as up to date.' : text.trim() ? 'Summary saved.' : 'Summary removed.')
      await ws.refresh()
      onSaved()
    } catch (e) {
      setProblem(messageOf(e))
      setBusy(false)
    }
  }
  return (
    <Modal title={initial ? 'Summary of this page' : 'Add a summary'} onClose={() => !busy && onClose()}>
      <form
        className="modal-body"
        onSubmit={e => {
          e.preventDefault()
          save()
        }}
      >
        <p className="modal-intro">
          Two to four sentences on what the page covers and the key facts or decisions in it, so that a person or an AI agent can tell from it alone whether to read the page. It
          is saved in the page’s front matter, with the page’s history.
        </p>
        <label className="field">
          <span>Summary</span>
          <textarea value={text} onChange={e => setText(e.target.value)} rows={5} maxLength={maxLength} autoFocus />
        </label>
        <p className="hint">
          {text.length} / {maxLength} characters
          {stale && unchanged && ' · Saving it unchanged marks it as up to date.'}
        </p>
        {problem && <p className="form-error">{problem}</p>}
        <div className="modal-actions">
          <button type="button" className="button" onClick={onClose} disabled={busy}>
            Cancel
          </button>
          <button type="submit" className="button primary" disabled={busy || (unchanged && !stale) || (!text.trim() && !initial)}>
            {busy ? 'Saving…' : stale && unchanged ? 'It is still right' : text.trim() || !initial ? 'Save summary' : 'Remove summary'}
          </button>
        </div>
      </form>
    </Modal>
  )
}
