// @vitest-environment jsdom
import DOMPurify from 'dompurify'
import { describe, expect, it } from 'vitest'
import { cleanSvg } from './diagrams'
import { toSafeHtml } from './render'

describe('what a page author writes cannot drive the app', () => {
  it('drops data-* attributes from raw HTML, keeping the renderer’s own', () => {
    const html = toSafeHtml('<span data-pin-edit="0" data-pin=\'{"title":"x"}\'>Update pin</span>\n\n<a href="https://evil.example" data-internal>x</a>\n\n## Heading\n\n```mermaid\ngraph TD\n```\n')
    expect(html).not.toContain('data-pin')
    expect(html).not.toContain('data-internal')
    expect(html).toContain('data-md-heading')
    expect(html).toContain('data-lang="mermaid"')
  })

  it('cleans a Mermaid drawing but keeps its labels, styles and markers', () => {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" id="d1" onload="alert(1)">
      <style>#d1 .node{fill:#eee} #d1 .x{background:url(https://evil.example/t.png)} #d1 .m{marker-end:url(#arrow)}</style>
      <script>alert(2)</script>
      <defs><marker id="arrow"><path d="M0,0 L1,1"/></marker></defs>
      <g class="node" style="background-image:url('https://evil.example/u')"><rect width="10" height="10"/>
        <foreignObject width="50" height="20"><div xmlns="http://www.w3.org/1999/xhtml"><span class="nodeLabel">Start</span><img src=x onerror="alert(3)"></div></foreignObject>
      </g>
      <path marker-end="url(#arrow)" d="M0,0 L5,5"/>
      <a href="javascript:alert(4)"><text>link</text></a>
    </svg>`
    const out = cleanSvg(svg, DOMPurify)
    expect(out).not.toMatch(/onload|onerror|<script|javascript:|evil\.example/)
    expect(out).toContain('Start')
    expect(out).toContain('foreignObject')
    expect(out).toContain('fill:#eee')
    expect(out).toContain('url(#arrow)')
    expect(out).toContain('marker-end="url(#arrow)"')
  })
})
