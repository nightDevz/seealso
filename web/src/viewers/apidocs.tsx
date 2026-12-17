// API descriptions: OpenAPI (and Swagger 2), AsyncAPI and Protobuf files are
// shown as a reference people can read, with the source below.
import { useEffect, useMemo, useState } from 'react'
// The packages' self-contained browser builds, which they do not export by
// name; each runs inside a sandboxed frame.
import scalarUrl from '../../node_modules/@scalar/api-reference/dist/browser/standalone.js?url'
import asyncapiUrl from '../../node_modules/@asyncapi/react-component/browser/standalone/index.js?url'
import asyncapiCss from '../../node_modules/@asyncapi/react-component/styles/default.min.css?url'
import { jsonForScript, SandboxFrame } from './frame'

export type ApiKind = 'openapi' | 'asyncapi' | 'protobuf'

export const apiKindNames: Record<ApiKind, string> = { openapi: 'OpenAPI', asyncapi: 'AsyncAPI', protobuf: 'Protobuf' }

/**
 * Says whether a file is an API description, by its ending and its first
 * keys: `openapi:` or `swagger:`, `asyncapi:`. Only the top of the file is
 * looked at, so this is cheap enough to run on every text file.
 */
export function apiKindOf(path: string, content: string | null): ApiKind | null {
  if (content === null) return null
  const ext = path.slice(path.lastIndexOf('.') + 1).toLowerCase()
  if (ext === 'proto') return 'protobuf'
  if (!['yaml', 'yml', 'json'].includes(ext)) return null
  const head = content.slice(0, 4000)
  if (/^\s*["']?(openapi|swagger)["']?\s*:/m.test(head)) return 'openapi'
  if (/^\s*["']?asyncapi["']?\s*:/m.test(head)) return 'asyncapi'
  return null
}

/**
 * The origins of the servers an OpenAPI description lists: the only places
 * the reference's "try it" may send requests to.
 */
export function apiServerOrigins(spec: unknown): string[] {
  const origins = new Set<string>()
  const add = (url: unknown) => {
    if (typeof url !== 'string') return
    try {
      const u = new URL(url.replace(/\{[^}]*\}/g, 'x'))
      if (u.protocol === 'https:' || u.protocol === 'http:') origins.add(u.origin)
    } catch {
      // a relative or templated address: nothing to allow
    }
  }
  const doc = (spec ?? {}) as { servers?: { url?: unknown }[]; host?: unknown; schemes?: unknown }
  for (const server of Array.isArray(doc.servers) ? doc.servers : []) add(server?.url)
  if (typeof doc.host === 'string') {
    const schemes = Array.isArray(doc.schemes) ? doc.schemes : ['https']
    for (const scheme of schemes) add(`${scheme}://${doc.host}`)
  }
  return [...origins]
}

/** Scalar's API reference, from the description's text. */
export function OpenApiView({ source }: { source: string }) {
  const [origins, setOrigins] = useState<string[] | null>(null)
  useEffect(() => {
    import('yaml').then(
      ({ parse }) => {
        try {
          setOrigins(apiServerOrigins(parse(source)))
        } catch {
          setOrigins([])
        }
      },
      () => setOrigins([]),
    )
  }, [source])
  if (!origins) return null
  const body = `<div id="app"></div>
<script>
window.addEventListener('DOMContentLoaded', function () {
  Scalar.createApiReference('#app', {
    content: ${jsonForScript(source)},
    withDefaultFonts: false,
    hideDarkModeToggle: true,
    forceDarkModeState: 'light',
    telemetry: false,
  })
})
</script>`
  return <SandboxFrame title="API reference" scripts={[scalarUrl]} body={body} connect={origins.length ? origins.join(' ') : "'none'"} />
}

/** The AsyncAPI viewer, from the description's text. */
export function AsyncApiView({ source }: { source: string }) {
  const body = `<div id="app"></div>
<script>
window.addEventListener('DOMContentLoaded', function () {
  AsyncApiStandalone.render({ schema: ${jsonForScript(source)}, config: { show: { sidebar: true } } }, document.getElementById('app'))
})
</script>`
  return <SandboxFrame title="AsyncAPI reference" scripts={[asyncapiUrl]} styles={[asyncapiCss]} body={body} allowEval />
}

// ---- Protobuf -------------------------------------------------------------------

interface ProtoField {
  name: string
  type: string
  id: number
  repeated: boolean
  map?: string
  comment: string | null
}
interface ProtoMessage {
  kind: 'message'
  fullName: string
  name: string
  comment: string | null
  fields: ProtoField[]
}
interface ProtoEnum {
  kind: 'enum'
  fullName: string
  name: string
  comment: string | null
  values: { name: string; id: number; comment: string | null }[]
}
interface ProtoService {
  kind: 'service'
  fullName: string
  name: string
  comment: string | null
  methods: { name: string; request: string; response: string; requestStream: boolean; responseStream: boolean; comment: string | null }[]
}
type ProtoItem = ProtoMessage | ProtoEnum | ProtoService

async function parseProto(source: string): Promise<{ pkg: string; items: ProtoItem[] }> {
  const protobuf = await import('protobufjs')
  const { root, package: pkg } = protobuf.parse(source, { keepCase: true, alternateCommentMode: true })
  const items: ProtoItem[] = []
  const strip = (name: string) => name.replace(/^\./, '')
  const walk = (ns: InstanceType<typeof protobuf.Namespace>) => {
    for (const obj of ns.nestedArray) {
      if (obj instanceof protobuf.Type) {
        items.push({
          kind: 'message',
          fullName: strip(obj.fullName),
          name: obj.name,
          comment: obj.comment,
          fields: obj.fieldsArray.map(f => ({
            name: f.name,
            type: f.type,
            id: f.id,
            repeated: f.repeated,
            map: f instanceof protobuf.MapField ? f.keyType : undefined,
            comment: f.comment,
          })),
        })
      } else if (obj instanceof protobuf.Enum) {
        items.push({
          kind: 'enum',
          fullName: strip(obj.fullName),
          name: obj.name,
          comment: obj.comment,
          values: Object.entries(obj.values).map(([name, id]) => ({ name, id, comment: obj.comments[name] ?? null })),
        })
      } else if (obj instanceof protobuf.Service) {
        items.push({
          kind: 'service',
          fullName: strip(obj.fullName),
          name: obj.name,
          comment: obj.comment,
          methods: obj.methodsArray.map(m => ({
            name: m.name,
            request: m.requestType,
            response: m.responseType,
            requestStream: !!m.requestStream,
            responseStream: !!m.responseStream,
            comment: m.comment,
          })),
        })
      }
      if (obj instanceof protobuf.Namespace) walk(obj)
    }
  }
  walk(root)
  // Services first: they are what a reader comes for.
  const rank = { service: 0, message: 1, enum: 2 }
  items.sort((a, b) => rank[a.kind] - rank[b.kind])
  return { pkg: pkg ?? '', items }
}

const anchor = (fullName: string) => `proto-${fullName.replace(/[^A-Za-z0-9_.]/g, '')}`

export function ProtobufView({ source }: { source: string }) {
  const [parsed, setParsed] = useState<{ pkg: string; items: ProtoItem[] } | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let cancelled = false
    parseProto(source).then(
      p => !cancelled && setParsed(p),
      e => !cancelled && setError(e instanceof Error ? e.message : String(e)),
    )
    return () => {
      cancelled = true
    }
  }, [source])
  const known = useMemo(() => new Map((parsed?.items ?? []).map(i => [i.name, i.fullName])), [parsed])

  if (error) return <p className="form-error">This Protobuf file could not be read: {error}</p>
  if (!parsed) return <p className="muted">Reading the Protobuf definitions…</p>

  // A type defined in this file links to its definition.
  const typeRef = (type: string) => {
    const short = type.replace(/^\./, '').split('.').pop()!
    const target = known.get(short)
    return target ? <a href={`#${anchor(target)}`}>{type}</a> : <span>{type}</span>
  }
  const comment = (text: string | null) => (text ? <p className="proto-comment">{text}</p> : null)

  return (
    <div className="proto">
      {parsed.pkg && (
        <p className="muted">
          Package <code>{parsed.pkg}</code>
        </p>
      )}
      {parsed.items.length === 0 && <p className="muted">This file defines no services, messages or enums.</p>}
      {parsed.items.map(item => (
        <section key={item.fullName} id={anchor(item.fullName)} className={`proto-item proto-${item.kind}`}>
          <h2>
            <span className="tag">{item.kind}</span> {item.name}
          </h2>
          {comment(item.comment)}
          {item.kind === 'service' && (
            <table>
              <thead>
                <tr>
                  <th>Method</th>
                  <th>Request</th>
                  <th>Response</th>
                  <th>Description</th>
                </tr>
              </thead>
              <tbody>
                {item.methods.map(m => (
                  <tr key={m.name}>
                    <td>
                      <code>{m.name}</code>
                    </td>
                    <td>
                      {m.requestStream && 'stream '}
                      {typeRef(m.request)}
                    </td>
                    <td>
                      {m.responseStream && 'stream '}
                      {typeRef(m.response)}
                    </td>
                    <td>{m.comment}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {item.kind === 'message' && item.fields.length > 0 && (
            <table>
              <thead>
                <tr>
                  <th>Field</th>
                  <th>Type</th>
                  <th>Number</th>
                  <th>Description</th>
                </tr>
              </thead>
              <tbody>
                {item.fields.map(f => (
                  <tr key={f.name}>
                    <td>
                      <code>{f.name}</code>
                    </td>
                    <td>
                      {f.map ? <>map&lt;{f.map}, {typeRef(f.type)}&gt;</> : <>{f.repeated && 'repeated '}{typeRef(f.type)}</>}
                    </td>
                    <td>{f.id}</td>
                    <td>{f.comment}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          {item.kind === 'enum' && (
            <table>
              <thead>
                <tr>
                  <th>Value</th>
                  <th>Number</th>
                  <th>Description</th>
                </tr>
              </thead>
              <tbody>
                {item.values.map(v => (
                  <tr key={v.name}>
                    <td>
                      <code>{v.name}</code>
                    </td>
                    <td>{v.id}</td>
                    <td>{v.comment}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      ))}
    </div>
  )
}
