// Drawings made in a drawing tool and kept as files: Excalidraw (.excalidraw)
// and draw.io (.drawio). Files saved as .drawio.svg or .drawio.png are
// pictures already and are shown as pictures.
import { useEffect, useState } from 'react'
import { jsonForScript, SandboxFrame } from './frame'

export type DrawingKind = 'excalidraw' | 'drawio'

export function drawingKindOf(path: string): DrawingKind | null {
  const name = path.toLowerCase()
  if (name.endsWith('.excalidraw') || name.endsWith('.excalidraw.json')) return 'excalidraw'
  if (name.endsWith('.drawio') || name.endsWith('.dio')) return 'drawio'
  return null
}

declare global {
  interface Window {
    EXCALIDRAW_ASSET_PATH?: string | string[]
  }
}

/** An Excalidraw drawing, turned into a picture in the browser. */
export function ExcalidrawView({ source }: { source: string }) {
  const [src, setSrc] = useState('')
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    ;(async () => {
      // Excalidraw's fonts come from this site, not from a public CDN.
      window.EXCALIDRAW_ASSET_PATH = `${location.origin}/vendor/excalidraw/`
      const data = JSON.parse(source)
      if (data?.type !== 'excalidraw' || !Array.isArray(data.elements)) throw new Error('this is not an Excalidraw file')
      const { exportToSvg, restore } = await import('@excalidraw/excalidraw')
      // restore fills in what older or hand-made files leave out, as Excalidraw does when it opens one.
      // Text without a font is given Excalidraw's own hand-drawn font (number 5).
      for (const el of data.elements) if (el?.type === 'text' && el.fontFamily == null) el.fontFamily = 5
      const scene = restore(data, null, null)
      const svg = await exportToSvg({
        elements: scene.elements.filter(e => !e.isDeleted),
        appState: { ...scene.appState, exportBackground: true, exportWithDarkMode: false },
        files: scene.files,
        exportPadding: 16,
      })
      // Shown as an image: nothing in the drawing can run in this page.
      const text = new XMLSerializer().serializeToString(svg)
      if (!cancelled) setSrc(`data:image/svg+xml;charset=utf-8,${encodeURIComponent(text)}`)
    })().catch(e => !cancelled && setError(e instanceof Error ? e.message : String(e)))
    return () => {
      cancelled = true
    }
  }, [source])
  if (error) return <p className="form-error">This drawing could not be shown: {error}</p>
  if (!src) return <p className="muted">Drawing…</p>
  return (
    <figure className="media drawing">
      <img src={src} alt="Excalidraw drawing" />
    </figure>
  )
}

/** A draw.io diagram, shown with draw.io's own viewer, in a sandbox. */
export function DrawioView({ source }: { source: string }) {
  const config = { xml: source, toolbar: 'zoom pages layers', nav: true, resize: true, lightbox: false, 'auto-fit': true, center: true }
  const body = `<div id="diagram"></div>
<script>
window.addEventListener('DOMContentLoaded', function () {
  var div = document.getElementById('diagram');
  div.className = 'mxgraph';
  div.setAttribute('data-mxgraph', ${jsonForScript(JSON.stringify(config))});
  GraphViewer.processElements();
})
</script>`
  return <SandboxFrame title="draw.io diagram" scripts={['/vendor/drawio/viewer-static.min.js']} body={body} height="70vh" />
}
