// Figma designs in pages: a Figma link on a line of its own is shown as the
// live design, in Figma's own embed viewer. The page's Markdown keeps the
// plain link, so git, search and agents see the address. Readers need access
// to the file in Figma; Figma asks them to sign in if it is not public.

const figmaHosts = new Set(['figma.com', 'www.figma.com'])
// What Figma's embed viewer can show: design files (and the older /file/ addresses), prototypes, FigJam boards, Slides.
const embeddable = new Set(['design', 'file', 'proto', 'board', 'slides', 'deck'])

/** The address of Figma's viewer for a Figma link, or null if the link is not to something Figma can embed. */
export function figmaEmbedUrl(href: string): string | null {
  let url: URL
  try {
    url = new URL(href)
  } catch {
    return null
  }
  if (url.protocol !== 'https:' || !figmaHosts.has(url.hostname)) return null
  const [, type, key, ...rest] = url.pathname.split('/')
  if (!embeddable.has(type) || !key || !/^[A-Za-z0-9]+$/.test(key)) return null
  const embed = new URL(`https://embed.figma.com/${type === 'file' ? 'design' : type}/${key}${rest.length ? '/' + rest.join('/') : ''}`)
  for (const [k, v] of url.searchParams) if (k !== 'embed-host' && k !== 't') embed.searchParams.set(k, v) // t= is a share tracking token
  embed.searchParams.set('embed-host', 'seealso')
  return embed.toString()
}

/** What kind of Figma file a link is to, for the caption. */
export function figmaKind(href: string): string {
  const type = new URL(href).pathname.split('/')[1]
  return type === 'proto' ? 'Figma prototype' : type === 'board' ? 'FigJam board' : type === 'slides' || type === 'deck' ? 'Figma Slides' : 'Figma design'
}

/**
 * Replaces each paragraph that is only a Figma link with the live design.
 * Links inside a sentence stay links.
 */
export function embedFigma(root: HTMLElement) {
  for (const p of root.querySelectorAll('p')) {
    const links = p.querySelectorAll('a[href]')
    if (links.length !== 1 || p.children.length !== 1 || p.textContent?.trim() !== links[0].textContent?.trim()) continue
    const a = links[0] as HTMLAnchorElement
    const href = a.getAttribute('href') ?? ''
    const src = figmaEmbedUrl(href)
    if (!src) continue
    const label = a.textContent?.trim() ?? ''
    const named = label !== '' && label !== href && !/^https?:\/\//.test(label)

    const figure = document.createElement('figure')
    figure.className = 'figma-embed'
    const frame = document.createElement('iframe')
    frame.src = src
    frame.title = named ? label : figmaKind(href)
    frame.loading = 'lazy'
    frame.allowFullscreen = true
    frame.referrerPolicy = 'no-referrer-when-downgrade'
    const caption = document.createElement('figcaption')
    const open = document.createElement('a')
    open.href = href
    open.target = '_blank'
    open.rel = 'noopener noreferrer'
    open.textContent = 'Open in Figma'
    caption.append(`${named ? label : figmaKind(href)} · `, open)
    figure.append(frame, caption)
    p.replaceWith(figure)
  }
}
