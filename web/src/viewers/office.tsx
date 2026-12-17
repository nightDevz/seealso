// Previews of PDF, Word and spreadsheet files, made in the browser. Word and
// spreadsheets are converted, so their layout is simplified; the download
// button gives the original.
import { useEffect, useRef, useState, type ReactNode } from 'react'
import DOMPurify from 'dompurify'
import pdfWorker from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

async function fetchBytes(url: string): Promise<ArrayBuffer> {
  const res = await fetch(url, { credentials: 'same-origin' })
  if (!res.ok) throw new Error(`the file could not be loaded (${res.status})`)
  return res.arrayBuffer()
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** Which preview a file gets, by its ending. */
export type OfficeKind = 'pdf' | 'word' | 'sheet' | 'none'
export function officeKindOf(path: string): OfficeKind {
  const ext = path.slice(path.lastIndexOf('.') + 1).toLowerCase()
  if (ext === 'pdf') return 'pdf'
  if (ext === 'docx') return 'word'
  if (['xlsx', 'xls', 'ods', 'csv', 'tsv'].includes(ext)) return 'sheet'
  return 'none'
}

function Note({ children }: { children: ReactNode }) {
  return <p className="preview-note">{children}</p>
}

// ---- PDF ------------------------------------------------------------------------

type PdfDocument = import('pdfjs-dist').PDFDocumentProxy

/** Every page of a PDF, each drawn when it comes near the screen. */
export function PdfView({ url }: { url: string }) {
  const holder = useRef<HTMLDivElement>(null)
  const [pdf, setPdf] = useState<PdfDocument | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let cancelled = false
    let task: { destroy(): Promise<void> } | null = null
    ;(async () => {
      const pdfjs = await import('pdfjs-dist')
      pdfjs.GlobalWorkerOptions.workerSrc = pdfWorker
      const data = await fetchBytes(url)
      if (cancelled) return
      const loading = pdfjs.getDocument({ data })
      task = loading
      const loaded = await loading.promise
      if (!cancelled) setPdf(loaded)
    })().catch(e => !cancelled && setError(message(e)))
    return () => {
      cancelled = true
      task?.destroy()
      setPdf(null)
    }
  }, [url])

  useEffect(() => {
    if (!pdf || !holder.current) return
    const observer = new IntersectionObserver(
      entries => {
        for (const entry of entries) {
          if (!entry.isIntersecting) continue
          observer.unobserve(entry.target)
          const canvas = entry.target as HTMLCanvasElement
          pdf
            .getPage(Number(canvas.dataset.page))
            .then(page => {
              const width = Math.min(holder.current?.clientWidth || 800, 900)
              const unscaled = page.getViewport({ scale: 1 })
              const scale = width / unscaled.width
              const viewport = page.getViewport({ scale: scale * devicePixelRatio })
              canvas.width = viewport.width
              canvas.height = viewport.height
              canvas.style.width = `${Math.floor(unscaled.width * scale)}px`
              canvas.style.aspectRatio = `${unscaled.width} / ${unscaled.height}`
              return page.render({ canvas, viewport }).promise
            })
            .then(() => canvas.classList.add('drawn'))
            .catch(() => {})
        }
      },
      { rootMargin: '800px' },
    )
    holder.current.querySelectorAll('canvas').forEach(c => observer.observe(c))
    return () => observer.disconnect()
  }, [pdf])

  if (error) return <p className="form-error">This PDF could not be shown: {error}</p>
  if (!pdf) return <p className="muted">Opening the PDF…</p>
  return (
    <div ref={holder} className="pdf-pages">
      <p className="preview-note">
        {pdf.numPages} {pdf.numPages === 1 ? 'page' : 'pages'}
      </p>
      {Array.from({ length: pdf.numPages }, (_, i) => (
        <canvas key={i} data-page={i + 1} className="pdf-page" aria-label={`Page ${i + 1}`} />
      ))}
    </div>
  )
}

// ---- Word -----------------------------------------------------------------------

export function WordView({ url }: { url: string }) {
  const [html, setHtml] = useState<string | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    ;(async () => {
      const mammoth = (await import('mammoth')).default
      const result = await mammoth.convertToHtml({ arrayBuffer: await fetchBytes(url) })
      // The document's HTML is shown inside this page, so it is cleaned first.
      const clean = DOMPurify.sanitize(result.value, { USE_PROFILES: { html: true }, FORBID_ATTR: ['style', 'class'], FORBID_TAGS: ['form', 'input', 'button'] })
      if (!cancelled) setHtml(clean)
    })().catch(e => !cancelled && setError(message(e)))
    return () => {
      cancelled = true
    }
  }, [url])
  if (error) return <p className="form-error">This Word document could not be shown: {error}</p>
  if (html === null) return <p className="muted">Opening the document…</p>
  return (
    <>
      <Note>A preview: fonts, page layout, comments and tracked changes are left out. Download the file for the original.</Note>
      <div className="prose office-doc" dangerouslySetInnerHTML={{ __html: html }} />
    </>
  )
}

// ---- spreadsheets ---------------------------------------------------------------

const maxRows = 1000
const maxColumns = 60

interface Sheet {
  name: string
  rows: string[][]
  totalRows: number
  totalColumns: number
}

const columnName = (n: number) => {
  let s = ''
  for (n++; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s
  return s
}

export function SheetView({ url, text }: { url: string; text?: string | null }) {
  const [sheets, setSheets] = useState<Sheet[] | null>(null)
  const [current, setCurrent] = useState(0)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    ;(async () => {
      const XLSX = await import('xlsx')
      const book = text != null ? XLSX.read(text, { type: 'string', raw: true }) : XLSX.read(await fetchBytes(url), { type: 'array', cellDates: true })
      const out = book.SheetNames.map(name => {
        const all = XLSX.utils.sheet_to_json<unknown[]>(book.Sheets[name], { header: 1, raw: false, defval: '', blankrows: false })
        const totalColumns = all.reduce((n, row) => Math.max(n, row.length), 0)
        return {
          name,
          rows: all.slice(0, maxRows).map(row => row.slice(0, maxColumns).map(cell => String(cell ?? ''))),
          totalRows: all.length,
          totalColumns,
        }
      })
      if (!cancelled) setSheets(out)
    })().catch(e => !cancelled && setError(message(e)))
    return () => {
      cancelled = true
    }
  }, [url, text])
  if (error) return <p className="form-error">This spreadsheet could not be shown: {error}</p>
  if (!sheets) return <p className="muted">Opening the spreadsheet…</p>
  const sheet = sheets[current]
  if (!sheet) return <p className="muted">This spreadsheet has no sheets.</p>
  const width = Math.min(sheet.totalColumns, maxColumns)
  return (
    <div className="sheet">
      {sheets.length > 1 && (
        <div className="segmented sheet-tabs" role="tablist" aria-label="Sheets">
          {sheets.map((s, i) => (
            <button key={s.name} type="button" role="tab" aria-selected={i === current} aria-pressed={i === current} onClick={() => setCurrent(i)}>
              {s.name}
            </button>
          ))}
        </div>
      )}
      {(sheet.totalRows > maxRows || sheet.totalColumns > maxColumns) && (
        <Note>
          Showing the first {Math.min(sheet.totalRows, maxRows)} of {sheet.totalRows} rows and {width} of {sheet.totalColumns} columns. Download the file for all of it.
        </Note>
      )}
      <div className="sheet-scroll">
        <table>
          <thead>
            <tr>
              <th />
              {Array.from({ length: width }, (_, c) => (
                <th key={c}>{columnName(c)}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {sheet.rows.map((row, r) => (
              <tr key={r}>
                <th>{r + 1}</th>
                {Array.from({ length: width }, (_, c) => (
                  <td key={c}>{row[c] ?? ''}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {sheet.rows.length === 0 && <p className="muted">This sheet is empty.</p>}
    </div>
  )
}
