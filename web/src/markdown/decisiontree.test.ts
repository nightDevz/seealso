import { describe, expect, it } from 'vitest'
import { choicesAlong, parseTree, pathTo, refKind, treeTemplate, unreachable, type DecisionTree } from './decisiontree'

const tree = (source: string) => {
  const t = parseTree(source)
  if ('error' in t) throw new Error(t.error)
  return t as DecisionTree
}

describe('decision trees', () => {
  it('reads the template', () => {
    const t = tree(treeTemplate)
    expect(t.title).toBe('Where should we keep sessions?')
    expect(t.start).toBe('store')
    expect(t.problems).toEqual([])
    const redis = t.steps.get('redis')!
    expect(redis.changes).toEqual([
      { kind: 'code', text: 'api:internal/session/**', target: 'api:internal/session/**', difficulty: 'medium', impact: 'high' },
      { kind: 'text', text: 'Add REDIS_URL to the deployment', difficulty: 'low', impact: 'low' },
    ])
    expect(redis.bugs[0]).toMatchObject({ kind: 'text', severity: 'high', difficulty: 'medium', impact: 'high' })
    expect(pathTo(t, 'redis-aof')).toEqual(['store', 'redis', 'redis-aof'])
    expect(choicesAlong(t, ['store', 'redis', 'redis-aof'])).toEqual(['Redis', 'Turn on persistence'])
  })

  it('tells what a target is', () => {
    expect(refKind('https://github.com/acme/api/issues/4')).toBe('link')
    expect(refKind('../ops/redis.md')).toBe('page')
    expect(refKind('guides/setup.md#install')).toBe('page')
    expect(refKind('./notes')).toBe('page')
    expect(refKind('acme/billing-api:src/**')).toBe('code')
    expect(refKind('api:internal/session/')).toBe('code')
    expect(refKind('Note: check this')).toBe('text')
    expect(refKind('javascript:alert(1)')).toBe('code')
    expect(refKind('PROJ-123')).toBe('text')
  })

  it('keeps ticket numbers and links on bugs', () => {
    const t = tree(`steps:
  a:
    title: A
    bugs:
      - title: Login fails
        link: PROJ-7
        status: open
      - title: Timeout
        link: https://jira.example.com/browse/PROJ-8
      - page: ../bugs/timeouts.md
`)
    expect(t.steps.get('a')!.bugs).toEqual([
      { kind: 'text', text: 'Login fails', note: 'PROJ-7', status: 'open' },
      { kind: 'link', text: 'Timeout', target: 'https://jira.example.com/browse/PROJ-8' },
      { kind: 'page', text: '../bugs/timeouts.md', target: '../bugs/timeouts.md' },
    ])
  })

  it('accepts steps as a list and reports problems without failing', () => {
    const t = tree(`start: nowhere
steps:
  - id: q
    question: Ship now?
    options:
      - label: Yes
        to: done
      - label: No
      - label: Later
        to: q
  - id: done
    outcome: Shipped
  - id: lost
    title: Never reached
`)
    expect(t.start).toBe('q')
    expect(t.steps.get('q')!.title).toBe('Ship now?')
    expect(t.steps.get('q')!.options.map(o => o.label)).toEqual(['Yes', 'Later'])
    expect(t.problems).toHaveLength(2)
    expect(unreachable(t)).toEqual(['lost'])
  })

  it('refuses what is not a tree', () => {
    expect(parseTree('title: [unclosed')).toHaveProperty('error')
    expect(parseTree('- a list')).toHaveProperty('error')
    expect(parseTree('title: No steps')).toHaveProperty('error')
  })
})

describe('copying a path', () => {
  it('writes the path, what was not chosen, and everything along it', async () => {
    const { pathToMarkdown } = await import('./decisiontree')
    const t = tree(treeTemplate)
    const text = pathToMarkdown(t, ['store', 'redis'], {
      url: 'https://docs.example.com/w/eng/doc/decisions/sessions.md',
      workspace: 'eng',
      page: 'decisions/sessions.md',
      resolve: p => (p === '../ops/redis.md' ? 'ops/redis.md' : null),
    })
    expect(text).toContain('# Decision path: Where should we keep sessions?')
    expect(text).toContain('the SeeAlso page `decisions/sessions.md` in the workspace `eng`: https://docs.example.com/w/eng/doc/decisions/sessions.md')
    expect(text).toContain('1. Where do sessions live? → chose **Redis**')
    expect(text).toContain('2. Use Redis (here now; still to choose: Turn on persistence)')
    expect(text).toContain('- At “Where do sessions live?”: Postgres')
    expect(text).toContain('- `api:internal/session/**` (code) — difficulty medium, impact high _(Use Redis)_')
    expect(text).toContain('- Sessions lost when Redis restarts without persistence — difficulty medium, severity high _(Use Redis)_')
    expect(text).toContain('- One more service to run and monitor _(Use Redis)_')
  })

  it('names a Scratchpad note and resolves pages', async () => {
    const { pathToMarkdown } = await import('./decisiontree')
    const t = tree(`steps:
  a:
    title: A
    options: [{ label: Go, to: b }]
  b:
    title: B
    changes:
      - title: Runbook
        page: ../ops/redis.md
    bugs:
      - { title: Breaks, link: PROJ-9, status: open }
      - { title: Slow, link: 'https://x.test/1' }
`)
    const text = pathToMarkdown(t, ['a', 'b'], { url: 'u', workspace: 'w', note: 'n1', resolve: () => 'ops/redis.md' })
    expect(text).toContain('Scratchpad note `n1` in the workspace `w`: u')
    expect(text).toContain('2. B (outcome)')
    expect(text).toContain('- Runbook: page `ops/redis.md` _(B)_')
    expect(text).toContain('- Breaks — status open, PROJ-9 _(B)_')
    expect(text).toContain('- Slow (https://x.test/1) _(B)_')
    expect(text).not.toContain('Options not taken')
    const twice = pathToMarkdown(tree(`steps:
  a: { title: A, changes: [api:x.go], options: [{ label: Go, to: b }] }
  b: { title: B, changes: [api:x.go, api:y.go] }
`), ['a', 'b'], { url: 'u' })
    expect(twice).toContain('- `api:x.go` (code) _(A; B)_')
    expect(twice.match(/api:x\.go/g)).toHaveLength(1)
  })
})

describe('what a path needs fixed', () => {
  it('counts each change and bug once, by difficulty and impact', async () => {
    const { pathFixes, levelOf } = await import('./decisiontree')
    const t = tree(`steps:
  a:
    title: A
    changes:
      - { code: 'api:x.go', difficulty: hard, impact: high }
      - Plain change
    bugs:
      - { title: Crash, severity: critical }
      - { title: Typo, severity: low, impact: medium, effort: easy }
    options: [{ label: Go, to: b }]
  b:
    title: B
    changes:
      - api:x.go
      - { title: Docs, difficulty: small, impact: low }
    bugs:
      - { title: Odd, severity: whatever }
`)
    const f = pathFixes(t, ['a', 'b'])
    expect(f.items).toHaveLength(6)
    expect(f.changes).toBe(3)
    expect(f.bugs).toBe(3)
    expect(f.items[0]).toMatchObject({ steps: ['A', 'B'], ref: { difficulty: 'high', impact: 'high' } })
    expect(f.difficulty).toEqual({ high: 1, medium: 0, low: 2, unrated: 3 })
    expect(f.impact).toEqual({ high: 2, medium: 1, low: 1, unrated: 2 })
    expect(pathFixes(t, ['a']).items).toHaveLength(4)
    expect([levelOf('Hard'), levelOf('M'), levelOf('trivial'), levelOf('soon')]).toEqual(['high', 'medium', 'low', undefined])
  })

  it('puts the counts in a copied path', async () => {
    const { pathToMarkdown } = await import('./decisiontree')
    const text = pathToMarkdown(tree(treeTemplate), ['store', 'redis'], { url: 'u' })
    expect(text).toContain('## To fix along this path\n\n3 items (2 changes, 1 bug)\n- Difficulty: 2 medium, 1 low\n- Impact on the code: 2 high, 1 low')
  })
})
