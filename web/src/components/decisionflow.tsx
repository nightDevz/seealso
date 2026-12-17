// The Flow view of a decision tree: every step as a box, every option as a
// labelled arrow, laid out top to bottom, with the path taken so far
// highlighted. Loaded only when someone opens it (React Flow is large).
import { memo, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  BaseEdge,
  Background,
  Controls,
  EdgeLabelRenderer,
  getSmoothStepPath,
  Handle,
  MarkerType,
  Panel,
  Position,
  ReactFlow,
  type Edge,
  type EdgeProps,
  type FitViewOptions,
  type Node,
  type NodeProps,
  type ReactFlowInstance,
} from '@xyflow/react'
import dagre from '@dagrejs/dagre'
import { Bug, ClipboardCopy, Maximize2, Minimize2, Wrench } from 'lucide-react'
import '@xyflow/react/style.css'
import type { DecisionTree } from '../markdown/decisiontree'

const width = 184

/** Room around the tree for the buttons drawn over the canvas: Copy path and full screen at the top, zoom on the left. */
const fit: FitViewOptions<StepNode> = { padding: { top: '60px', left: '56px', right: '20px', bottom: '24px' }, maxZoom: 1 }

type StepData = { title: string; kind: 'decision' | 'outcome' | 'missing'; changes: number; bugs: number; onPath: boolean; current: boolean; start: boolean }
type StepNode = Node<StepData, 'step'>

const StepBox = memo(function StepBox({ data }: NodeProps<StepNode>) {
  return (
    <div className={`dflow-node ${data.kind}${data.onPath ? ' on-path' : ''}${data.current ? ' current' : ''}`} style={{ width }}>
      <Handle type="target" position={Position.Top} isConnectable={false} />
      <span className="dflow-kind">{data.kind === 'missing' ? 'Missing step' : data.start ? 'Start' : data.kind === 'decision' ? 'Decision' : 'Outcome'}</span>
      <span className="dflow-title">{data.title}</span>
      {(data.changes > 0 || data.bugs > 0) && (
        <span className="dflow-counts">
          {data.changes > 0 && (
            <span title="Changes needed">
              <Wrench size={11} aria-hidden /> {data.changes}
            </span>
          )}
          {data.bugs > 0 && (
            <span className="bugs" title="Bugs to expect">
              <Bug size={11} aria-hidden /> {data.bugs}
            </span>
          )}
        </span>
      )}
      <Handle type="source" position={Position.Bottom} isConnectable={false} />
    </div>
  )
})

type OptionData = { label: string; taken: boolean; near: 'source' | 'target' }
type OptionEdge = Edge<OptionData, 'option'>

// An option's label sits on its own arrow, next to the step it leads to, so
// labels never share the line that fans out under a decision. When several
// options lead to the same step, each label sits by the step it comes from.
const OptionArrow = memo(function OptionArrow({ id, sourceX, sourceY, targetX, targetY, sourcePosition, targetPosition, markerEnd, data }: EdgeProps<OptionEdge>) {
  const [path] = getSmoothStepPath({ sourceX, sourceY, sourcePosition, targetX, targetY, targetPosition, borderRadius: 8 })
  const [x, y] = data?.near === 'source' ? [sourceX, sourceY + 18] : [targetX, targetY - 18]
  return (
    <>
      <BaseEdge id={id} path={path} markerEnd={markerEnd} className={data?.taken ? 'taken' : undefined} />
      <EdgeLabelRenderer>
        <div className={`dflow-label${data?.taken ? ' taken' : ''}`} style={{ transform: `translate(-50%, -50%) translate(${x}px, ${y}px)` }}>
          {data?.label}
        </div>
      </EdgeLabelRenderer>
    </>
  )
})

const nodeTypes = { step: StepBox }
const edgeTypes = { option: OptionArrow }

/** A box's height, guessed from its title (dagre needs sizes before anything is drawn). */
const heightOf = (title: string, counts: boolean) => 40 + Math.ceil(Math.max(title.length, 1) / 22) * 18 + (counts ? 20 : 0)

export function layoutTree(tree: DecisionTree, path: string[]) {
  const g = new dagre.graphlib.Graph()
  g.setGraph({ rankdir: 'TB', nodesep: 28, ranksep: 84, marginx: 10, marginy: 10 })
  g.setDefaultEdgeLabel(() => ({}))
  const onPath = new Set(path)
  const pathEdges = new Set(path.slice(1).map((id, i) => `${path[i]}→${id}`))
  const data = new Map<string, StepData>()
  for (const step of tree.steps.values()) {
    const d: StepData = {
      title: step.title,
      kind: step.options.length ? 'decision' : 'outcome',
      changes: step.changes.length,
      bugs: step.bugs.length,
      onPath: onPath.has(step.id),
      current: step.id === path[path.length - 1],
      start: step.id === tree.start,
    }
    data.set(step.id, d)
    g.setNode(step.id, { width, height: heightOf(step.title, d.changes + d.bugs > 0) })
  }
  const edges: OptionEdge[] = []
  const incoming = new Map<string, number>()
  for (const step of tree.steps.values()) for (const o of step.options) incoming.set(o.to, (incoming.get(o.to) ?? 0) + 1)
  for (const step of tree.steps.values()) {
    step.options.forEach((o, i) => {
      let to = o.to
      if (!tree.steps.has(to)) {
        to = `missing:${o.to}`
        if (!data.has(to)) {
          data.set(to, { title: o.to, kind: 'missing', changes: 0, bugs: 0, onPath: false, current: false, start: false })
          g.setNode(to, { width, height: heightOf(o.to, false) })
        }
      }
      g.setEdge(step.id, to)
      const taken = pathEdges.has(`${step.id}→${o.to}`)
      edges.push({
        id: `${step.id}-${i}`,
        source: step.id,
        target: to,
        type: 'option',
        data: { label: o.label, taken, near: (incoming.get(o.to) ?? 0) > 1 ? 'source' : 'target' },
        className: taken ? 'taken' : undefined,
        markerEnd: { type: MarkerType.ArrowClosed, width: 16, height: 16 },
      })
    })
  }
  dagre.layout(g)
  const nodes: StepNode[] = [...data].map(([id, d]) => {
    const n = g.node(id)
    return { id, type: 'step', data: d, position: { x: n.x - n.width / 2, y: n.y - n.height / 2 }, draggable: false, connectable: false }
  })
  const graph = g.graph()
  return { nodes, edges, width: graph.width ?? 0, height: graph.height ?? 0 }
}

export default function DecisionFlow({ tree, path, onOpen, onCopy, children }: { tree: DecisionTree; path: string[]; onOpen(id: string): void; onCopy(): void; children?: ReactNode }) {
  const { nodes, edges, height } = useMemo(() => layoutTree(tree, path), [tree, path])
  const [full, setFull] = useState(false)
  const flow = useRef<ReactFlowInstance<StepNode, OptionEdge>>(null)

  useEffect(() => {
    // The canvas changes size: fit the tree to it again once it has.
    const t = setTimeout(() => flow.current?.fitView(fit), 60)
    if (!full) return () => clearTimeout(t)
    const key = (e: KeyboardEvent) => e.key === 'Escape' && setFull(false)
    document.addEventListener('keydown', key)
    return () => {
      clearTimeout(t)
      document.removeEventListener('keydown', key)
    }
  }, [full])

  return (
    <div className={`dflow-wrap${full ? ' full' : ''}`} role={full ? 'dialog' : undefined} aria-label={full ? 'Decision tree flow' : undefined}>
      <div className="dflow" style={full ? undefined : { height: Math.min(600, Math.max(300, height * 0.75 + 84)) }}>
        <ReactFlow
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          onInit={instance => (flow.current = instance)}
          onNodeClick={(_, node) => node.data.kind !== 'missing' && onOpen(node.id)}
          nodesDraggable={false}
          nodesConnectable={false}
          elementsSelectable={false}
          zoomOnScroll={full}
          preventScrolling={full}
          minZoom={0.25}
          maxZoom={1.6}
          fitView
          fitViewOptions={fit}
        >
          <Background gap={18} size={1} />
          <Controls showInteractive={false} />
          <Panel position="top-right" className="dflow-tools">
            <button
              className="button dflow-copy"
              onClick={onCopy}
              disabled={path.length < 2}
              title={path.length < 2 ? 'Choose an option first, then copy the path taken' : 'Copy the path taken as Markdown, for an agent or a ticket'}
            >
              <ClipboardCopy size={14} aria-hidden /> Copy path
            </button>
            <button className="button dflow-full" onClick={() => setFull(!full)} aria-label={full ? 'Close full screen' : 'Full screen'} title={full ? 'Close (Esc)' : 'Full screen'}>
              {full ? <Minimize2 size={15} /> : <Maximize2 size={15} />}
            </button>
          </Panel>
        </ReactFlow>
      </div>
      {full && children && <aside className="dflow-side">{children}</aside>}
    </div>
  )
}
