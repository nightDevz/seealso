import { describe, expect, it } from 'vitest'
import type { TreeEntry } from './api'
import { buildNav, decodeLink, encodeLink, nameProblem, pageFileName, relativePath, resolvePath } from './paths'

const entry = (path: string, title = path): TreeEntry => ({ path, title, size: 1, kind: /\.md$/.test(path) ? 'markdown' : /\.png$/.test(path) ? 'image' : 'text' })
const shape = (nodes: ReturnType<typeof buildNav>): unknown => nodes.map(n => (n.kind === 'folder' ? { [n.path]: shape(n.children) } : n.path))

describe('names for new pages and folders', () => {
  it('makes a file name from a title', () => {
    expect(pageFileName('Setup guide')).toBe('setup-guide.md')
    expect(pageFileName('  Q&A: what’s new?  ')).toBe('q-a-what-s-new.md')
    expect(pageFileName('Release 2.0')).toBe('release-2-0.md')
    expect(pageFileName('Résumé façon 東京')).toBe('résumé-façon-東京.md')
    expect(pageFileName('!!!')).toBe('')
  })
  it('keeps a file name that was typed as one', () => {
    expect(pageFileName('release process.md')).toBe('release process.md')
    expect(pageFileName('flow.mmd')).toBe('flow.mmd')
    expect(pageFileName('README.md')).toBe('README.md')
  })
  it('refuses names that break links or other computers', () => {
    expect(nameProblem('Run books')).toBe('')
    expect(nameProblem('Q3 – plans (draft)')).toBe('')
    for (const bad of ['', 'a/b', 'a\\b', 'what?', '50%', 'a#b', 'a:b', '.hidden', 'ends.', 'x'.repeat(101)]) expect(nameProblem(bad), bad).not.toBe('')
  })
})

describe('links through names with spaces', () => {
  it('encodes only what a Markdown link cannot hold, and reads it back', () => {
    const path = relativePath('guides/Run books/on call.md', 'guides/Q3 plans (draft)/café #1.md')
    expect(path).toBe('../Q3 plans (draft)/café #1.md')
    expect(encodeLink(path)).toBe('../Q3%20plans%20%28draft%29/café%20%231.md')
    expect(resolvePath('guides/Run books/on call.md', decodeLink(encodeLink(path)))).toBe('guides/Q3 plans (draft)/café #1.md')
    expect(decodeLink('100%.md')).toBe('100%.md')
  })
})

describe('the navigation', () => {
  const entries = [
    entry('README.md', 'Handbook'),
    entry('guides/setup.md', 'Setup'),
    entry('guides/images/shot.png'),
    entry('guides/Run books/.gitkeep'),
    entry('assets/logo.png'),
  ]
  it('shows a folder that is empty on purpose, and never its placeholder file', () => {
    expect(shape(buildNav(entries, true))).toEqual(['README.md', { guides: [{ 'guides/Run books': [] }, 'guides/setup.md'] }])
  })
  it('shows other files and their folders only when asked', () => {
    const all = JSON.stringify(shape(buildNav(entries, false)))
    expect(all).toContain('assets/logo.png')
    expect(all).toContain('guides/images/shot.png')
    expect(all).not.toContain('.gitkeep')
  })
})
