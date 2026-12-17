// Settling the clashes a merge left in a draft, one choice at a time, without
// seeing a marker line. Each clash shows the two texts side by side; "Keep
// mine", "Keep theirs" or "Keep both" settles it. The source editor stays
// one click away for anything the choices cannot express.
import { useMemo } from 'react'
import { AlertTriangle, Code } from 'lucide-react'
import { resolveConflict, splitConflicts, type Choice, type Clash } from './engine'

export function ConflictResolver({ text, onChange, onEditByHand }: { text: string; onChange(next: string): void; onEditByHand(): void }) {
  const parts = useMemo(() => splitConflicts(text), [text])
  const clashes = parts.filter(p => p.kind === 'clash').length
  let n = -1

  const settle = (index: number, choice: Choice) => onChange(resolveConflict(text, index, choice))
  const settleAll = (choice: Choice) => {
    let next = text
    for (let i = 0; i < clashes; i++) next = resolveConflict(next, 0, choice)
    onChange(next)
  }

  return (
    <div className="conflicts">
      <div className="banner banner-warning">
        <span>
          <AlertTriangle size={15} /> This page was changed elsewhere in {clashes === 1 ? 'a place' : `${clashes} places`} you also changed. Choose which text to keep
          for each; the rest of your draft is kept as it is.
        </span>
        <span className="row">
          {clashes > 1 && (
            <>
              <button type="button" className="button small" onClick={() => settleAll('mine')}>
                Keep all of mine
              </button>
              <button type="button" className="button small" onClick={() => settleAll('theirs')}>
                Keep all of theirs
              </button>
            </>
          )}
          <button type="button" className="button small quiet" onClick={onEditByHand}>
            <Code size={14} /> Edit by hand
          </button>
        </span>
      </div>
      <div className="conflicts-body">
        {parts.map((part, i) => {
          if (part.kind === 'text') return <Context key={i} part={part} first={i === 0} last={i === parts.length - 1} />
          const index = ++n
          return (
            <section key={i} className="clash" aria-label={`Clash ${index + 1} of ${clashes}`}>
              <div className="clash-side clash-mine">
                <h3>Your draft</h3>
                {part.mine ? <pre>{part.mine}</pre> : <p className="muted">(nothing: you removed this)</p>}
                <button type="button" className="button small primary" onClick={() => settle(index, 'mine')}>
                  Keep mine
                </button>
              </div>
              <div className="clash-side clash-theirs">
                <h3>Saved elsewhere</h3>
                {part.theirs ? <pre>{part.theirs}</pre> : <p className="muted">(nothing: it was removed)</p>}
                <button type="button" className="button small primary" onClick={() => settle(index, 'theirs')}>
                  Keep theirs
                </button>
              </div>
              {part.mine && part.theirs && (
                <div className="clash-both">
                  <button type="button" className="button small" onClick={() => settle(index, 'both')}>
                    Keep both, mine first
                  </button>
                </div>
              )}
            </section>
          )
        })}
      </div>
    </div>
  )
}

/** The text around a clash: the last lines before it and the first after, so the clash has a place. */
function Context({ part, first, last }: { part: Extract<Clash, { kind: 'text' }>; first: boolean; last: boolean }) {
  const lines = part.text.split('\n')
  const keep = 3
  if (lines.length <= keep * 2 + 1) return <pre className="clash-context">{part.text}</pre>
  const head = first ? [] : lines.slice(0, keep)
  const tail = last ? [] : lines.slice(-keep)
  return (
    <>
      {!first && <pre className="clash-context">{head.join('\n')}</pre>}
      <p className="clash-skip">⋯ {lines.length - head.length - tail.length} unchanged lines ⋯</p>
      {!last && <pre className="clash-context">{tail.join('\n')}</pre>}
    </>
  )
}
