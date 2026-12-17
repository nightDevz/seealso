// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { diffRendered, markWords } from './rendereddiff'

const el = (html: string) => {
  const t = document.createElement('template')
  t.innerHTML = html
  return t.content.firstElementChild!
}

describe('a rendered diff', () => {
  it('keeps unchanged blocks, and marks the words that changed inside a block', () => {
    const out = diffRendered('<h1>Leave</h1><p>Everyone gets twenty days.</p><p>Ask ahead.</p>', '<h1>Leave</h1><p>Everyone gets twenty-five days.</p><p>Ask ahead.</p>')
    expect(out.map(b => b.kind)).toEqual(['same', 'changed', 'same'])
    expect(out[1].html).toBe('<p>Everyone gets twenty<ins>-five</ins> days.</p>')
  })

  it('shows blocks with no counterpart as added or removed whole', () => {
    const out = diffRendered('<p>One</p><p>Two</p>', '<p>One</p><h2>New section</h2><p>Two</p><p>Three</p>')
    expect(out.map(b => b.kind)).toEqual(['same', 'added', 'same', 'added'])
    expect(out[1].html).toBe('<h2>New section</h2>')
    expect(diffRendered('<p>One</p><p>Two</p>', '<p>Two</p>').map(b => b.kind)).toEqual(['removed', 'same'])
  })

  it('keeps the new block’s markup when marking words across it', () => {
    const html = markWords(el('<p>See the <a href="x">release process</a> for how it ships.</p>'), el('<p>See the <a href="x">release steps</a> for how it ships now.</p>'))
    expect(html).toBe('<p>See the <a href="x">release <del>process</del><ins>steps</ins></a> for how it ships<ins> now</ins>.</p>')
  })

  it('treats a block rewritten entirely as removed and added, not as a word soup', () => {
    const out = diffRendered('<p>The quick brown fox.</p>', '<p>Completely different words here, nothing shared.</p>')
    expect(out.map(b => b.kind)).toEqual(['removed', 'added'])
  })

  it('marks a changed list item inside a list without losing the list', () => {
    const out = diffRendered('<ul><li>Cut the branch</li><li>Run the tests</li></ul>', '<ul><li>Cut the branch</li><li>Run the smoke tests</li></ul>')
    expect(out).toHaveLength(1)
    expect(out[0].kind).toBe('changed')
    expect(out[0].html).toBe('<ul><li>Cut the branch</li><li>Run the <ins>smoke </ins>tests</li></ul>')
  })
})
