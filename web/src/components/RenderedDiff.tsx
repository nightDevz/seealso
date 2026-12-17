// A change between two versions of a page, shown as the page reads: added
// text marked, removed text struck through, everything else as it is.
import { useLayoutEffect, useMemo, useRef } from 'react'
import { decorate, toSafeHtml } from '../markdown/render'
import { diffRendered } from '../markdown/rendereddiff'
import { useWorkspace } from '../workspace'

const escape = (s: string) => s.replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`)

export function RenderedDiff({ path, oldText, newText, refAt }: { path: string; oldText: string; newText: string; refAt?: string }) {
  const { slug, api, entries } = useWorkspace()
  const root = useRef<HTMLDivElement>(null)
  const blocks = useMemo(() => diffRendered(toSafeHtml(oldText), toSafeHtml(newText)), [oldText, newText])
  const changed = blocks.filter(b => b.kind !== 'same').length
  const html = useMemo(
    () =>
      blocks
        .map(b =>
          b.kind === 'same'
            ? b.html
            : `<div class="rd-block rd-${b.kind}" aria-label="${b.kind === 'added' ? 'Added' : b.kind === 'removed' ? 'Removed' : 'Changed'}">${
                b.kind === 'removed' ? `<del>${b.html}</del>` : b.kind === 'added' ? `<ins>${b.html}</ins>` : b.html
              }</div>`,
        )
        .join(''),
    [blocks],
  )
  const files = useMemo(() => new Set(entries.map(e => e.path)), [entries])

  useLayoutEffect(() => {
    const el = root.current!
    let current = true
    el.innerHTML = html
    decorate(el, { slug, path, refAt, rawUrl: api.rawUrl, isFile: p => files.has(p), plainCode: true }, () => current)
    return () => {
      current = false
    }
  }, [html, slug, path, refAt, api, files])

  return (
    <div className="rendered-diff">
      {changed === 0 && <p className="diff-empty">The page reads the same; only its Markdown changed (spacing, markup).</p>}
      <div className="prose" ref={root} aria-label={escape('The page with its changes marked')} />
    </div>
  )
}
