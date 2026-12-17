import { describe, expect, it } from 'vitest'
import { figmaRef, latestLink, parsePin } from './designpin'

describe('pinned designs', () => {
  it('reads a pin block', () => {
    const pin = parsePin(
      'title: Checkout – payment step\nversion: Checkout v3\nlink: https://www.figma.com/design/AbCdEfGhIjKl/C?version-id=9\nframes:\n  - name: Form\n    image: designs/x/form.png\n  - name: Errors\nout_of_scope: Saved cards\n',
    )
    expect(pin).toEqual({
      title: 'Checkout – payment step',
      version: 'Checkout v3',
      link: 'https://www.figma.com/design/AbCdEfGhIjKl/C?version-id=9',
      frames: [{ name: 'Form', image: 'designs/x/form.png' }, { name: 'Errors', image: undefined }],
      out_of_scope: 'Saved cards',
      notes: undefined,
    })
    expect(parsePin('- a list')).toBeNull()
    expect(parsePin('title: [unclosed')).toBeNull()
  })

  it('reads Figma links in their many forms', () => {
    expect(figmaRef('https://www.figma.com/design/AbCdEfGhIjKl/Name?node-id=12-34&version-id=5678&t=x')).toEqual({ file: 'AbCdEfGhIjKl', node: '12:34', version: '5678' })
    expect(figmaRef('https://figma.com/file/AbCdEfGhIjKl/branch/ZyXwVuTsRqPo/Name')).toEqual({ file: 'AbCdEfGhIjKl', branch: 'ZyXwVuTsRqPo' })
    expect(figmaRef('https://www.figma.com/make/W62Gv7DrNOfBCesMQ3j0Hz/Notification-Configuration---V2.2?p=f&t=x')).toEqual({ file: 'W62Gv7DrNOfBCesMQ3j0Hz' })
    expect(figmaRef('https://example.com/design/AbCdEfGhIjKl')).toBeNull()
    expect(figmaRef('https://www.figma.com/community/file/123')).toBeNull()
    expect(figmaRef('not a link')).toBeNull()
  })

  it('drops the version for the latest design', () => {
    expect(latestLink('https://www.figma.com/design/AbCdEfGhIjKl/N?node-id=1-2&version-id=9')).toBe('https://www.figma.com/design/AbCdEfGhIjKl/N?node-id=1-2')
  })
})
