// Pinned designs: a ```figma-pin block in a page records the part of a Figma
// design agreed for a piece of work, at a named version, with pictures of its
// frames kept next to the page. The pictures are the spec: Figma's version
// links open only for people who can edit the file. See
// internal/markdown/designpin.go.
import { parse } from 'yaml'
import type { DesignPin, FigmaRef } from '../api'
import { figmaEmbedUrl } from './figma'

export const pinLang = 'figma-pin'

const str = (v: unknown) => (typeof v === 'string' ? v.trim() : typeof v === 'number' ? String(v) : '')

/** Reads a pinned design's block; null if it is not one. */
export function parsePin(text: string): DesignPin | null {
  let data: unknown
  try {
    data = parse(text)
  } catch {
    return null
  }
  if (!data || typeof data !== 'object' || Array.isArray(data)) return null
  const d = data as Record<string, unknown>
  const frames = Array.isArray(d.frames)
    ? d.frames
        .filter((f): f is Record<string, unknown> => !!f && typeof f === 'object')
        .map(f => ({ name: str(f.name), image: str(f.image) || undefined }))
    : []
  return {
    title: str(d.title),
    version: str(d.version) || undefined,
    link: str(d.link) || undefined,
    frames,
    out_of_scope: str(d.out_of_scope) || undefined,
    notes: str(d.notes) || undefined,
  }
}

/** What a Figma link points at, or null if it is not a link to a Figma design. */
export function figmaRef(link: string): FigmaRef | null {
  let url: URL
  try {
    url = new URL(link.trim())
  } catch {
    return null
  }
  if (url.hostname !== 'figma.com' && url.hostname !== 'www.figma.com') return null
  const parts = url.pathname.split('/').filter(Boolean)
  if (!['design', 'file', 'proto', 'board', 'slides', 'deck', 'make'].includes(parts[0]) || !/^[A-Za-z0-9]{10,}$/.test(parts[1] ?? '')) return null
  const ref: FigmaRef = { file: parts[1] }
  if (parts[2] === 'branch' && /^[A-Za-z0-9]{10,}$/.test(parts[3] ?? '')) ref.branch = parts[3]
  const node = url.searchParams.get('node-id')
  if (node) ref.node = node.replace(/-/g, ':')
  const version = url.searchParams.get('version-id')
  if (version) ref.version = version
  return ref
}

/** The same link without its version: the design as it is now. */
export function latestLink(link: string): string {
  const url = new URL(link)
  url.searchParams.delete('version-id')
  return url.toString()
}

function el<K extends keyof HTMLElementTagNameMap>(tag: K, className?: string, text?: string): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag)
  if (className) e.className = className
  if (text !== undefined) e.textContent = text
  return e
}

function outLink(href: string, text: string) {
  const a = el('a', undefined, text)
  a.href = href
  a.target = '_blank'
  a.rel = 'noopener noreferrer'
  return a
}

export interface PinCardOptions {
  /** A picture's address, from its path relative to the page. */
  imageUrl(image: string): string | null
  /** Offer the live design beside the pinned one (Figma embeds are on). */
  live: boolean
  /** Offer to change the pin. */
  editable: boolean
}

/**
 * Draws a pinned design in place of its block. The edit button carries the
 * pin's number on the page in data-pin-edit, and the pin itself in data-pin.
 */
export function pinCard(pin: DesignPin, index: number, o: PinCardOptions): HTMLElement {
  const card = el('figure', 'design-pin')
  card.dataset.pinIndex = String(index)

  const head = el('header', 'design-pin-head')
  const titles = el('div', 'design-pin-titles')
  titles.append(el('span', 'design-pin-label', 'Pinned design'), el('strong', 'design-pin-title', pin.title || 'Untitled design'))
  const version = el('span', pin.version ? 'design-pin-version' : 'design-pin-version none', pin.version ? pin.version : 'No version named')
  version.title = pin.version ? 'The version of the design agreed for this work, as named in Figma' : 'Say which version of the design was agreed'
  titles.append(version)
  head.append(titles)
  if (o.editable) {
    const edit = el('button', 'button small', 'Update pin')
    edit.type = 'button'
    edit.dataset.pinEdit = String(index)
    edit.dataset.pin = JSON.stringify(pin)
    head.append(edit)
  }
  card.append(head)

  const frames = pin.frames ?? []
  if (frames.length) {
    const gallery = el('div', 'design-pin-frames')
    for (const frame of frames) {
      const src = frame.image ? o.imageUrl(frame.image) : null
      const item = el(src ? 'a' : 'div', 'design-pin-frame')
      if (src) {
        const a = item as HTMLAnchorElement
        a.href = src
        a.target = '_blank'
        a.rel = 'noopener'
        a.title = `Open the picture of “${frame.name}” at full size`
        const img = el('img')
        img.src = src
        img.alt = frame.name
        img.loading = 'lazy'
        item.append(img)
      } else {
        item.append(el('span', 'design-pin-missing', 'No picture'))
      }
      item.append(el('span', 'design-pin-frame-name', frame.name))
      gallery.append(item)
    }
    card.append(gallery)
  }

  if (pin.out_of_scope) {
    const scope = el('div', 'design-pin-scope')
    scope.append(el('strong', undefined, 'Not part of this work'), el('p', undefined, pin.out_of_scope))
    card.append(scope)
  }
  if (pin.notes) {
    const notes = el('div', 'design-pin-notes')
    notes.append(el('strong', undefined, 'Notes'), el('p', undefined, pin.notes))
    card.append(notes)
  }

  const ref = pin.link ? figmaRef(pin.link) : null
  if (pin.link && ref) {
    const foot = el('footer', 'design-pin-foot')
    if (ref.version) {
      foot.append(outLink(pin.link, 'Open this version in Figma'), el('span', 'hint', ' Opens for people who can edit the Figma file; the pictures above are the agreed design.'))
    } else {
      foot.append(outLink(pin.link, 'Open in Figma'), el('span', 'hint', ' The link has no version, so it opens the design as it is now.'))
    }
    card.append(foot)
    const embed = o.live && ref.version ? figmaEmbedUrl(latestLink(pin.link)) : null
    if (embed) {
      const details = el('details', 'design-pin-live')
      const summary = el('summary', undefined, 'Compare with the latest design')
      details.append(summary)
      details.addEventListener(
        'toggle',
        () => {
          const note = el('p', 'hint', 'The latest design in Figma. It may include changes and work that are not planned for this piece of work.')
          const frame = el('iframe')
          frame.src = embed
          frame.title = `${pin.title}: latest design`
          frame.loading = 'lazy'
          frame.allowFullscreen = true
          details.append(note, frame)
        },
        { once: true },
      )
      card.append(details)
    }
  }
  return card
}
