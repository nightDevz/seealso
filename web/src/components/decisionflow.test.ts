import { describe, expect, it } from 'vitest'
import { layoutTree } from './decisionflow'
import { parseTree, type DecisionTree } from '../markdown/decisiontree'

describe('decision tree flow', () => {
  it('lays steps out top to bottom and marks the path taken', () => {
    const tree = parseTree(`start: a
steps:
  a:
    title: First
    options:
      - { label: Left, to: b }
      - { label: Right, to: c }
      - { label: Lost, to: nowhere }
  b:
    title: Left side
    options:
      - { label: On, to: c }
  c:
    title: End
    bugs: [Something breaks]
`) as DecisionTree
    const { nodes, edges } = layoutTree(tree, ['a', 'b'])
    const at = (id: string) => nodes.find(n => n.id === id)!
    expect(nodes.map(n => n.id).sort()).toEqual(['a', 'b', 'c', 'missing:nowhere'])
    expect(at('b').position.y).toBeGreaterThan(at('a').position.y)
    expect(at('c').position.y).toBeGreaterThan(at('b').position.y)
    expect(at('missing:nowhere').data.kind).toBe('missing')
    expect(at('b').data).toMatchObject({ onPath: true, current: true })
    expect(at('a').data).toMatchObject({ onPath: true, current: false, start: true })
    expect(at('c').data).toMatchObject({ onPath: false, kind: 'outcome', bugs: 1 })
    expect(edges.filter(e => e.className === 'taken').map(e => e.data?.label)).toEqual(['Left'])
    expect(edges.find(e => e.data?.label === 'On')?.data?.near).toBe('source')
    expect(edges.find(e => e.data?.label === 'Lost')?.data?.near).toBe('target')
    expect(edges).toHaveLength(4)
  })
})
