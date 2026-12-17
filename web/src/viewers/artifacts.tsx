// Shows an artifact running (artifact.ts says how it is built and what it may reach).
import { useEffect, useRef, useState } from 'react'
import { Download, Maximize2, Monitor, Play, RotateCw, ShieldCheck, Smartphone } from 'lucide-react'
import { compileReact, htmlArtifact, reactArtifact, type ArtifactKind } from './artifact'
import { Frame } from './frame'

const widthKey = 'seealso.artifactWidth'

/** Remembers, for this tab, that the reader chose to run this version of a file. */
const ranKey = (path: string, commit: string) => `seealso.artifactRun:${path}@${commit}`

/**
 * showSource: the artifact is a block in a page, with no Source section of its own, so it shows its code below itself.
 * fileName: what its code is called when downloaded; a file's own Download button already gives its code.
 */
export function ArtifactView({
  kind,
  source,
  path,
  commit,
  author,
  showSource,
  fileName,
}: {
  kind: ArtifactKind
  source: string
  path: string
  commit: string
  author?: string
  showSource?: boolean
  fileName?: string
}) {
  const [running, setRunning] = useState(() => sessionStorage.getItem(ranKey(path, commit)) === '1')
  useEffect(() => setRunning(sessionStorage.getItem(ranKey(path, commit)) === '1'), [path, commit])
  const [doc, setDoc] = useState<string | null>(null)
  const [problem, setProblem] = useState('')
  const [phone, setPhone] = useState(() => localStorage.getItem(widthKey) === 'phone')
  const [run, setRun] = useState(0)
  const box = useRef<HTMLDivElement>(null)

  useEffect(() => {
    let current = true
    setProblem('')
    if (!running) return
    if (kind === 'html') setDoc(htmlArtifact(source, location.origin))
    else
      compileReact(source, path).then(
        code => current && setDoc(reactArtifact(code, location.origin)),
        e => {
          if (!current) return
          setDoc(null)
          setProblem(e instanceof Error ? e.message : String(e))
        },
      )
    return () => {
      current = false
    }
  }, [kind, source, path, running])

  const choose = (p: boolean) => {
    setPhone(p)
    localStorage.setItem(widthKey, p ? 'phone' : 'full')
  }

  if (!running) {
    return (
      <div className="artifact">
        <div className="artifact-gate">
          <ShieldCheck size={22} />
          <div>
            <strong>This {kind === 'react' ? 'React component' : 'HTML page'} runs code{author ? ` last changed by ${author}` : ''}.</strong>
            <p>
              It runs in a sandbox: it cannot see SeeAlso, your sign-in or other pages, and the usual ways of sending data elsewhere are blocked. Still, never type a
              password or anything private into it. Its code is under {showSource ? 'Code' : 'Source'} below.
            </p>
          </div>
          <button
            type="button"
            className="button primary"
            onClick={() => {
              sessionStorage.setItem(ranKey(path, commit), '1')
              setRunning(true)
            }}
          >
            <Play size={15} /> Run
          </button>
        </div>
        {showSource && <ArtifactCode source={source} />}
        <ArtifactDownloads kind={kind} source={source} path={path} fileName={fileName} />
      </div>
    )
  }

  return (
    <div className="artifact">
      <div className="artifact-bar">
        <span className="artifact-note">
          Sandboxed: it cannot see SeeAlso or your sign-in, and loads code only from {kind === 'react' ? 'esm.sh, Tailwind and a few other' : 'a few'} public CDNs.
          Do not type anything private into it.
        </span>
        <div className="artifact-tools" role="group" aria-label="Width">
          <button type="button" className={`button small${phone ? ' quiet' : ''}`} aria-pressed={!phone} onClick={() => choose(false)}>
            <Monitor size={14} /> Desktop
          </button>
          <button type="button" className={`button small${phone ? '' : ' quiet'}`} aria-pressed={phone} onClick={() => choose(true)}>
            <Smartphone size={14} /> Phone
          </button>
        </div>
        <button type="button" className="icon-button" title="Run again" aria-label="Run again" onClick={() => setRun(n => n + 1)}>
          <RotateCw size={15} />
        </button>
        <button type="button" className="icon-button" title="Full screen" aria-label="Full screen" onClick={() => box.current?.querySelector('iframe')?.requestFullscreen?.()}>
          <Maximize2 size={15} />
        </button>
      </div>
      {problem ? (
        <pre className="artifact-problem" role="alert">
          This {kind === 'react' ? 'component' : 'page'} could not be compiled:{'\n'}
          {problem}
        </pre>
      ) : (
        <div ref={box} className={`artifact-stage${phone ? ' phone' : ''}`}>
          {doc && <Frame key={`${run}:${doc}`} title={`${path} (artifact)`} doc={doc} height={phone ? '780px' : '75vh'} width={phone ? '390px' : '100%'} popups={false} />}
        </div>
      )}
      {showSource && <ArtifactCode source={source} />}
      <ArtifactDownloads kind={kind} source={source} path={path} fileName={fileName} />
    </div>
  )
}

const save = (name: string, text: string, type: string) => {
  const url = URL.createObjectURL(new Blob([text], { type }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/** Its code, and a React component also as a page that runs when opened in a browser. */
function ArtifactDownloads({ kind, source, path, fileName }: { kind: ArtifactKind; source: string; path: string; fileName?: string }) {
  const [problem, setProblem] = useState('')
  if (!fileName && kind === 'html') return null
  const stem = (fileName ?? path.split('/').pop() ?? 'artifact').replace(/\.[^.]+$/, '')
  const asPage = async () => {
    setProblem('')
    try {
      save(`${stem}.html`, reactArtifact(await compileReact(source, fileName ?? path), location.origin), 'text/html')
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e))
    }
  }
  return (
    <div className="artifact-downloads">
      {fileName && (
        <button type="button" className="button small quiet" onClick={() => save(fileName, source, 'text/plain')}>
          <Download size={14} /> Download {fileName.split('.').pop()}
        </button>
      )}
      {kind === 'react' && (
        <button type="button" className="button small quiet" onClick={asPage} title="A page that runs this component when opened in a browser, loading React and its packages from the CDNs">
          <Download size={14} /> Download as an HTML page
        </button>
      )}
      {problem && <span className="artifact-downloads-problem">It could not be compiled: {problem}</span>}
    </div>
  )
}

function ArtifactCode({ source }: { source: string }) {
  return (
    <details className="artifact-code">
      <summary>Code</summary>
      <pre>
        <code>{source}</code>
      </pre>
    </details>
  )
}
