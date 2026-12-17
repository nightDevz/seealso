// Small files of every kind the app previews, made when the smoke test runs
// so that none are checked in. The video needs ffmpeg.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import JSZip from 'jszip'
import * as XLSX from 'xlsx'

/** A two-page PDF, written by hand: each object's offset goes in the table at the end. */
function pdf() {
  const page = (text, content) => [
    `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents ${content} 0 R >>`,
    (() => {
      const stream = `BT /F1 28 Tf 72 760 Td (${text}) Tj ET`
      return `<< /Length ${stream.length} >>\nstream\n${stream}\nendstream`
    })(),
  ]
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [4 0 R 6 0 R] /Count 2 >>',
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
    ...page('First page of the report', 5),
    ...page('Second page', 7),
  ]
  let out = '%PDF-1.4\n'
  const offsets = []
  objects.forEach((body, i) => {
    offsets.push(out.length)
    out += `${i + 1} 0 obj\n${body}\nendobj\n`
  })
  const xref = out.length
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n${offsets.map(o => `${String(o).padStart(10, '0')} 00000 n \n`).join('')}`
  out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`
  return Buffer.from(out, 'latin1').toString('base64')
}

/** The smallest Word document with a heading style, so the heading shows as one. */
async function docx() {
  const zip = new JSZip()
  zip.file(
    '[Content_Types].xml',
    `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`,
  )
  zip.file(
    '_rels/.rels',
    `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
  )
  zip.file(
    'word/_rels/document.xml.rels',
    `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
  )
  zip.file(
    'word/styles.xml',
    `<?xml version="1.0" encoding="UTF-8"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style></w:styles>`,
  )
  zip.file(
    'word/document.xml',
    `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Meeting notes</w:t></w:r></w:p><w:p><w:r><w:t>Decisions were made.</w:t></w:r></w:p></w:body></w:document>`,
  )
  return zip.generateAsync({ type: 'base64' })
}

function xlsx() {
  const book = XLSX.utils.book_new()
  XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([['Item', 'Cost'], ['Travel', 1200], ['Hardware', 800]]), 'Costs')
  XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([['Total', 2000]]), 'Summary')
  return XLSX.write(book, { type: 'base64', bookType: 'xlsx' })
}

/** Two seconds of test pattern, H.264 in MP4, with the index at the front. */
function video() {
  const dir = mkdtempSync(join(tmpdir(), 'seealso-video-'))
  try {
    const file = join(dir, 'demo.mp4')
    execFileSync('ffmpeg', ['-loglevel', 'error', '-f', 'lavfi', '-i', 'testsrc=duration=2:size=320x240:rate=15', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', file])
    return readFileSync(file)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

const openapi = `openapi: 3.1.0
info:
  title: Pet store
  version: 1.0.0
servers:
  - url: https://pets.example.com/v1
paths:
  /pets:
    get:
      summary: List all pets
      operationId: listPets
      responses:
        '200':
          description: The pets
`

const asyncapi = `asyncapi: 2.6.0
info:
  title: Account events
  version: 1.0.0
channels:
  user/signedup:
    subscribe:
      message:
        payload:
          type: object
          properties:
            email:
              type: string
`

const proto = `syntax = "proto3";

package pets.v1;

// Keeps track of pets.
service PetStore {
  // Lists every pet.
  rpc ListPets(ListPetsRequest) returns (ListPetsResponse);
}

message ListPetsRequest {
  int32 page_size = 1;
}

message ListPetsResponse {
  repeated Pet pets = 1;
}

// A pet.
message Pet {
  string name = 1;
  Kind kind = 2;
}

enum Kind {
  KIND_UNSPECIFIED = 0;
  KIND_CAT = 1;
}
`

const excalidraw = JSON.stringify({
  type: 'excalidraw',
  version: 2,
  elements: [
    { id: 'box', type: 'rectangle', x: 0, y: 0, width: 220, height: 110, strokeColor: '#1e1e1e', backgroundColor: '#a5d8ff', fillStyle: 'solid' },
    { id: 'label', type: 'text', x: 40, y: 40, width: 140, height: 25, text: 'Hello, drawing', fontSize: 20 },
  ],
  appState: { viewBackgroundColor: '#ffffff' },
  files: {},
})

const drawio = `<mxfile><diagram id="d" name="Page-1"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>
<mxCell id="a" value="Web" style="rounded=1;whiteSpace=wrap;" vertex="1" parent="1"><mxGeometry x="20" y="20" width="120" height="60" as="geometry"/></mxCell>
<mxCell id="b" value="API" style="rounded=1;whiteSpace=wrap;" vertex="1" parent="1"><mxGeometry x="220" y="20" width="120" height="60" as="geometry"/></mxCell>
<mxCell id="e" edge="1" parent="1" source="a" target="b"><mxGeometry relative="1" as="geometry"/></mxCell>
</root></mxGraphModel></diagram></mxfile>
`

export async function makeFixtures() {
  return { pdf: pdf(), docx: await docx(), xlsx: xlsx(), video: video(), openapi, asyncapi, proto, excalidraw, drawio }
}
