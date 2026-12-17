// Chooses how a file that is not a page is shown. The viewers' libraries
// (pdf.js, mammoth, SheetJS, Excalidraw, protobuf.js) are loaded only when a
// file of their kind is opened, so reading pages stays light.
import type { ReactNode } from 'react'
import { Download } from 'lucide-react'
import type { FileInfo } from '../api'
import { formatSize } from '../components/ui'
import { basename } from '../paths'
import { apiKindNames, apiKindOf, AsyncApiView, OpenApiView, ProtobufView } from './apidocs'
import { drawingKindOf, DrawioView, ExcalidrawView } from './drawings'
import { officeKindOf, PdfView, SheetView, WordView } from './office'
import { artifactKindOf } from './artifact'
import { ArtifactView } from './artifacts'

/**
 * What a file shows above its source, if anything: a preview, a reference or
 * a drawing. Returns null for files that are shown as text only.
 */
export function filePreview(file: FileInfo, raw: string): { label: string; view: ReactNode; showSource: boolean } | null {
  const office = officeKindOf(file.path)
  if (office === 'pdf') return { label: 'PDF', view: <PdfView url={raw} />, showSource: false }
  if (office === 'word') return { label: 'Word', view: <WordView url={raw} />, showSource: false }
  if (office === 'sheet') return { label: 'Spreadsheet', view: <SheetView url={raw} text={file.content} />, showSource: false }
  if (file.content === null) return null

  const api = apiKindOf(file.path, file.content)
  if (api === 'openapi') return { label: apiKindNames[api], view: <OpenApiView source={file.content} />, showSource: true }
  if (api === 'asyncapi') return { label: apiKindNames[api], view: <AsyncApiView source={file.content} />, showSource: true }
  if (api === 'protobuf') return { label: apiKindNames[api], view: <ProtobufView source={file.content} />, showSource: true }

  const drawing = drawingKindOf(file.path)
  if (drawing === 'excalidraw') return { label: 'Excalidraw', view: <ExcalidrawView source={file.content} />, showSource: false }
  if (drawing === 'drawio') return { label: 'draw.io', view: <DrawioView source={file.content} />, showSource: false }

  const artifact = artifactKindOf(file.path, file.content)
  if (artifact) return { label: artifact === 'react' ? 'React artifact' : 'HTML artifact', view: <ArtifactView kind={artifact} source={file.content} path={file.path} commit={file.commit} author={file.last_change?.author} />, showSource: true }
  return null
}

/** For files that cannot be shown: what they are, and a download. */
export function FileCard({ file, download }: { file: FileInfo; download: string }) {
  const ext = file.path.slice(file.path.lastIndexOf('.') + 1).toLowerCase()
  const why =
    ext === 'pptx' || ext === 'ppt' || ext === 'key'
      ? 'Presentations cannot be previewed here; their text is searchable.'
      : ext === 'doc'
        ? 'Old Word files (.doc) cannot be previewed here. Saved as .docx, they can.'
        : 'This kind of file cannot be shown here.'
  return (
    <div className="file-card">
      <h1 className="file-title">{basename(file.path)}</h1>
      <p className="muted">
        {formatSize(file.size)} · {why}
      </p>
      <a href={download} className="button">
        <Download size={15} /> Download
      </a>
    </div>
  )
}
