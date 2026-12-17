// Decision trees: a ```decision-tree block in a page or note holds steps
// written in YAML. A step is a decision (it has options) or an outcome; any
// step can list its consequences, the changes it needs and the bugs to expect.
// Readers walk it by clicking options, or see it whole as a map.
import { parse } from 'yaml'

export const treeLang = 'decision-tree'

/** Something a step points at: a page, code in a repository, a web link, or plain text. */
export interface TreeRef {
  kind: 'page' | 'code' | 'link' | 'text'
  text: string
  /** The page path, repo:path, or URL. */
  target?: string
  note?: string
  status?: string
  severity?: string
  /** How hard the fix or change is. */
  difficulty?: Level
  /** How much code it touches. For a bug without one, its severity. */
  impact?: Level
}

export type Level = 'high' | 'medium' | 'low'
export const levels: Level[] = ['high', 'medium', 'low']

/** high, medium or low, from the words people use for them; undefined for anything else. */
export function levelOf(value: unknown): Level | undefined {
  const v = str(value).toLowerCase()
  if (['high', 'h', 'hard', 'large', 'big', 'major', 'critical', 'blocker', '3'].includes(v)) return 'high'
  if (['medium', 'med', 'm', 'moderate', 'normal', '2'].includes(v)) return 'medium'
  if (['low', 'l', 'easy', 'small', 'minor', 'trivial', '1'].includes(v)) return 'low'
  return undefined
}

export interface TreeOption {
  label: string
  to: string
  note?: string
}

export interface TreeStep {
  id: string
  title: string
  /** Markdown. */
  text?: string
  consequences: string[]
  changes: TreeRef[]
  bugs: TreeRef[]
  options: TreeOption[]
}

export interface DecisionTree {
  title?: string
  start: string
  steps: Map<string, TreeStep>
  /** Things wrong in the block that the reader should know about; the rest still works. */
  problems: string[]
}

const str = (v: unknown) => (typeof v === 'string' ? v.trim() : typeof v === 'number' || typeof v === 'boolean' ? String(v) : '')
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : v === undefined || v === null || v === '' ? [] : [v])
const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)

const urlPattern = /^(https?:\/\/|mailto:)/i
// repo:path or repo:folder/ or repo:glob; a repo may be owner/name. Not a URL, no spaces.
const codePattern = /^[\w.-]+(\/[\w.-]+)?:[^\s/][^\s]*$/
const pagePattern = /^(\.{0,2}\/|[^\s:]+\.(md|markdown|mdx|html|jsx|tsx|pdf|yaml|yml|json|d2|dot|puml|excalidraw|docx|xlsx|pptx)(#\S*)?$)/i

/** What a target string is. */
export function refKind(target: string): TreeRef['kind'] {
  if (urlPattern.test(target)) return 'link'
  if (pagePattern.test(target)) return 'page'
  if (codePattern.test(target)) return 'code'
  return 'text'
}

function readRef(v: unknown): TreeRef | null {
  if (typeof v === 'string' || typeof v === 'number') {
    const s = String(v).trim()
    if (!s) return null
    const kind = refKind(s)
    return kind === 'text' ? { kind, text: s } : { kind, text: s, target: s }
  }
  if (!isObject(v)) return null
  const target = str(v.link) || str(v.url) || str(v.page) || str(v.code) || str(v.path)
  const text = str(v.title) || str(v.text) || str(v.name) || target
  if (!text) return null
  const kind = str(v.code) ? 'code' : str(v.page) ? 'page' : target ? refKind(target) : 'text'
  const ref: TreeRef = { kind, text }
  if (target && kind !== 'text') ref.target = target
  for (const key of ['note', 'status', 'severity'] as const) {
    const value = str(v[key])
    if (value) ref[key] = value
  }
  const difficulty = levelOf(v.difficulty ?? v.effort)
  if (difficulty) ref.difficulty = difficulty
  const impact = levelOf(v.impact)
  if (impact) ref.impact = impact
  // A ticket number such as PROJ-123 is not a link, but it is worth showing.
  if (target && kind === 'text' && target !== text) ref.note = ref.note ? `${target} · ${ref.note}` : target
  return ref
}

function readOption(v: unknown, from: string, problems: string[]): TreeOption | null {
  if (!isObject(v)) {
    problems.push(`An option in “${from}” is not written as “label:” and “to:”.`)
    return null
  }
  const label = str(v.label) || str(v.choice) || str(v.title)
  const to = str(v.to) || str(v.next) || str(v.goto)
  if (!label || !to) {
    problems.push(`An option in “${from}” needs both a label and a “to:” step.`)
    return null
  }
  const option: TreeOption = { label, to }
  const note = str(v.note)
  if (note) option.note = note
  return option
}

/** Reads a decision tree's block. Returns a message instead when it cannot be read at all. */
export function parseTree(source: string): DecisionTree | { error: string } {
  let data: unknown
  try {
    data = parse(source)
  } catch (e) {
    return { error: `The YAML could not be read: ${(e as Error).message.split('\n')[0]}` }
  }
  if (!isObject(data)) return { error: 'A decision tree needs “steps:”, each with a title and options.' }
  const raw = data.steps ?? data.nodes
  const entries: [string, unknown][] = isObject(raw)
    ? Object.entries(raw)
    : Array.isArray(raw)
      ? raw.map((s, i) => [isObject(s) ? str(s.id) || `step-${i + 1}` : `step-${i + 1}`, s])
      : []
  if (!entries.length) return { error: 'A decision tree needs “steps:”, each with a title and options.' }

  const problems: string[] = []
  const steps = new Map<string, TreeStep>()
  for (const [id, value] of entries) {
    if (steps.has(id)) {
      problems.push(`Two steps are called “${id}”; the second is ignored.`)
      continue
    }
    const s = isObject(value) ? value : { title: value }
    const title = str(s.title) || str(s.question) || str(s.outcome) || str(s.decision) || id
    steps.set(id, {
      id,
      title,
      text: str(s.text) || str(s.description) || undefined,
      consequences: list(s.consequences ?? s.consequence).map(str).filter(Boolean),
      changes: list(s.changes ?? s.change).map(readRef).filter((r): r is TreeRef => !!r),
      // A bug's severity stands for its impact when it has none.
      bugs: list(s.bugs ?? s.bug ?? s.risks)
        .map(readRef)
        .filter((r): r is TreeRef => !!r)
        .map(r => (r.impact || !levelOf(r.severity) ? r : { ...r, impact: levelOf(r.severity) })),
      options: list(s.options ?? s.choices).map(o => readOption(o, title, problems)).filter((o): o is TreeOption => !!o),
    })
  }
  for (const step of steps.values()) {
    for (const o of step.options) if (!steps.has(o.to)) problems.push(`“${step.title}” → “${o.label}” leads to a step “${o.to}” that does not exist.`)
  }
  let start = str(data.start)
  if (start && !steps.has(start)) {
    problems.push(`The start step “${start}” does not exist; starting at the first step.`)
    start = ''
  }
  return { title: str(data.title) || undefined, start: start || entries[0][0], steps, problems }
}

/** The shortest list of steps from the start to a step, or null if it cannot be reached. */
export function pathTo(tree: DecisionTree, id: string): string[] | null {
  const from = new Map<string, string | null>([[tree.start, null]])
  const queue = [tree.start]
  while (queue.length) {
    const at = queue.shift()!
    if (at === id) {
      const path = [at]
      for (let p = from.get(at); p; p = from.get(p)) path.unshift(p)
      return path
    }
    for (const o of tree.steps.get(at)?.options ?? []) {
      if (tree.steps.has(o.to) && !from.has(o.to)) {
        from.set(o.to, at)
        queue.push(o.to)
      }
    }
  }
  return null
}

/** Steps that no option leads to, other than the start. */
export function unreachable(tree: DecisionTree): string[] {
  return [...tree.steps.keys()].filter(id => pathTo(tree, id) === null)
}

/** The option taken at each step of a path, by its label. */
export function choicesAlong(tree: DecisionTree, path: string[]): string[] {
  return path.slice(1).map((id, i) => tree.steps.get(path[i])?.options.find(o => o.to === id)?.label ?? '')
}

/** A starting point for the editor's insert menu. */
export const treeTemplate = `title: Where should we keep sessions?
start: store
steps:
  store:
    title: Where do sessions live?
    text: We need sessions that survive a deploy.
    options:
      - label: Redis
        to: redis
      - label: Postgres
        to: postgres
  redis:
    title: Use Redis
    consequences:
      - One more service to run and monitor
    changes:
      - code: api:internal/session/**
        difficulty: medium
        impact: high
      - title: Add REDIS_URL to the deployment
        difficulty: low
        impact: low
    bugs:
      - title: Sessions lost when Redis restarts without persistence
        severity: high
        difficulty: medium
    options:
      - label: Turn on persistence
        to: redis-aof
  redis-aof:
    title: Redis with append-only file
    consequences:
      - Slower writes, sessions survive restarts
  postgres:
    title: Use Postgres
    consequences:
      - No new service; more load on the database
    changes:
      - code: api:internal/session/**
        difficulty: medium
        impact: high
      - title: Add a job that deletes expired sessions
        difficulty: low
        impact: medium
`

/** Where a tree is, so whoever reads a copied path (often an AI agent) can open it. */
export interface TreePlace {
  url: string
  workspace?: string
  /** A page's path in the workspace. */
  page?: string
  /** A Scratchpad note's id. */
  note?: string
  /** A page path for an entry written relative to the page. */
  resolve?(target: string): string | null
}

const md = (text: string) => text.replace(/([\\`*_[\]])/g, '\\$1')

function refLine(r: TreeRef, place: TreePlace): string {
  const extra = [
    r.difficulty && `difficulty ${r.difficulty}`,
    r.impact && r.impact !== levelOf(r.severity) && `impact ${r.impact}`,
    r.severity && `severity ${r.severity}`,
    r.status && `status ${r.status}`,
    r.note,
  ]
    .filter(Boolean)
    .join(', ')
  let line: string
  if (r.kind === 'code') line = `${r.text !== r.target ? `${md(r.text)}: ` : ''}\`${r.target}\` (code)`
  else if (r.kind === 'page') {
    const path = place.resolve?.(r.target!) ?? r.target!
    line = `${r.text !== r.target ? `${md(r.text)}: ` : ''}page \`${path}\``
  } else if (r.kind === 'link') line = `${md(r.text)}${r.text !== r.target ? ` (${r.target})` : ''}`
  else line = md(r.text)
  return extra ? `${line} — ${extra}` : line
}

export interface Fix {
  kind: 'change' | 'bug'
  ref: TreeRef
  /** The titles of the steps that list it. */
  steps: string[]
}

export type LevelCounts = Record<Level | 'unrated', number>

/** What a path needs fixed or changed, each once, counted by difficulty and by impact. */
export function pathFixes(tree: DecisionTree, path: string[]) {
  const fixes = new Map<string, Fix>()
  for (const step of path.map(id => tree.steps.get(id)).filter((s): s is TreeStep => !!s)) {
    for (const [kind, refs] of [['change', step.changes], ['bug', step.bugs]] as const) {
      for (const ref of refs) {
        const key = `${kind}\n${ref.kind}\n${ref.text}\n${ref.target ?? ''}`
        const seen = fixes.get(key)
        if (seen) {
          if (!seen.steps.includes(step.title)) seen.steps.push(step.title)
          // Rated in one step and not another: keep the rating.
          seen.ref = { ...ref, ...seen.ref, difficulty: seen.ref.difficulty ?? ref.difficulty, impact: seen.ref.impact ?? ref.impact }
        } else fixes.set(key, { kind, ref, steps: [step.title] })
      }
    }
  }
  const items = [...fixes.values()]
  const count = (pick: (f: Fix) => Level | undefined): LevelCounts => {
    const c: LevelCounts = { high: 0, medium: 0, low: 0, unrated: 0 }
    for (const f of items) c[pick(f) ?? 'unrated']++
    return c
  }
  return {
    items,
    changes: items.filter(f => f.kind === 'change').length,
    bugs: items.filter(f => f.kind === 'bug').length,
    difficulty: count(f => f.ref.difficulty),
    impact: count(f => f.ref.impact),
  }
}

const countsLine = (c: LevelCounts) =>
  [...levels.filter(l => c[l]).map(l => `${c[l]} ${l}`), c.unrated ? `${c.unrated} not rated` : ''].filter(Boolean).join(', ') || 'none'

/** The path taken through a tree, as Markdown to paste into a chat with an agent or a ticket. */
export function pathToMarkdown(tree: DecisionTree, path: string[], place: TreePlace): string {
  const steps = path.map(id => tree.steps.get(id)!).filter(Boolean)
  const choices = choicesAlong(tree, path)
  const current = steps[steps.length - 1]
  const out: string[] = [`# Decision path: ${md(tree.title ?? steps[0]?.title ?? 'Decision tree')}`, '']

  const where = place.page
    ? `the SeeAlso page \`${place.page}\`${place.workspace ? ` in the workspace \`${place.workspace}\`` : ''}`
    : place.note
      ? `the SeeAlso Scratchpad note \`${place.note}\`${place.workspace ? ` in the workspace \`${place.workspace}\`` : ''}`
      : 'a SeeAlso page'
  out.push(`From a decision tree in ${where}: ${place.url}`, '')

  out.push('## Path taken', '')
  steps.forEach((s, i) => {
    if (i < choices.length) out.push(`${i + 1}. ${md(s.title)} → chose **${md(choices[i])}**`)
    else if (s.options.length) out.push(`${i + 1}. ${md(s.title)} (here now; still to choose: ${s.options.map(o => md(o.label)).join(', ')})`)
    else out.push(`${i + 1}. ${md(s.title)} (outcome)`)
  })

  const skipped = steps.slice(0, choices.length).flatMap((s, i) => {
    const others = s.options.filter(o => o.label !== choices[i])
    return others.length ? [`- At “${md(s.title)}”: ${others.map(o => md(o.label)).join(', ')}`] : []
  })
  if (skipped.length) out.push('', '## Options not taken', '', ...skipped)

  if (current?.text) out.push('', `## ${md(current.title)}`, '', current.text.trim())

  const section = (title: string, lines: string[]) => lines.length && out.push('', `## ${title}`, '', ...lines)
  // The same entry listed by several steps is one line, naming each step.
  const lines = (pick: (s: TreeStep) => string[]) => {
    const seen = new Map<string, string[]>()
    for (const s of steps) for (const line of pick(s)) seen.set(line, [...(seen.get(line) ?? []), md(s.title)])
    return [...seen].map(([line, from]) => `- ${line}${steps.length > 1 ? ` _(${[...new Set(from)].join('; ')})_` : ''}`)
  }
  const fixes = pathFixes(tree, path)
  if (fixes.items.length) {
    section('To fix along this path', [
      `${fixes.items.length} ${fixes.items.length === 1 ? 'item' : 'items'} (${fixes.changes} ${fixes.changes === 1 ? 'change' : 'changes'}, ${fixes.bugs} ${fixes.bugs === 1 ? 'bug' : 'bugs'})`,
      `- Difficulty: ${countsLine(fixes.difficulty)}`,
      `- Impact on the code: ${countsLine(fixes.impact)}`,
    ])
  }
  section('Consequences along this path', lines(s => s.consequences.map(md)))
  section('Changes needed along this path', lines(s => s.changes.map(r => refLine(r, place))))
  section('Bugs to expect along this path', lines(s => s.bugs.map(r => refLine(r, place))))
  return out.join('\n') + '\n'
}
