// The web editor's extensions: the document model of engine.ts, plus views for
// code blocks (with a live diagram), images (relative paths) and raw HTML.
import type { Extensions } from '@tiptap/core'
import { CodeBlock } from '@tiptap/extension-code-block'
import { Image } from '@tiptap/extension-image'
import { Placeholder } from '@tiptap/extensions'
import type { Node as PmNode } from '@tiptap/pm/model'
import { diagramLanguages, diagramNames, drawDiagram } from '../markdown/diagrams'
import { RawHtml, baseExtensions } from './engine'

// A code block shows its language, which can be typed over, and draws itself
// underneath when the language is a diagram language.
const CodeBlockView = CodeBlock.extend({
  addNodeView() {
    return ({ node, getPos, editor }) => {
      let current: PmNode = node
      let drawn = ''
      let version = 0
      let timer: ReturnType<typeof setTimeout> | undefined

      const dom = document.createElement('div')
      dom.className = 'code-block'
      const head = document.createElement('div')
      head.className = 'code-block-head'
      head.contentEditable = 'false'
      const language = document.createElement('input')
      language.className = 'code-block-language'
      language.placeholder = 'language'
      language.spellcheck = false
      language.setAttribute('aria-label', 'Language of this code block')
      language.setAttribute('list', 'code-languages')
      head.append(language)
      const pre = document.createElement('pre')
      const code = document.createElement('code')
      pre.append(code)
      const preview = document.createElement('div')
      preview.contentEditable = 'false'
      preview.className = 'code-block-preview'
      dom.append(head, pre, preview)

      const setLanguage = () => {
        const pos = getPos()
        const value = language.value.trim().toLowerCase()
        if (pos === undefined || value === (current.attrs.language ?? '')) return
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { ...current.attrs, language: value || null }))
      }
      language.addEventListener('change', setLanguage)
      language.addEventListener('keydown', e => {
        if (e.key !== 'Enter') return
        e.preventDefault()
        setLanguage()
        editor.commands.focus()
      })

      const show = (n: PmNode) => {
        current = n
        const lang = String(n.attrs.language ?? '')
        if (document.activeElement !== language) language.value = lang
        const kind = diagramLanguages[lang]
        dom.classList.toggle('code-block-diagram', !!kind)
        preview.hidden = !kind
        if (!kind) {
          drawn = ''
          return
        }
        const key = `${kind}\n${n.textContent}`
        if (key === drawn) return
        const first = drawn === ''
        drawn = key
        clearTimeout(timer)
        const mine = ++version
        // Wait for a pause in typing, so half-written diagrams do not flash errors.
        timer = setTimeout(() => drawDiagram(preview, kind, n.textContent, () => mine === version), first ? 0 : 500)
      }
      show(node)

      return {
        dom,
        contentDOM: code,
        update(updated) {
          if (updated.type !== current.type) return false
          show(updated)
          return true
        },
        stopEvent: event => head.contains(event.target as Node),
        ignoreMutation: mutation => !pre.contains(mutation.target),
        destroy() {
          clearTimeout(timer)
          version++
        },
      }
    }
  },
})

// Images are written with paths relative to the document; the browser needs the address of the file.
const ImageView = Image.extend<{ resolveSrc?: (src: string) => string } & Record<string, unknown>>({
  addNodeView() {
    return ({ node }) => {
      const img = document.createElement('img')
      const show = (n: PmNode) => {
        img.src = this.options.resolveSrc?.(n.attrs.src) ?? n.attrs.src
        img.alt = n.attrs.alt ?? ''
        img.title = n.attrs.title ?? n.attrs.src
      }
      show(node)
      return {
        dom: img,
        update(updated) {
          if (updated.type !== node.type) return false
          show(updated)
          return true
        },
      }
    }
  },
})

// Raw HTML is shown as its source, in a box that can be typed in.
const RawHtmlView = RawHtml.extend({
  addNodeView() {
    return ({ node, getPos, editor }) => {
      const dom = document.createElement('div')
      dom.className = 'raw-html'
      const label = document.createElement('div')
      label.className = 'raw-html-label'
      const area = document.createElement('textarea')
      area.spellcheck = false
      area.setAttribute('aria-label', 'HTML source')
      dom.append(label, area)

      const show = (source: string) => {
        label.textContent = /^\s*<!--/.test(source) ? 'Comment (not shown to readers)' : 'HTML (kept exactly as written)'
        if (area.value !== source) area.value = source
        area.rows = Math.min(Math.max(source.split('\n').length, 1), 16)
      }
      show(node.attrs.source)
      area.addEventListener('input', () => {
        const pos = getPos()
        if (pos === undefined) return
        area.rows = Math.min(Math.max(area.value.split('\n').length, 1), 16)
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { source: area.value }))
      })
      area.readOnly = !editor.isEditable

      return {
        dom,
        update(updated) {
          if (updated.type !== node.type) return false
          show(updated.attrs.source)
          return true
        },
        stopEvent: event => event.target === area,
        ignoreMutation: () => true,
      }
    }
  },
})

export function webExtensions(options: { resolveSrc(src: string): string; placeholder?: string; extra?: Extensions; undoRedo?: boolean }): Extensions {
  return baseExtensions(
    { codeBlock: CodeBlockView, image: ImageView.configure({ resolveSrc: options.resolveSrc }), rawHtml: RawHtmlView },
    [Placeholder.configure({ placeholder: options.placeholder ?? 'Write here…' }), ...(options.extra ?? [])],
    { undoRedo: options.undoRedo },
  )
}

/** Starting points for the "insert diagram" menu. */
export const diagramTemplates: { kind: keyof typeof diagramNames; language: string; label: string; source: string }[] = [
  { kind: 'mermaid', language: 'mermaid', label: 'Mermaid flowchart', source: 'flowchart LR\n  A[Start] --> B{Decision}\n  B -- Yes --> C[Do it]\n  B -- No --> D[Stop]' },
  { kind: 'mermaid', language: 'mermaid', label: 'Mermaid sequence', source: 'sequenceDiagram\n  participant U as User\n  participant S as Service\n  U->>S: Request\n  S-->>U: Response' },
  { kind: 'graphviz', language: 'dot', label: 'Graphviz graph', source: 'digraph {\n  rankdir=LR\n  a -> b -> c\n  a -> c\n}' },
  { kind: 'd2', language: 'd2', label: 'D2 diagram', source: 'client -> api: request\napi -> database: query\ndatabase -> api: rows\napi -> client: response' },
  { kind: 'plantuml', language: 'plantuml', label: 'PlantUML sequence', source: '@startuml\nactor User\nUser -> Service: Request\nService --> User: Response\n@enduml' },
  { kind: 'dbml', language: 'dbml', label: 'DBML tables', source: 'Table users {\n  id integer [primary key]\n  name varchar\n}\n\nTable posts {\n  id integer [primary key]\n  user_id integer [ref: > users.id]\n  title varchar\n}' },
]

export const codeLanguages = ['bash', 'c', 'cpp', 'csharp', 'css', 'd2', 'dbml', 'decision-tree', 'diff', 'dot', 'go', 'graphql', 'html', 'java', 'javascript', 'json', 'kotlin', 'markdown', 'mermaid', 'php', 'plantuml', 'protobuf', 'python', 'ruby', 'rust', 'shell', 'sql', 'swift', 'typescript', 'xml', 'yaml']
