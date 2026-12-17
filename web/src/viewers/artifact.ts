// Artifacts: a page or a small app in one file, as Claude makes them. An
// HTML artifact is a whole page; a React artifact is one component (a .jsx or
// .tsx file with a default export), usually styled with Tailwind and using
// libraries such as lucide-react or recharts.
//
// Both run in the sandboxed frame (frame.tsx): a stranger to this site that
// cannot read anyone's session, call the API or see other pages. Their policy
// lets them load scripts, styles, fonts, pictures and media only from this
// server and a few public CDNs, and fetch only from those; the frame may not
// open windows, and the app's own policy (frame-src) keeps it from navigating
// itself elsewhere. So what someone types into an artifact (a sign-in box
// that only looks real, say) has no way out. Nothing runs until the reader
// chooses Run (artifacts.tsx).
import { storageShim } from './frame'

export type ArtifactKind = 'html' | 'react'

/** The CDNs artifacts load libraries from. */
export const artifactCdns = ['https://cdnjs.cloudflare.com', 'https://cdn.jsdelivr.net', 'https://unpkg.com', 'https://esm.sh', 'https://cdn.tailwindcss.com']
const fontCss = 'https://fonts.googleapis.com'
const fontFiles = 'https://fonts.gstatic.com'

/** Whether a file is an artifact, and which kind. A .jsx or .tsx file is one only if it has a default export to show. */
export function artifactKindOf(path: string, content: string | null): ArtifactKind | null {
  if (content === null) return null
  if (/\.html?$/i.test(path)) return 'html'
  if (/\.[jt]sx$/i.test(path) && /\bexport\s+default\b/.test(content)) return 'react'
  return null
}

/**
 * Code blocks that run as artifacts inside a page or a Scratchpad note,
 * with the file name compileReact is given (it picks TypeScript by it).
 */
export const artifactBlocks: Record<string, { kind: ArtifactKind; file: string }> = {
  'artifact-html': { kind: 'html', file: 'artifact.html' },
  'artifact-react': { kind: 'react', file: 'artifact.jsx' },
  'artifact-jsx': { kind: 'react', file: 'artifact.jsx' },
  'artifact-tsx': { kind: 'react', file: 'artifact.tsx' },
}

/** A fingerprint of an artifact's code, so the Run choice is asked again when the code changes. */
export async function fingerprint(source: string): Promise<string> {
  const bytes = new TextEncoder().encode(source)
  if (globalThis.crypto?.subtle) {
    const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))
    return Array.from(digest.slice(0, 16), b => b.toString(16).padStart(2, '0')).join('')
  }
  // Not a secure context (plain http on another machine): FNV-1a, with the length.
  let h = 0x811c9dc5
  for (const b of bytes) h = Math.imul(h ^ b, 0x01000193)
  return `${(h >>> 0).toString(16)}-${bytes.length}`
}

/** The policy an artifact runs under. */
export function artifactPolicy(origin: string): string {
  const cdns = artifactCdns.join(' ')
  return [
    "default-src 'none'",
    `script-src ${origin} ${cdns} 'unsafe-inline' 'unsafe-eval'`,
    `style-src ${origin} ${cdns} ${fontCss} 'unsafe-inline'`,
    `font-src data: ${cdns} ${fontFiles}`,
    `img-src data: blob: ${origin} ${cdns}`,
    `media-src data: blob: ${origin} ${cdns}`,
    `connect-src ${cdns}`,
  ].join('; ')
}

const attr = (s: string) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')

/**
 * WebRTC is not covered by a page's policy: a peer connection can reach any
 * server. Artifacts have no use for it, so it is taken away. This is best
 * effort, not a wall: a frame the artifact makes (srcdoc) gets its own copy.
 * Sending data that way also needs the reader to type something worth taking
 * into the artifact, which the Run gate warns against.
 */
const noWebRtc = `(function () {
  ['RTCPeerConnection', 'webkitRTCPeerConnection', 'RTCDataChannel', 'RTCSessionDescription', 'RTCIceCandidate'].forEach(function (n) {
    try { Object.defineProperty(window, n, { value: undefined, writable: false, configurable: false }) } catch (e) {}
  })
})()`

/** What goes first in an artifact's head: its policy, no WebRTC, and storage that works in the frame. */
function head(origin: string) {
  return `<meta http-equiv="Content-Security-Policy" content="${attr(artifactPolicy(origin))}"><script>${noWebRtc}</script><script>${storageShim}</script>`
}

/** An HTML artifact, with the policy put first in its head. */
export function htmlArtifact(source: string, origin: string): string {
  const at = source.match(/<head\b[^>]*>/i) ?? source.match(/<html\b[^>]*>/i)
  if (at && at.index !== undefined) {
    const end = at.index + at[0].length
    return source.slice(0, end) + head(origin) + source.slice(end)
  }
  const doctype = source.match(/^\s*<!doctype[^>]*>/i)
  const rest = doctype ? source.slice(doctype[0].length) : source
  return `<!doctype html><html><head><meta charset="utf-8">${head(origin)}</head><body>${rest}</body></html>`
}

// ---- React artifacts ----------------------------------------------------------------

const react = 'https://esm.sh/react@18.3.1'
const reactDom = 'https://esm.sh/react-dom@18.3.1'

/** Where a module named in an import comes from. */
export function moduleUrl(spec: string, origin: string): string | null {
  if (/^(\.|\/|https?:|data:|blob:)/.test(spec)) return null // not a bare name: left as written
  if (spec === 'react') return react
  if (spec.startsWith('react/')) return `${react}/${spec.slice('react/'.length)}`
  if (spec === 'react-dom' || spec.startsWith('react-dom/')) return `${reactDom}${spec.slice('react-dom'.length)}?external=react`
  // shadcn/ui, as Claude's artifacts use it: a small stand-in served here.
  if (spec.startsWith('@/components/ui/') || spec === '@/lib/utils') return `${origin}/vendor/artifact-ui.js`
  return `https://esm.sh/${spec}?external=react,react-dom`
}

/** The modules a compiled artifact imports. */
export function importsOf(code: string): string[] {
  const found = new Set<string>()
  for (const m of code.matchAll(/\b(?:from|import)\s*\(?\s*(['"])([^'"\n]+)\1/g)) found.add(m[2])
  return [...found]
}

/**
 * Makes a compiled module's default export reachable from the page, and
 * drops its other exports: it runs as an inline module, which cannot export.
 */
export function exposeDefault(code: string): string {
  let named = ''
  let out = code.replace(/\bexport\s+default\s+(async\s+)?(function\*?|class)\s+([A-Za-z_$][\w$]*)/, (_, a = '', kind, name) => {
    named = name
    return `${a}${kind} ${name}`
  })
  if (!named) out = out.replace(/\bexport\s+default\s+/, 'window.__artifact = ')
  out = out.replace(/^(\s*)export\s+(?=(?:const|let|var|function|class|async)\b)/gm, '$1')
  out = out.replace(/^\s*export\s*\{[^}]*\}\s*(?:from\s*['"][^'"]*['"])?\s*;?/gm, '')
  return named ? `${out}\nwindow.__artifact = ${named};` : out
}

/** A compiled React artifact as a whole page: Tailwind, its modules, and the component shown in it. */
export function reactArtifact(compiled: string, origin: string): string {
  const imports: Record<string, string> = { react: react, 'react/jsx-runtime': `${react}/jsx-runtime`, 'react-dom/client': `${reactDom}/client?external=react` }
  for (const spec of importsOf(compiled)) {
    const url = moduleUrl(spec, origin)
    if (url) imports[spec] = url
  }
  const script = (s: string) => s.replace(/<\/script/gi, '<\\/script')
  return `<!doctype html><html><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
${head(origin)}
<script>
// Errors show in the frame, where the artifact would be, rather than a blank page.
(function () {
  function show(message) {
    var box = document.getElementById('artifact-error')
    if (!box) {
      box = document.createElement('pre')
      box.id = 'artifact-error'
      box.style.cssText = 'margin:16px;padding:12px 14px;border-radius:8px;background:#fdecea;color:#8a1c12;font:13px/1.5 ui-monospace,monospace;white-space:pre-wrap'
      document.body.prepend(box)
    }
    box.textContent += (box.textContent ? '\\n' : '') + message
  }
  addEventListener('error', function (e) { show(e.message || ('Could not load ' + ((e.target && (e.target.src || e.target.href)) || 'a script'))) }, true)
  addEventListener('unhandledrejection', function (e) { show(String(e.reason && e.reason.message || e.reason)) })
  window.__showError = show
})()
</script>
<script src="https://cdn.tailwindcss.com"></script>
<script type="importmap">${script(JSON.stringify({ imports }))}</script>
<style>html,body{margin:0}body{font-family:ui-sans-serif,system-ui,-apple-system,'Segoe UI',sans-serif}</style>
</head><body><div id="root"></div>
<script type="module">${script(compiled)}</script>
<script type="module">
import React from 'react'
import { createRoot } from 'react-dom/client'
const App = window.__artifact
if (typeof App === 'function' || (App && typeof App === 'object')) createRoot(document.getElementById('root')).render(React.createElement(App))
else if (!document.getElementById('artifact-error')) window.__showError('This file has no component to show: it needs a default export.')
</script>
</body></html>`
}

/** Compiles a React artifact's JSX (and TypeScript) to a module the browser runs. Sucrase is loaded only when needed. */
export async function compileReact(source: string, path: string): Promise<string> {
  const { transform } = await import('sucrase')
  const transforms: ('jsx' | 'typescript')[] = /\.tsx$/i.test(path) ? ['jsx', 'typescript'] : ['jsx']
  const { code } = transform(source, { transforms, jsxRuntime: 'automatic', production: true, filePath: path })
  return exposeDefault(code)
}
