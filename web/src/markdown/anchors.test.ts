import { describe, expect, it } from 'vitest'
import { anchorAt, findAnchor } from './anchors'

describe('finding a commented passage', () => {
  const text = 'The deploy runs at noon. The backup runs at noon too.'

  it('finds the passage, and picks the occurrence whose surroundings match', () => {
    const second = text.indexOf('runs at noon', 20)
    const anchor = anchorAt(text, second, second + 'runs at noon'.length)
    expect(findAnchor(text, anchor)).toEqual({ start: second, end: second + 12 })
    const first = anchorAt(text, 11, 23)
    expect(findAnchor(text, first)).toEqual({ start: 11, end: 23 })
  })

  it('still finds it after text is added before it, and when line breaks change', () => {
    const anchor = anchorAt(text, 11, 23)
    const edited = 'Read this first.\n\nThe deploy runs\nat noon. The backup runs at noon too.'
    const found = findAnchor(edited, anchor)!
    expect(edited.slice(found.start, found.end)).toBe('runs\nat noon')
  })

  it('says when the passage is gone', () => {
    expect(findAnchor('The deploy runs at one.', anchorAt(text, 11, 23))).toBeNull()
    expect(findAnchor(text, { quote: '  ', prefix: '', suffix: '' })).toBeNull()
  })
})
