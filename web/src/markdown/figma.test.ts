// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { embedFigma, figmaEmbedUrl } from './figma'

describe('figmaEmbedUrl', () => {
  it('turns Figma links into the embed viewer', () => {
    expect(figmaEmbedUrl('https://www.figma.com/design/AbC123/Checkout-flow?node-id=12-34&t=xyz')).toBe(
      'https://embed.figma.com/design/AbC123/Checkout-flow?node-id=12-34&embed-host=seealso',
    )
    expect(figmaEmbedUrl('https://www.figma.com/file/AbC123/Old')).toBe('https://embed.figma.com/design/AbC123/Old?embed-host=seealso')
    expect(figmaEmbedUrl('https://figma.com/proto/AbC123/Flow')).toBe('https://embed.figma.com/proto/AbC123/Flow?embed-host=seealso')
    expect(figmaEmbedUrl('https://www.figma.com/board/AbC123/Retro')).toBe('https://embed.figma.com/board/AbC123/Retro?embed-host=seealso')
  })
  it('leaves other links alone', () => {
    for (const href of ['https://www.figma.com/', 'https://www.figma.com/community/file/123', 'http://www.figma.com/design/AbC/x', 'https://evil.com/design/AbC/x', 'https://figma.com.evil.com/design/AbC/x', 'guides/a.md', 'https://www.figma.com/design/a%22b/x']) {
      expect(figmaEmbedUrl(href), href).toBeNull()
    }
  })
})

describe('embedFigma', () => {
  it('embeds a link on a line of its own, not one in a sentence', () => {
    const root = document.createElement('div')
    root.innerHTML =
      '<p><a href="https://www.figma.com/design/AbC123/Checkout">Checkout screens</a></p>' +
      '<p>See <a href="https://www.figma.com/design/AbC123/Checkout">the design</a> for details.</p>' +
      '<p><a href="https://www.figma.com/proto/Xyz9/Flow">https://www.figma.com/proto/Xyz9/Flow</a></p>'
    embedFigma(root)
    const frames = root.querySelectorAll('iframe')
    expect(frames.length).toBe(2)
    expect(frames[0].getAttribute('src')).toBe('https://embed.figma.com/design/AbC123/Checkout?embed-host=seealso')
    expect(root.querySelectorAll('figcaption')[0].textContent).toBe('Checkout screens · Open in Figma')
    expect(root.querySelectorAll('figcaption')[1].textContent).toBe('Figma prototype · Open in Figma')
    expect(root.querySelectorAll('p a').length).toBe(1)
  })
})
