// A decision tree shown in a page: walk it one choice at a time, with what
// each step brings (consequences, changes, bugs) and a summary of the whole
// path, or see every step at once on the map.
import { lazy, Suspense, useMemo, useState, type MouseEvent, type ReactNode } from 'react'
import { ArrowLeft, Bug, ChevronRight, ClipboardCopy, Code2, ExternalLink, FileText, Flag, GitBranch, ListTree, RotateCcw, TriangleAlert, Waypoints, Wrench } from 'lucide-react'
import { navigate } from '../router'
import { choicesAlong, levelOf, levels, parseTree, pathFixes, pathTo, pathToMarkdown, unreachable, type DecisionTree, type LevelCounts, type TreePlace, type TreeRef, type TreeStep } from '../markdown/decisiontree'
import { notify } from './ui'

// React Flow is large: only fetched when someone opens the Flow view.
const DecisionFlow = lazy(() => import('./decisionflow'))

export interface TreeLink {
  href: string
  internal: boolean
  broken?: boolean
}

interface Props {
  source: string
  /** Markdown to safe HTML with the page's links wired up. */
  markdown(text: string): string
  /** Where a page path or URL goes, or null if it cannot be linked. */
  link(target: string): TreeLink | null
  /** Where the tree is, for a copied path. */
  place(): TreePlace
}

export function DecisionTreeView({ source, markdown, link, place }: Props) {
  const parsed = useMemo(() => parseTree(source), [source])
  if ('error' in parsed) {
    return (
      <div className="dtree dtree-broken">
        <p className="dtree-problem">
          <TriangleAlert size={15} /> This decision tree cannot be shown. {parsed.error}
        </p>
        <pre>
          <code>{source}</code>
        </pre>
      </div>
    )
  }
  return <Tree tree={parsed} markdown={markdown} link={link} place={place} />
}

function Tree({ tree, markdown, link, place }: { tree: DecisionTree } & Omit<Props, 'source'>) {
  const [path, setPath] = useState<string[]>([tree.start])
  const [view, setView] = useState<'walk' | 'flow' | 'map'>('walk')
  const step = tree.steps.get(path[path.length - 1])!
  const choices = choicesAlong(tree, path)

  // The path as Markdown, to paste into a chat with an agent (or a ticket) for a closer look.
  const copy = () =>
    navigator.clipboard.writeText(pathToMarkdown(tree, path, place())).then(
      () => notify('Copied the path. Paste it to an agent or a ticket.'),
      () => notify('Copying is not allowed in this browser.', 'error'),
    )
  const open = (id: string, then: 'walk' | 'flow' = 'walk') => {
    setPath(pathTo(tree, id) ?? [id])
    setView(then)
  }
  const click = (e: MouseEvent) => {
    // Links to pages move within the app; the page around this tree must not handle the click again.
    const a = (e.target as HTMLElement).closest('a')
    if (!a) return
    e.stopPropagation()
    if (a.dataset.internal !== undefined && e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
      e.preventDefault()
      navigate(a.getAttribute('href')!)
    }
  }

  return (
    <div className="dtree" onClick={click}>
      <div className="dtree-head">
        <GitBranch size={16} aria-hidden />
        <span className="dtree-title">{tree.title ?? 'Decision tree'}</span>
        <div className="dtree-tabs" role="tablist">
          <button role="tab" aria-selected={view === 'walk'} className={view === 'walk' ? 'active' : ''} onClick={() => setView('walk')}>
            Walk through
          </button>
          <button role="tab" aria-selected={view === 'flow'} className={view === 'flow' ? 'active' : ''} onClick={() => setView('flow')}>
            <Waypoints size={14} aria-hidden /> Flow
          </button>
          <button role="tab" aria-selected={view === 'map'} className={view === 'map' ? 'active' : ''} onClick={() => setView('map')}>
            <ListTree size={14} aria-hidden /> Map
          </button>
        </div>
      </div>

      {view === 'walk' ? (
        <div className="dtree-walk">
          {path.length > 1 && (
            <nav className="dtree-trail" aria-label="Choices so far">
              {path.slice(0, -1).map((id, i) => (
                <span key={i}>
                  <button className="link-button" onClick={() => setPath(path.slice(0, i + 1))}>
                    {tree.steps.get(id)!.title}
                  </button>
                  <ChevronRight size={13} aria-hidden />
                  <span className="dtree-choice">{choices[i]}</span>
                  <ChevronRight size={13} aria-hidden />
                </span>
              ))}
            </nav>
          )}
          <StepCard step={step} markdown={markdown} link={link} />
          <Options tree={tree} step={step} choose={id => setPath([...path, id])} />
          {path.length > 1 && (
            <div className="dtree-actions">
              <button className="button" onClick={() => setPath(path.slice(0, -1))}>
                <ArrowLeft size={14} aria-hidden /> Back
              </button>
              <button className="button" onClick={() => setPath([tree.start])}>
                <RotateCcw size={14} aria-hidden /> Start again
              </button>
            </div>
          )}
          {path.length > 1 && <PathSummary tree={tree} path={path} link={link} copy={copy} />}
        </div>
      ) : view === 'flow' ? (
        <div className="dtree-flow">
          <Suspense fallback={<div className="dflow dflow-loading">Loading the flow…</div>}>
            <DecisionFlow tree={tree} path={path} onOpen={id => open(id, 'flow')} onCopy={copy}>
              <StepCard step={step} markdown={markdown} link={link} />
              <Options tree={tree} step={step} choose={id => setPath([...path, id])} />
              {path.length > 1 && <PathSummary tree={tree} path={path} link={link} copy={copy} />}
            </DecisionFlow>
          </Suspense>
          <p className="dtree-hint">Click a step to see it here. The highlighted path is the one taken so far.</p>
          <StepCard step={step} markdown={markdown} link={link} />
          <Options tree={tree} step={step} choose={id => setPath([...path, id])} />
          {path.length > 1 && (
            <div className="dtree-actions">
              <button className="button" onClick={() => setView('walk')}>
                Walk through from here
              </button>
              <button className="button" onClick={() => setPath([tree.start])}>
                <RotateCcw size={14} aria-hidden /> Start again
              </button>
            </div>
          )}
        </div>
      ) : (
        <TreeMap tree={tree} open={open} current={step.id} />
      )}

      {tree.problems.length > 0 && (
        <details className="dtree-problems">
          <summary>
            <TriangleAlert size={14} aria-hidden /> {tree.problems.length === 1 ? 'One problem' : `${tree.problems.length} problems`} in this tree
          </summary>
          <ul>
            {tree.problems.map((p, i) => (
              <li key={i}>{p}</li>
            ))}
          </ul>
        </details>
      )}
    </div>
  )
}

function Options({ tree, step, choose }: { tree: DecisionTree; step: TreeStep; choose(id: string): void }) {
  if (!step.options.length) {
    return (
      <p className="dtree-end">
        <Flag size={14} aria-hidden /> End of this path.
      </p>
    )
  }
  return (
    <div className="dtree-options" role="group" aria-label="Choose">
      {step.options.map((o, i) => {
        const missing = !tree.steps.has(o.to)
        return (
          <button key={i} className="dtree-option" disabled={missing} onClick={() => choose(o.to)} title={missing ? `There is no step “${o.to}”` : undefined}>
            <span>
              <strong>{o.label}</strong>
              {o.note && <span className="dtree-option-note">{o.note}</span>}
            </span>
            <ChevronRight size={16} aria-hidden />
          </button>
        )
      })}
    </div>
  )
}

function StepCard({ step, markdown, link }: { step: TreeStep } & Pick<Props, 'markdown' | 'link'>) {
  const decision = step.options.length > 0
  return (
    <section className="dtree-step" aria-label={step.title}>
      <span className={`dtree-kind ${decision ? 'decision' : 'outcome'}`}>{decision ? 'Decision' : 'Outcome'}</span>
      <h4>{step.title}</h4>
      {step.text && <div className="dtree-text" dangerouslySetInnerHTML={{ __html: markdown(step.text) }} />}
      {step.consequences.length > 0 && (
        <Group icon={<ChevronRight size={14} />} title="Consequences">
          {step.consequences.map((c, i) => (
            <li key={i}>{c}</li>
          ))}
        </Group>
      )}
      {step.changes.length > 0 && (
        <Group icon={<Wrench size={14} />} title="Changes needed">
          {step.changes.map((r, i) => (
            <li key={i}>
              <Ref r={r} link={link} />
            </li>
          ))}
        </Group>
      )}
      {step.bugs.length > 0 && (
        <Group icon={<Bug size={14} />} title="Bugs to expect" className="dtree-bugs">
          {step.bugs.map((r, i) => (
            <li key={i}>
              <Ref r={r} link={link} />
            </li>
          ))}
        </Group>
      )}
    </section>
  )
}

function Group({ icon, title, className, children }: { icon: ReactNode; title: string; className?: string; children: ReactNode }) {
  return (
    <div className={`dtree-group ${className ?? ''}`}>
      <h5>
        {icon} {title}
      </h5>
      <ul>{children}</ul>
    </div>
  )
}

function Ref({ r, link }: { r: TreeRef; link: Props['link'] }) {
  const to = r.target && (r.kind === 'page' || r.kind === 'link') ? link(r.target) : null
  const label =
    r.kind === 'code' ? (
      <>
        <Code2 size={13} aria-hidden /> {r.text !== r.target && <span>{r.text} </span>}
        <code>{r.target}</code>
      </>
    ) : (
      <>
        {r.kind === 'page' && <FileText size={13} aria-hidden />}
        {r.text}
        {r.kind === 'link' && <ExternalLink size={12} aria-hidden />}
      </>
    )
  return (
    <span className="dtree-ref">
      {to ? (
        <a href={to.href} data-internal={to.internal ? '' : undefined} className={to.broken ? 'broken-link' : undefined} {...(to.internal ? {} : { target: '_blank', rel: 'noopener noreferrer' })}>
          {label}
        </a>
      ) : (
        <span>{label}</span>
      )}
      {r.difficulty && (
        <span className={`dtree-tag level-${r.difficulty}`} title={`Difficulty: ${r.difficulty}`}>
          difficulty {r.difficulty}
        </span>
      )}
      {r.impact && r.impact !== levelOf(r.severity) && (
        <span className={`dtree-tag level-${r.impact}`} title={`Impact on the code: ${r.impact}`}>
          impact {r.impact}
        </span>
      )}
      {r.severity && <span className={`dtree-tag sev-${r.severity.toLowerCase()}`}>severity {r.severity}</span>}
      {r.status && <span className={`dtree-tag status-${r.status.toLowerCase().replace(/\s+/g, '-')}`}>{r.status}</span>}
      {r.note && <span className="dtree-ref-note">{r.note}</span>}
    </span>
  )
}

/** Everything the chosen path brings, gathered from its steps. */
function CopyButton({ copy }: { copy(): void }) {
  return (
    <button className="button" onClick={copy} title="Copy the choices made, the options not taken, and the consequences, changes and bugs along the way, as Markdown">
      <ClipboardCopy size={14} aria-hidden /> Copy path
    </button>
  )
}

const levelNames = { high: 'High', medium: 'Medium', low: 'Low', unrated: 'Not rated' }

/** How many changes and bugs the path needs, by how hard they are and how much code they touch. */
function FixSummary({ tree, path }: { tree: DecisionTree; path: string[] }) {
  const fixes = pathFixes(tree, path)
  const total = fixes.items.length
  if (!total) return null
  const row = (name: string, hint: string, counts: LevelCounts) => (
    <div className="dtree-fix-row" role="group" aria-label={name}>
      <span className="dtree-fix-name" title={hint}>
        {name}
      </span>
      <div className="dtree-fix-bar" aria-hidden>
        {[...levels, 'unrated' as const].map(l => counts[l] > 0 && <span key={l} className={`level-${l}`} style={{ flexGrow: counts[l] }} />)}
      </div>
      <div className="dtree-fix-counts">
        {[...levels, 'unrated' as const].map(
          l =>
            (l !== 'unrated' || counts[l] > 0) && (
              <span key={l} className={`dtree-fix-count level-${l}${counts[l] ? '' : ' none'}`} title={`${counts[l]} rated ${levelNames[l].toLowerCase()}`}>
                <strong>{counts[l]}</strong> {levelNames[l]}
              </span>
            ),
        )}
      </div>
    </div>
  )
  return (
    <div className="dtree-fixes" aria-label="To fix along this path">
      <p className="dtree-fix-total">
        <strong>
          {total} to fix
        </strong>{' '}
        <span>
          {fixes.changes} {fixes.changes === 1 ? 'change' : 'changes'} · {fixes.bugs} {fixes.bugs === 1 ? 'bug' : 'bugs'}
        </span>
      </p>
      {row('Difficulty', 'How hard each change or fix is', fixes.difficulty)}
      {row('Impact', 'How much of the code each one touches (a bug without an impact uses its severity)', fixes.impact)}
    </div>
  )
}

function PathSummary({ tree, path, link, copy }: { tree: DecisionTree; path: string[]; link: Props['link']; copy(): void }) {
  const steps = path.map(id => tree.steps.get(id)!)
  // Each change and bug once, naming every step that lists it (as the counts and a copied path do).
  const fixes = pathFixes(tree, path).items
  const changes = fixes.filter(f => f.kind === 'change').map(f => ({ r: f.ref, from: f.steps.join('; ') }))
  const bugs = fixes.filter(f => f.kind === 'bug').map(f => ({ r: f.ref, from: f.steps.join('; ') }))
  const seen = new Map<string, string[]>()
  for (const s of steps) for (const c of s.consequences) seen.set(c, [...new Set([...(seen.get(c) ?? []), s.title])])
  const consequences = [...seen].map(([c, from]) => ({ c, from: from.join('; ') }))
  const from = (title: string) => <span className="dtree-from">{title}</span>
  return (
    <section className="dtree-summary" aria-label="Along this path">
      <div className="dtree-summary-head">
        <h5>Along this path</h5>
        <CopyButton copy={copy} />
      </div>
      <FixSummary tree={tree} path={path} />
      <p className="dtree-counts">
        {consequences.length} {consequences.length === 1 ? 'consequence' : 'consequences'} · {changes.length} {changes.length === 1 ? 'change' : 'changes'} · {bugs.length}{' '}
        {bugs.length === 1 ? 'bug' : 'bugs'}
      </p>
      {consequences.length > 0 && (
        <Group icon={<ChevronRight size={14} />} title="Consequences">
          {consequences.map(({ c, from: f }, i) => (
            <li key={i}>
              {c} {from(f)}
            </li>
          ))}
        </Group>
      )}
      {changes.length > 0 && (
        <Group icon={<Wrench size={14} />} title="Changes needed">
          {changes.map(({ r, from: f }, i) => (
            <li key={i}>
              <Ref r={r} link={link} /> {from(f)}
            </li>
          ))}
        </Group>
      )}
      {bugs.length > 0 && (
        <Group icon={<Bug size={14} />} title="Bugs to expect" className="dtree-bugs">
          {bugs.map(({ r, from: f }, i) => (
            <li key={i}>
              <Ref r={r} link={link} /> {from(f)}
            </li>
          ))}
        </Group>
      )}
    </section>
  )
}

/** Every step reachable from the start, as an outline; a step reached twice is shown once. */
function TreeMap({ tree, open, current }: { tree: DecisionTree; open(id: string): void; current: string }) {
  const shown = new Set<string>()
  const node = (id: string, via?: string): ReactNode => {
    const step = tree.steps.get(id)
    const edge = via && <span className="dtree-edge">{via}</span>
    if (!step) {
      return (
        <li key={`${via}-${id}`}>
          {edge}
          <span className="dtree-missing">missing step “{id}”</span>
        </li>
      )
    }
    const again = shown.has(id)
    shown.add(id)
    return (
      <li key={`${via ?? ''}-${id}`}>
        {edge}
        <button className={`dtree-node ${step.options.length ? 'decision' : 'outcome'} ${id === current ? 'current' : ''}`} onClick={() => open(id)}>
          {step.title}
          {!again && step.changes.length > 0 && (
            <span className="dtree-count" title="Changes needed">
              <Wrench size={11} aria-hidden /> {step.changes.length}
            </span>
          )}
          {!again && step.bugs.length > 0 && (
            <span className="dtree-count bugs" title="Bugs to expect">
              <Bug size={11} aria-hidden /> {step.bugs.length}
            </span>
          )}
        </button>
        {again ? <span className="dtree-again"> (shown above)</span> : step.options.length > 0 && <ul>{step.options.map(o => node(o.to, o.label))}</ul>}
      </li>
    )
  }
  const loose = unreachable(tree)
  return (
    <div className="dtree-map">
      <ul className="dtree-outline">{node(tree.start)}</ul>
      {loose.length > 0 && (
        <>
          <p className="dtree-loose">Not reached by any option:</p>
          <ul className="dtree-outline">{loose.map(id => node(id))}</ul>
        </>
      )}
    </div>
  )
}
