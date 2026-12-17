// A sandboxed frame for third-party viewers (API references, draw.io). The
// frame has no access to this site: not its cookies, not its pages, not its
// API. Its own Content-Security-Policy lets it run only the viewer's script
// from this site, and fetch nothing else but pictures and fonts given inline.
// So a document cannot run code here, and the viewers cannot call home.
//
// The frame is the server's /sandbox page, which writes into itself the
// document sent to it here. (A srcdoc frame would inherit this app's own
// policy, which does not allow what the viewers need.)
import { useEffect, useRef } from 'react'

const escapeHtml = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')

/**
 * A frame without allow-same-origin may not use the browser's storage, and
 * code that reads it stops with an error. It gets storage that lasts as long as the frame.
 */
export const storageShim = `// A frame without allow-same-origin may not use the browser's storage, and
// viewers that read it stop with an error. They get storage that lasts as long as the frame.
(function () {
  function memory() {
    var items = new Map()
    return {
      get length() { return items.size },
      key: function (i) { return Array.from(items.keys())[i] ?? null },
      getItem: function (k) { return items.has(String(k)) ? items.get(String(k)) : null },
      setItem: function (k, v) { items.set(String(k), String(v)) },
      removeItem: function (k) { items.delete(String(k)) },
      clear: function () { items.clear() },
    }
  }
  try { window.localStorage } catch (e) { Object.defineProperty(window, 'localStorage', { value: memory(), configurable: true }) }
  try { window.sessionStorage } catch (e) { Object.defineProperty(window, 'sessionStorage', { value: memory(), configurable: true }) }
})()
`

/** Text placed in a <script type="application/json"> must not end the script early. */
export const jsonForScript = (value: unknown) => JSON.stringify(value).replace(/</g, '\\u003c')

export function SandboxFrame({
  title,
  scripts,
  styles = [],
  body,
  connect = "'none'",
  height = 'calc(100vh - 170px)',
  allowEval = false,
}: {
  title: string
  /** Script URLs on this site, loaded in order. */
  scripts: string[]
  styles?: string[]
  /** The frame's body: markup and inline scripts. */
  body: string
  /** Where the frame may send requests: 'none', or * for an API reference's "try it". */
  connect?: string
  height?: string
  /**
   * Lets the viewer compile code at run time (the AsyncAPI viewer's schema
   * validator does). What it compiles stays in the frame, which can reach
   * nothing.
   */
  allowEval?: boolean
}) {
  const origin = location.origin
  const abs = (u: string) => new URL(u, origin).href
  const csp = [
    "default-src 'none'",
    `script-src ${origin} 'unsafe-inline'${allowEval ? " 'unsafe-eval'" : ''}`,
    `style-src ${origin} 'unsafe-inline'`,
    'img-src data: blob: https:',
    'font-src data:',
    `connect-src ${connect}`,
  ].join('; ')
  const doc = `<!doctype html><html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="${escapeHtml(csp)}">
<base target="_blank">
${styles.map(s => `<link rel="stylesheet" href="${escapeHtml(abs(s))}">`).join('\n')}
<script>
${storageShim}
</script>
<style>html,body{margin:0;background:#fff;font-family:system-ui,-apple-system,'Segoe UI',sans-serif}</style>
</head><body>
${body}
${scripts.map(s => `<script src="${escapeHtml(abs(s))}"></script>`).join('\n')}
</body></html>`
  return <Frame title={title} doc={doc} height={height} key={doc} />
}

/** A whole document in a sandboxed frame. */
export function Frame({ title, doc, height, width, popups = true }: { title: string; doc: string; height: string; width?: string; popups?: boolean }) {
  const frame = useRef<HTMLIFrameElement>(null)
  useEffect(() => {
    const ready = (e: MessageEvent) => {
      const win = frame.current?.contentWindow
      if (!win || e.source !== win || e.data?.type !== 'seealso-frame-ready') return
      // The frame's origin is opaque (sandboxed), so it can only be addressed as '*'.
      win.postMessage({ type: 'seealso-frame', html: doc }, '*')
    }
    window.addEventListener('message', ready)
    return () => window.removeEventListener('message', ready)
  }, [doc])
  return (
    <iframe
      ref={frame}
      className="sandbox-frame"
      title={title}
      // allow-scripts without allow-same-origin: the frame is a stranger to this site.
      // Windows it opens stay sandboxed too (no allow-popups-to-escape-sandbox),
      // so a malicious API description cannot open a normal tab of its own.
      sandbox={popups ? 'allow-scripts allow-popups' : 'allow-scripts'}
      src="/sandbox"
      style={{ height, width }}
    />
  )
}
