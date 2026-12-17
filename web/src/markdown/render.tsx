// Shows Markdown for reading. The Markdown becomes HTML, the HTML is sanitized
// (documents can hold raw HTML, and anyone who can push may write them), and
// then links, images, headings, code and diagrams are wired to the workspace.
import { memo, useLayoutEffect, useMemo, useRef, type MouseEvent } from 'react'
import DOMPurify from 'dompurify'
import { createRoot, type Root } from 'react-dom/client'
import { Marked, type Tokens } from 'marked'
import type { DesignPin, Heading } from '../api'
import { diagramKindOf, isExternal, resolvePath, slugger } from '../paths'
import { navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { splitFrontMatter } from '../editor/frontmatter'
import { diagramLanguages, drawDiagram } from './diagrams'
import { embedFigma } from './figma'
import { parsePin, pinCard, pinLang } from './designpin'
import { artifactBlocks, fingerprint } from '../viewers/artifact'
import { ArtifactView } from '../viewers/artifacts'
import { treeLang, type TreePlace } from './decisiontree'
import { DecisionTreeView, type TreeLink } from '../components/decisiontree'

const escapeHtml = (text: string) => text.replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`)

// A separate instance: the editor registers its own tokenizers on the shared one.
const marked = new Marked({
  gfm: true,
  renderer: {
    // Classes are stripped by the sanitizer, so the language travels in a data attribute.
    code({ text, lang }: Tokens.Code) {
      const language = (lang ?? '').trim().split(/\s+/)[0].toLowerCase()
      return `<pre data-lang="${escapeHtml(language)}"><code>${escapeHtml(text)}</code></pre>\n`
    },
    // Marks headings written in Markdown; only these get ids, as on the server.
    heading(this: { parser: { parseInline(tokens: Tokens.Generic[]): string } }, { tokens, depth }: Tokens.Heading) {
      return `<h${depth} data-md-heading="">${this.parser.parseInline(tokens)}</h${depth}>\n`
    },
  },
})

/** Markdown to HTML that is safe to put in the page. */
export function toSafeHtml(markdown: string): string {
  const html = marked.parse(splitFrontMatter(markdown).body, { async: false })
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['style', 'form', 'button', 'textarea', 'select', 'option', 'dialog'],
    FORBID_ATTR: ['style', 'class'],
    // The page's own data-* attributes drive actions (opening a pin's editor,
    // links within the app): raw HTML in a page may not imitate them. Only the
    // two the Markdown renderer above writes are kept.
    ALLOW_DATA_ATTR: false,
    ADD_ATTR: ['data-lang', 'data-md-heading'],
  })
}

const alertNames: Record<string, string> = { NOTE: 'Note', TIP: 'Tip', IMPORTANT: 'Important', WARNING: 'Warning', CAUTION: 'Caution' }

let highlighter: Promise<typeof import('highlight.js').default> | undefined

export interface Context {
  slug: string
  path: string
  refAt?: string
  rawUrl(path: string, ref?: string): string
  isFile(path: string): boolean
  /** Leave code blocks as code: no diagrams drawn, no highlighting (a diff marks words inside them). */
  plainCode?: boolean
  /** Show Figma links on a line of their own as the live design. */
  figma?: boolean
  /** Offer to change pinned designs. */
  pinEdit?: boolean
  /** Where artifact blocks' React roots are kept, to unmount them; without it they stay code. */
  mounts?: Root[]
}

/** Wires up rendered HTML. Returns the headings found, for the table of contents. */
export function decorate(root: HTMLElement, ctx: Context, isCurrent: () => boolean): Heading[] {
  if (ctx.figma && !ctx.plainCode) embedFigma(root)
  const slug = slugger()
  const headings: Heading[] = []
  for (const h of root.querySelectorAll<HTMLElement>('[data-md-heading]')) {
    const text = h.textContent ?? ''
    h.id = slug(text)
    headings.push({ level: Number(h.tagName[1]), text, id: h.id })
    const anchor = document.createElement('a')
    anchor.className = 'heading-anchor'
    anchor.href = `#${h.id}`
    anchor.setAttribute('aria-label', `Link to “${text}”`)
    anchor.textContent = '#'
    h.append(anchor)
  }

  for (const a of root.querySelectorAll<HTMLAnchorElement>('a[href]')) wireLink(a, ctx)

  for (const el of root.querySelectorAll<HTMLImageElement | HTMLVideoElement | HTMLSourceElement | HTMLAudioElement>('img[src], video[src], audio[src], source[src]')) {
    const src = el.getAttribute('src')!
    if (isExternal(src) || src.startsWith('data:')) continue
    const target = resolvePath(ctx.path, safeDecode(splitHash(src)[0]))
    if (target === null) continue
    const kind = el.tagName === 'IMG' ? diagramKindOf(target) : undefined
    if (kind) {
      // ![](flow.d2): a diagram kept in its own file, drawn in place.
      const figure = document.createElement('div')
      el.replaceWith(figure)
      figure.textContent = 'Loading diagram…'
      fetch(ctx.rawUrl(target, ctx.refAt))
        .then(res => (res.ok ? res.text() : Promise.reject(new Error('not found'))))
        .then(source => {
          if (!isCurrent()) return
          figure.textContent = ''
          return drawDiagram(figure, kind, source, isCurrent)
        })
        .catch(() => {
          if (isCurrent()) figure.textContent = `The diagram ${target} could not be loaded.`
        })
      continue
    }
    el.setAttribute('src', ctx.rawUrl(target, ctx.refAt))
    if (el.tagName === 'IMG') (el as HTMLImageElement).loading = 'lazy'
    if (el.tagName === 'VIDEO') (el as HTMLVideoElement).controls = true
  }

  let pins = 0
  let artifacts = 0
  for (const pre of ctx.plainCode ? [] : root.querySelectorAll<HTMLElement>('pre[data-lang]')) {
    const code = pre.querySelector('code')
    const lang = pre.dataset.lang ?? ''
    const kind = diagramLanguages[lang]
    const pin = lang === pinLang && code ? parsePin(code.textContent ?? '') : null
    const pinIndex = lang === pinLang ? pins++ : -1
    if (pin) {
      pre.replaceWith(
        pinCard(pin, pinIndex, {
          live: !!ctx.figma && !ctx.refAt,
          editable: !!ctx.pinEdit && !ctx.refAt,
          imageUrl: image => {
            const target = resolvePath(ctx.path, image)
            return target === null ? null : ctx.rawUrl(target, ctx.refAt)
          },
        }),
      )
    } else if (artifactBlocks[lang] && code && ctx.mounts) {
      // ```artifact-html / ```artifact-react: an artifact run in place, behind the same Run gate as a file.
      const { kind: artifact, file } = artifactBlocks[lang]
      const source = code.textContent ?? ''
      const holder = document.createElement('div')
      holder.className = 'artifact-block'
      pre.replaceWith(holder)
      const n = ++artifacts
      const at = `${ctx.path}#artifact-${n}/${file}`
      const fileName = `${(ctx.path.split('/').pop() ?? 'page').replace(/\.[^.]+$/, '')}-artifact-${n}.${file.split('.').pop()}`
      fingerprint(source).then(print => {
        if (!isCurrent()) return
        const root = createRoot(holder)
        ctx.mounts!.push(root)
        root.render(<ArtifactView kind={artifact} source={source} path={at} commit={print} showSource fileName={fileName} />)
      })
    } else if (lang === treeLang && code && ctx.mounts) {
      // ```decision-tree: steps to click through, with what each choice brings.
      const holder = document.createElement('div')
      holder.className = 'dtree-block'
      pre.replaceWith(holder)
      const root = createRoot(holder)
      ctx.mounts.push(root)
      const markdown = (text: string) => {
        const box = document.createElement('div')
        box.innerHTML = toSafeHtml(text)
        for (const a of box.querySelectorAll<HTMLAnchorElement>('a[href]')) wireLink(a, ctx)
        return box.innerHTML
      }
      const place = (): TreePlace => {
        const scratch = /\/w\/[^/]+\/scratch\/([^/?#]+)/.exec(location.pathname)
        return {
          url: scratch ? location.origin + location.pathname : location.origin + routes.doc(ctx.slug, ctx.path, { ref: ctx.refAt }),
          workspace: ctx.slug,
          ...(scratch ? { note: decodeURIComponent(scratch[1]) } : { page: ctx.path }),
          resolve: target => resolvePath(ctx.path, safeDecode(splitHash(target)[0])),
        }
      }
      root.render(<DecisionTreeView source={code.textContent ?? ''} markdown={markdown} link={href => linkTarget(href, ctx)} place={place} />)
    } else if (kind && code) {
      const figure = document.createElement('div')
      pre.replaceWith(figure)
      drawDiagram(figure, kind, code.textContent ?? '', isCurrent)
    } else if (lang && code) {
      highlighter ??= import('highlight.js/lib/common').then(m => m.default)
      highlighter.then(hljs => {
        if (!isCurrent() || !hljs.getLanguage(lang)) return
        code.innerHTML = hljs.highlight(code.textContent ?? '', { language: lang }).value
        code.classList.add('hljs')
      })
    }
  }

  for (const quote of root.querySelectorAll('blockquote')) {
    const first = quote.firstElementChild
    const m = first?.tagName === 'P' ? /^\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*/.exec(first.textContent ?? '') : null
    if (!m || !first) continue
    const marker = first.firstChild
    if (marker?.nodeType === Node.TEXT_NODE) marker.textContent = (marker.textContent ?? '').replace(/^\s*\[![A-Z]+\]\s*/, '')
    if (first.firstChild?.nodeName === 'BR') first.firstChild.remove()
    quote.classList.add('callout', `callout-${m[1].toLowerCase()}`)
    const label = document.createElement('p')
    label.className = 'callout-label'
    label.textContent = alertNames[m[1]]
    quote.prepend(label)
    if (!first.textContent?.trim() && !first.children.length) first.remove()
  }

  for (const table of root.querySelectorAll('table')) {
    const wrap = document.createElement('div')
    wrap.className = 'table-wrap'
    table.replaceWith(wrap)
    wrap.append(table)
  }
  return headings
}

/** Where a link in a page goes: another page in the app, or a website in a new tab. */
export function linkTarget(href: string, ctx: Pick<Context, 'slug' | 'path' | 'refAt' | 'isFile'>): TreeLink | null {
  if (href.startsWith('#')) return null
  if (isExternal(href)) return /^(https?:|mailto:)/i.test(href) ? { href, internal: false } : null
  const [file, hash] = splitHash(href)
  const target = resolvePath(ctx.path, safeDecode(file))
  if (target === null) return null
  return { href: routes.doc(ctx.slug, target, { ref: ctx.refAt, hash }), internal: true, broken: target !== '' && !ctx.isFile(target) && !ctx.refAt }
}

function wireLink(a: HTMLAnchorElement, ctx: Context) {
  const href = a.getAttribute('href')!
  if (href.startsWith('#')) return
  if (isExternal(href)) {
    a.target = '_blank'
    a.rel = 'noopener noreferrer'
    return
  }
  const to = linkTarget(href, ctx)
  if (!to) return
  a.dataset.internal = ''
  a.href = to.href
  if (to.broken) a.classList.add('broken-link')
}

const splitHash = (href: string): [string, string | undefined] => {
  const i = href.indexOf('#')
  return i === -1 ? [href.split('?')[0], undefined] : [href.slice(0, i).split('?')[0], safeDecode(href.slice(i + 1))]
}
const safeDecode = (text: string) => {
  try {
    return decodeURIComponent(text)
  } catch {
    return text
  }
}

/** Scrolls to a heading by its id, inside the reading area. */
export function scrollToHeading(id: string, smooth = true) {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: smooth ? 'smooth' : 'auto', block: 'start' })
}

interface Props {
  source: string
  /** The document's path: relative links and images are resolved against it. */
  path: string
  /** A commit, when showing an old version: images are read from that version too. */
  refAt?: string
  onHeadings?(headings: Heading[]): void
  /** Offers to change the page's pinned designs: called with a pin's number on the page. */
  onPinEdit?(index: number, pin: DesignPin): void
}

export const MarkdownView = memo(function MarkdownView({ source, path, refAt, onHeadings, onPinEdit }: Props) {
  const { slug, api, entries, features } = useWorkspace()
  const figma = !!features.figma_embeds
  const root = useRef<HTMLDivElement>(null)
  const html = useMemo(() => toSafeHtml(source), [source])
  const files = useMemo(() => new Set(entries.map(e => e.path)), [entries])
  const folders = useMemo(() => new Set(entries.flatMap(e => e.path.split('/').slice(0, -1).map((_, i, parts) => parts.slice(0, i + 1).join('/')))), [entries])
  const latest = useRef({ onHeadings, onPinEdit, files, folders })
  latest.current = { onHeadings, onPinEdit, files, folders }
  const pinEdit = !!onPinEdit

  useLayoutEffect(() => {
    const el = root.current!
    let current = true
    const mounts: Root[] = []
    el.innerHTML = html
    const headings = decorate(
      el,
      { slug, path, refAt, figma, pinEdit, mounts, rawUrl: api.rawUrl, isFile: p => latest.current.files.has(p) || latest.current.folders.has(p) },
      () => current,
    )
    latest.current.onHeadings?.(headings)
    return () => {
      current = false
      // Not while React renders this component: later, so it is not unmounted mid-render.
      if (mounts.length) setTimeout(() => mounts.forEach(r => r.unmount()))
    }
  }, [html, slug, path, refAt, api, figma, pinEdit])

  const click = (e: MouseEvent<HTMLDivElement>) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const edit = (e.target as HTMLElement).closest<HTMLElement>('[data-pin-edit]')
    if (edit) {
      latest.current.onPinEdit?.(Number(edit.dataset.pinEdit), JSON.parse(edit.dataset.pin ?? '{}'))
      return
    }
    const a = (e.target as HTMLElement).closest('a')
    if (!a) return
    const href = a.getAttribute('href') ?? ''
    if (href.startsWith('#')) {
      e.preventDefault()
      history.replaceState(null, '', href)
      scrollToHeading(safeDecode(href.slice(1)))
    } else if (a.dataset.internal !== undefined) {
      e.preventDefault()
      navigate(href)
    }
  }

  return <div className="prose" ref={root} onClick={click} />
})
