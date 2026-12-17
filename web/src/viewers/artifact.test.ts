import { describe, expect, it } from 'vitest'
import { artifactKindOf, artifactPolicy, compileReact, exposeDefault, htmlArtifact, importsOf, moduleUrl, reactArtifact } from './artifact'

const origin = 'https://docs.example.com'

describe('artifacts', () => {
  it('knows an artifact by its name, and a component by its default export', () => {
    expect(artifactKindOf('poc/app.html', '<p>x</p>')).toBe('html')
    expect(artifactKindOf('poc/App.jsx', 'export default function App() {}')).toBe('react')
    expect(artifactKindOf('src/util.tsx', 'export const x = 1')).toBeNull()
    expect(artifactKindOf('readme.md', '# x')).toBeNull()
    expect(artifactKindOf('app.html', null)).toBeNull()
  })

  it('puts its policy first in an HTML page', () => {
    const doc = htmlArtifact('<!DOCTYPE html><html lang="en"><head><title>x</title><script>1</script></head><body></body></html>', origin)
    expect(doc.indexOf('Content-Security-Policy')).toBeLessThan(doc.indexOf('<title>'))
    expect(doc.startsWith('<!DOCTYPE html><html lang="en"><head><meta http-equiv')).toBe(true)
    const bare = htmlArtifact('<h1>Hi</h1><script>go()</script>', origin)
    expect(bare).toMatch(/^<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy"/)
    expect(bare).toContain('<body><h1>Hi</h1>')
  })

  it('lets an artifact fetch only from the CDNs', () => {
    const p = artifactPolicy(origin)
    expect(p).toContain("default-src 'none'")
    expect(p).toMatch(/connect-src https:\/\/cdnjs[^;]*esm\.sh[^;]*$/)
    expect(p).not.toMatch(/connect-src[^;]*\s(https:|\*)(\s|;|$)/)
    // Pictures and media only from this server and the CDNs: no way to send data out in an image's address.
    expect(p).toMatch(/img-src data: blob: https:\/\/docs\.example\.com https:\/\/cdnjs/)
    expect(p).not.toMatch(/(img|media)-src[^;]*\shttps:(\s|;|$)/)
    expect(htmlArtifact('<p>x</p>', origin)).toContain("'RTCPeerConnection'")
  })

  it('finds where each import comes from', () => {
    expect(moduleUrl('react', origin)).toBe('https://esm.sh/react@18.3.1')
    expect(moduleUrl('react/jsx-runtime', origin)).toBe('https://esm.sh/react@18.3.1/jsx-runtime')
    expect(moduleUrl('react-dom/client', origin)).toBe('https://esm.sh/react-dom@18.3.1/client?external=react')
    expect(moduleUrl('lucide-react', origin)).toBe('https://esm.sh/lucide-react?external=react,react-dom')
    expect(moduleUrl('@/components/ui/card', origin)).toBe(`${origin}/vendor/artifact-ui.js`)
    expect(moduleUrl('./local', origin)).toBeNull()
    expect(importsOf(`import a from "x"\nimport { b } from 'y/z'\nimport "side"\nconst c = await import('d')`)).toEqual(['x', 'y/z', 'side', 'd'])
  })

  it('exposes the default export', () => {
    expect(exposeDefault('export default function App() { return 1 }')).toBe('function App() { return 1 }\nwindow.__artifact = App;')
    expect(exposeDefault('const A = () => 1\nexport default A;')).toBe('const A = () => 1\nwindow.__artifact = A;')
    expect(exposeDefault('export const x = 1\nexport { y }\nexport default () => x')).toBe('const x = 1\nwindow.__artifact = () => x')
  })

  it('compiles a TypeScript React component and makes a page that shows it', async () => {
    const src = `import { useState } from 'react'\nimport { Heart } from 'lucide-react'\nimport { Card } from '@/components/ui/card'\ntype P = { n?: number }\nexport default function App({ n = 1 }: P) {\n  const [c, set] = useState(n)\n  return <Card><button onClick={() => set(c + 1)}><Heart /> {c}</button></Card>\n}\n`
    const code = await compileReact(src, 'App.tsx')
    expect(code).not.toContain('type P')
    expect(code).toContain('window.__artifact = App;')
    const page = reactArtifact(code, origin)
    const map = JSON.parse(page.match(/<script type="importmap">(.*?)<\/script>/s)![1])
    expect(map.imports['lucide-react']).toBe('https://esm.sh/lucide-react?external=react,react-dom')
    expect(map.imports['react/jsx-runtime']).toBe('https://esm.sh/react@18.3.1/jsx-runtime')
    expect(map.imports['@/components/ui/card']).toBe(`${origin}/vendor/artifact-ui.js`)
  })

  it('keeps a component from ending its script early', () => {
    expect(reactArtifact('const s = "</script><b>"', origin)).toContain('const s = "<\\/script><b>"')
  })
})
