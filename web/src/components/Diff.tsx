// Shows a change: for a page, as readers see it, with added and removed text
// marked (RenderedDiff); or as the unified diff git prints, line by line.
import { useMemo, useState } from 'react'
import type { DiffResult } from '../api'
import { RenderedDiff } from './RenderedDiff'

const isMarkdown = (path: string) => /\.(md|markdown|mdx)$/i.test(path)
type View = 'rendered' | 'source'

interface Row {
  kind: 'hunk' | 'add' | 'del' | 'same' | 'note'
  text: string
  oldLine?: number
  newLine?: number
}

function parsePatch(patch: string): Row[] {
  const rows: Row[] = []
  let oldLine = 0
  let newLine = 0
  let inHunk = false
  for (const line of patch.split('\n')) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@(.*)$/.exec(line)
    if (hunk) {
      oldLine = Number(hunk[1])
      newLine = Number(hunk[2])
      inHunk = true
      rows.push({ kind: 'hunk', text: hunk[3].trim() })
    } else if (!inHunk) {
      continue // the file header
    } else if (line.startsWith('+')) rows.push({ kind: 'add', text: line.slice(1), newLine: newLine++ })
    else if (line.startsWith('-')) rows.push({ kind: 'del', text: line.slice(1), oldLine: oldLine++ })
    else if (line.startsWith(' ')) rows.push({ kind: 'same', text: line.slice(1), oldLine: oldLine++, newLine: newLine++ })
    else if (line.startsWith('\\')) rows.push({ kind: 'note', text: line.slice(2) })
  }
  return rows
}

export function countChanges(patch: string) {
  const rows = parsePatch(patch)
  return { added: rows.filter(r => r.kind === 'add').length, removed: rows.filter(r => r.kind === 'del').length }
}

export function Diff({ diff }: { diff: DiffResult }) {
  const rows = useMemo(() => parsePatch(diff.patch), [diff.patch])
  const page = isMarkdown(diff.path) && diff.old !== null && diff.new !== null
  const [view, setView] = useState<View>(() => (localStorage.getItem('seealso.diff') === 'source' ? 'source' : 'rendered'))
  if (diff.binary) return <p className="diff-empty">This file is not text, so its changes cannot be shown line by line.</p>
  if (!rows.length) {
    if (diff.old === null && diff.new !== null) return <p className="diff-empty">The file was added, empty.</p>
    if (diff.old !== null && diff.new === null) return <p className="diff-empty">The file was deleted.</p>
    return <p className="diff-empty">No changes to the text of this file.</p>
  }
  const choose = (v: View) => {
    localStorage.setItem('seealso.diff', v)
    setView(v)
  }
  const sign = { add: '+', del: '−', same: '', hunk: '', note: '' }
  return (
    <>
      {page && (
        <div className="diff-views">
          <div className="segmented small" role="group" aria-label="How to show the change">
            <button type="button" aria-pressed={view === 'rendered'} onClick={() => choose('rendered')}>
              As the page reads
            </button>
            <button type="button" aria-pressed={view === 'source'} onClick={() => choose('source')}>
              Markdown
            </button>
          </div>
        </div>
      )}
      {page && view === 'rendered' ? <RenderedDiff path={diff.path} oldText={diff.old!} newText={diff.new!} refAt={diff.to} /> : <Lines rows={rows} sign={sign} />}
    </>
  )
}

function Lines({ rows, sign }: { rows: Row[]; sign: Record<Row['kind'], string> }) {
  return (
    <div className="diff" role="table" aria-label="Changes">
      {rows.map((row, i) =>
        row.kind === 'hunk' ? (
          <div key={i} className="diff-row diff-hunk" role="row">
            <span className="diff-gap">⋯</span>
            <span className="diff-text">{row.text}</span>
          </div>
        ) : row.kind === 'note' ? (
          <div key={i} className="diff-row diff-note" role="row">
            <span className="diff-gap" />
            <span className="diff-text">{row.text}</span>
          </div>
        ) : (
          <div key={i} className={`diff-row diff-${row.kind}`} role="row">
            <span className="diff-num">{row.oldLine ?? ''}</span>
            <span className="diff-num">{row.newLine ?? ''}</span>
            <span className="diff-sign" aria-label={row.kind === 'add' ? 'added' : row.kind === 'del' ? 'removed' : undefined}>
              {sign[row.kind]}
            </span>
            <span className="diff-text">{row.text || ' '}</span>
          </div>
        ),
      )}
    </div>
  )
}
