// Diagrams written as text. Mermaid, Graphviz and D2 are drawn in the
// browser; each renderer is large, so it is loaded the first time a document
// needs it. PlantUML, DBML and the others are drawn by the server (Kroki),
// when it has a renderer.

/** Diagram languages the server draws. */
export type ServerKind = 'plantuml' | 'c4plantuml' | 'dbml' | 'ditaa' | 'erd' | 'nomnoml' | 'svgbob' | 'wavedrom' | 'vega' | 'vegalite' | 'pikchr' | 'structurizr'
export type DiagramKind = 'mermaid' | 'graphviz' | 'd2' | ServerKind

const serverKinds = new Set<string>(['plantuml', 'c4plantuml', 'dbml', 'ditaa', 'erd', 'nomnoml', 'svgbob', 'wavedrom', 'vega', 'vegalite', 'pikchr', 'structurizr'])
export const isServerKind = (kind: DiagramKind): kind is ServerKind => serverKinds.has(kind)

let serverRender: ((kind: string, source: string) => Promise<string>) | null = null
/** Lets diagrams that the browser cannot draw go to the server. null: the server has no renderer. */
export function setServerRenderer(render: typeof serverRender) {
  serverRender = render
}

/** Languages of fenced code blocks that are drawn instead of shown as code. */
export const diagramLanguages: Record<string, DiagramKind> = {
  mermaid: 'mermaid',
  mmd: 'mermaid',
  dot: 'graphviz',
  graphviz: 'graphviz',
  gv: 'graphviz',
  d2: 'd2',
  plantuml: 'plantuml',
  puml: 'plantuml',
  c4plantuml: 'c4plantuml',
  dbml: 'dbml',
  ditaa: 'ditaa',
  erd: 'erd',
  nomnoml: 'nomnoml',
  svgbob: 'svgbob',
  wavedrom: 'wavedrom',
  vega: 'vega',
  'vega-lite': 'vegalite',
  vegalite: 'vegalite',
  pikchr: 'pikchr',
  structurizr: 'structurizr',
}

export const diagramNames: Record<DiagramKind, string> = {
  mermaid: 'Mermaid',
  graphviz: 'Graphviz',
  d2: 'D2',
  plantuml: 'PlantUML',
  c4plantuml: 'C4 (PlantUML)',
  dbml: 'DBML',
  ditaa: 'Ditaa',
  erd: 'Erd',
  nomnoml: 'Nomnoml',
  svgbob: 'Svgbob',
  wavedrom: 'WaveDrom',
  vega: 'Vega',
  vegalite: 'Vega-Lite',
  pikchr: 'Pikchr',
  structurizr: 'Structurizr',
}

// Mermaid's own defaults, plus the settings a diagram must not change for
// itself with an %%{init}%% line: its colours and fonts, and above all
// themeCSS, which would let a page's author put any CSS into the page.
const mermaidSecure = ['secure', 'securityLevel', 'startOnLoad', 'maxTextSize', 'suppressErrorRendering', 'maxEdges',
  'theme', 'themeCSS', 'themeVariables', 'fontFamily', 'altFontFamily', 'darkMode', 'look']

// Addresses in CSS other than this drawing's own markers (url(#arrow)): a diagram may not load anything.
const outsideUrl = /url\(\s*(?!['"]?#)[^)]*\)/gi

let svgPurify: ReturnType<typeof import('dompurify').default> | undefined

/**
 * Mermaid's drawing is put into the page as markup (its labels are HTML), so
 * it is cleaned like everything else written by a page's author: Mermaid's
 * own sanitizer is the only other thing between a diagram and the page.
 */
export function cleanSvg(svg: string, purify: typeof import('dompurify').default): string {
  if (!svgPurify) {
    svgPurify = purify(window)
    svgPurify.addHook('uponSanitizeElement', node => {
      if (node.nodeName.toLowerCase() === 'style' && node.textContent) node.textContent = node.textContent.replace(outsideUrl, 'none')
    })
    svgPurify.addHook('uponSanitizeAttribute', (_node, data) => {
      if (data.attrName === 'style' || data.attrValue.includes('url(')) data.attrValue = data.attrValue.replace(outsideUrl, 'none')
    })
  }
  return svgPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true, html: true },
    ADD_TAGS: ['foreignObject'],
    // Mermaid's labels are HTML inside <foreignObject>; without this they are dropped.
    HTML_INTEGRATION_POINTS: { foreignobject: true },
    FORBID_TAGS: ['form', 'button', 'textarea', 'select', 'input', 'iframe', 'a'],
    FORBID_ATTR: ['href', 'xlink:href'],
  })
}

let mermaidReady: Promise<typeof import('mermaid').default> | undefined
let graphvizReady: Promise<{ dot(source: string): string }> | undefined
let d2Ready: Promise<{ renderSVG(source: string, options?: object): Promise<string> }> | undefined
let counter = 0

async function mermaidSvg(source: string): Promise<string> {
  mermaidReady ??= import('mermaid').then(m => {
    // "strict" makes Mermaid sanitize labels and ignore click handlers in the source.
    // Always the light theme: diagrams sit on a white card in both themes (see .diagram
    // in styles.css), like the other diagram kinds, and the dark one draws light lines.
    m.default.initialize({ startOnLoad: false, securityLevel: 'strict', theme: 'default', fontFamily: 'inherit', secure: mermaidSecure })
    return m.default
  })
  const mermaid = await mermaidReady
  const id = `diagram-${++counter}`
  try {
    const [{ svg }, purify] = await Promise.all([mermaid.render(id, source), import('dompurify')])
    return cleanSvg(svg, purify.default)
  } finally {
    // After a syntax error Mermaid leaves its drawing area in the page.
    document.getElementById(id)?.remove()
    document.getElementById(`d${id}`)?.remove()
  }
}

async function graphvizSvg(source: string): Promise<string> {
  graphvizReady ??= import('@hpcc-js/wasm-graphviz').then(m => m.Graphviz.load())
  return (await graphvizReady).dot(source)
}

async function d2Svg(source: string): Promise<string> {
  d2Ready ??= import('@d2lang/d2').then(m => new m.D2())
  return (await d2Ready).renderSVG(source, { pad: 20 })
}

/**
 * Draws a diagram into `target`. A diagram with a mistake in it shows the
 * renderer's message and the source, so the author can see what to fix.
 */
export async function drawDiagram(target: HTMLElement, kind: DiagramKind, source: string, isCurrent: () => boolean = () => true) {
  target.classList.add('diagram')
  target.dataset.kind = kind
  if (!source.trim()) {
    target.replaceChildren(note('diagram-empty', `Empty ${diagramNames[kind]} diagram`))
    return
  }
  if (!target.firstChild) target.replaceChildren(note('diagram-loading', `Drawing ${diagramNames[kind]} diagram…`))
  try {
    if (kind === 'mermaid') {
      const svg = await mermaidSvg(source)
      if (!isCurrent()) return
      target.innerHTML = svg
    } else if (isServerKind(kind) && !serverRender) {
      // Nothing to draw it with: show the source, and say why.
      const pre = document.createElement('pre')
      pre.textContent = source
      target.replaceChildren(note('diagram-unavailable', `${diagramNames[kind]} diagrams are shown as text: this server has no diagram renderer.`), pre)
      return
    } else {
      // Shown as an image: nothing inside an image can run or reach the page around it.
      const svg = isServerKind(kind) ? await serverRender!(kind, source) : kind === 'graphviz' ? await graphvizSvg(source) : await d2Svg(source)
      if (!isCurrent()) return
      const img = document.createElement('img')
      img.alt = `${diagramNames[kind]} diagram`
      img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
      const size = svgSize(svg)
      if (size) {
        img.width = size.width
        img.height = size.height
      }
      target.replaceChildren(img)
    }
    target.classList.remove('diagram-failed')
  } catch (error) {
    if (!isCurrent()) return
    target.classList.add('diagram-failed')
    const pre = document.createElement('pre')
    pre.textContent = source
    target.replaceChildren(note('diagram-error', `This ${diagramNames[kind]} diagram could not be drawn: ${messageOf(error)}`), pre)
  }
}

function note(className: string, text: string) {
  const p = document.createElement('p')
  p.className = className
  p.textContent = text
  return p
}

function messageOf(error: unknown): string {
  const text = error instanceof Error ? error.message : String(error)
  return text.split('\n').slice(0, 4).join(' ').slice(0, 400)
}

function svgSize(svg: string): { width: number; height: number } | null {
  const tag = /<svg\b[^>]*>/i.exec(svg)?.[0] ?? ''
  const viewBox = /viewBox="([\d.\s,-]+)"/.exec(tag)?.[1].split(/[\s,]+/).map(Number)
  const length = (name: string) => {
    const m = new RegExp(`\\b${name}="([\\d.]+)(pt|px)?"`).exec(tag)
    return m ? Number(m[1]) * (m[2] === 'pt' ? 4 / 3 : 1) : undefined
  }
  const width = length('width') ?? viewBox?.[2]
  const height = length('height') ?? viewBox?.[3]
  return width && height ? { width: Math.round(width), height: Math.round(height) } : null
}
