import { describe, expect, it } from 'vitest'
import { fromTokens, mentionQuery, suggest, toTokens } from './mentions'

const ana = '11111111-1111-1111-1111-111111111111'
const anaCruz = '22222222-2222-2222-2222-222222222222'

describe('mentions', () => {
  it('round-trips between stored text and the box', () => {
    const body = `hi @[Ana](${ana}) and @[Ana Cruz](${anaCruz}), see https://x.test`
    const { text, picked } = fromTokens(body)
    expect(text).toBe('hi @Ana and @Ana Cruz, see https://x.test')
    expect(toTokens(text, picked)).toBe(body)
  })
  it('leaves an email address and an unpicked @name alone', () => {
    const picked = new Map([['Ana', ana]])
    expect(toTokens('mail ana@x.test, @Anabel, @Bo and @Ana.', picked)).toBe(`mail ana@x.test, @Anabel, @Bo and @[Ana](${ana}).`)
  })
  it('finds the mention being typed', () => {
    expect(mentionQuery('hello @an', 9)).toEqual({ start: 6, query: 'an' })
    expect(mentionQuery('@', 1)).toEqual({ start: 0, query: '' })
    expect(mentionQuery('mail a@b', 8)).toBeNull()
    expect(mentionQuery('@ana done', 9)).toBeNull()
  })
  it('suggests by any word of the name or the email, never yourself', () => {
    const people = [
      { id: ana, name: 'Ana Cruz', email: 'ana@x.test' },
      { id: anaCruz, name: 'Ben Cruz', email: 'ben@x.test' },
      { id: 'me', name: 'Cara', email: 'cara@x.test' },
    ]
    expect(suggest(people, 'cr', 'me').map(p => p.name)).toEqual(['Ana Cruz', 'Ben Cruz'])
    expect(suggest(people, 'ben@', 'me').map(p => p.name)).toEqual(['Ben Cruz'])
    expect(suggest(people, '', 'me').length).toBe(2)
  })
})
