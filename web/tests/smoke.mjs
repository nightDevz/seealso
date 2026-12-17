// End-to-end check of the web app against a running server, in a real browser.
// Run with scripts/smoke.sh, which starts a server on an empty database first.
//
// Two people, Ana and Ben, go through what Phase 1 promises: sign in, write a
// page with a diagram, save, read, search, look at history, restore, edit the
// same page together (and the Markdown source alone), have an outside change merged into a draft,
// review an agent's proposal, and connect tools. Screenshots go to tests/shots.
import { mkdirSync, rmSync } from 'node:fs'
import { join } from 'node:path'
import { chromium } from 'playwright'
import { makeFixtures } from './fixtures.mjs'

const base = process.env.SEEALSO_URL ?? 'http://127.0.0.1:7481'
const shots = join(import.meta.dirname, 'shots')
rmSync(shots, { recursive: true, force: true })
mkdirSync(shots, { recursive: true })

const problems = []
let step = 0
const check = (ok, what) => {
  console.log(`${ok ? '  ok  ' : '  FAIL'} ${what}`)
  if (!ok) problems.push(what)
}
const shot = async (page, name) => page.screenshot({ path: join(shots, `${String(++step).padStart(2, '0')}-${name}.png`) })

const browser = await chromium.launch({ channel: process.env.SMOKE_BROWSER ?? 'chrome' })

async function person(name, options = {}) {
  // SMOKE_INSECURE: accept a local HTTPS certificate, for a test of the deploy/ setup on localhost.
  const context = await browser.newContext({ viewport: { width: 1360, height: 860 }, ignoreHTTPSErrors: !!process.env.SMOKE_INSECURE, ...options })
  const page = await context.newPage()
  // Anything the page logs as an error is a bug, except the answers the app expects and handles.
  page.on('console', m => {
    // Excalidraw's font worker cannot start from Vite's build (its chunk pulls in the whole
    // library, which needs a window); Excalidraw then does the same work on the page.
    if (m.text().startsWith('Failed to use workers for subsetting')) return
    // Its subsetting then evaluates a string as script, which the app's policy forbids; it embeds the whole font instead.
    if (m.text().startsWith('Skipped glyph subsetting EvalError')) return
    // DOMPurify parses the hostile test page in an inert document; Chrome reports the policy
    // against its inline handler although nothing can run there (checked: no request, no effect).
    if (m.text().startsWith('Executing inline event handler') && page.url().endsWith('/unsafe.md')) return
    if (m.type() === 'error' && !/status of (401|403|404|409|423)/.test(m.text())) problems.push(`${name}: console error: ${m.text().slice(0, 200)} (at ${m.location().url}:${m.location().lineNumber}, page ${page.url()})`)
  })
  if (process.env.SMOKE_FONTS) {
    page.on('requestfinished', async r => r.url().includes('/fonts/') && console.log(`    font ${(await r.response())?.status()} ${r.url()}`))
    page.on('requestfailed', r => r.url().includes('/fonts/') && console.log(`    font FAILED ${r.failure()?.errorText} ${r.url()}`))
  }
  page.on('pageerror', e => problems.push(`${name}: page error: ${e.message}`))
  const api = async (method, path, data) => {
    const res = await context.request.fetch(base + path, { method, data, headers: { Origin: base } })
    return { status: res.status(), body: await res.json().catch(() => null) }
  }
  return { name, page, context, api }
}

async function signIn(p, email) {
  await p.page.goto(base + '/sign-in')
  await p.page.getByLabel('Email').fill(email)
  await p.page.getByLabel('Name').fill(p.name)
  await p.page.getByRole('button', { name: 'Sign in' }).click()
}

const ana = await person('Ana')
const ben = await person('Ben')
const W = '/api/workspaces/handbook'

try {
  // ---- sign in, first workspace -------------------------------------------------
  console.log('\nSigning in and creating a workspace')
  // Someone who is not signed in first sees what SeeAlso is.
  await ana.page.goto(base + '/')
  await ana.page.getByRole('heading', { level: 1, name: /Docs that keep up with your code/ }).waitFor()
  check(await ana.page.getByLabel('Email').count() === 0 && await ana.page.locator('.landing-card.problem').count() === 6 && await ana.page.locator('#features .landing-card').count() === 9, 'a visitor sees a landing page with the problems and the features, not the sign-in form')
  await ana.page.locator('.landing-maker').waitFor()
  check((await ana.page.locator('.landing-maker h2').innerText()).includes('Mark Fernando') && (await ana.page.locator('.landing-footer').innerText()).includes('Designed and built by Mark Fernando'), 'the landing page credits its maker, with why it was built')
  await shot(ana.page, 'landing')
  await ana.page.screenshot({ path: join(shots, '00-landing-full.png'), fullPage: true })
  await ana.page.emulateMedia({ colorScheme: 'dark' })
  await ana.page.screenshot({ path: join(shots, '00-landing-full-dark.png'), fullPage: true })
  await ana.page.emulateMedia({ colorScheme: 'light' })
  await ana.page.setViewportSize({ width: 390, height: 844 })
  await ana.page.goto(base + '/')
  await ana.page.locator('.landing-hero h1').waitFor()
  check(await ana.page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'the landing page fits a phone')
  await shot(ana.page, 'landing-phone')
  await ana.page.setViewportSize({ width: 1360, height: 860 })
  await ana.page.goto(base + '/')
  await ana.page.getByRole('navigation', { name: 'Sections' }).waitFor()
  // The guide, open before signing in.
  await ana.page.locator('.landing-nav').getByRole('link', { name: 'Guide' }).click()
  await ana.page.getByRole('heading', { level: 1, name: 'How to use SeeAlso' }).waitFor()
  const topics = await ana.page.locator('.guide-topic').count()
  check(ana.page.url().endsWith('/guide') && topics >= 15 && (await ana.page.locator('.guide-topic .guide-setup').count()) >= 6, 'a visitor opens the guide from the landing page: every feature, with how to turn on the ones that need it')
  await ana.page.screenshot({ path: join(shots, '00-guide-full.png'), fullPage: true })
  await ana.page.getByLabel('Find a feature').fill('figma pin')
  check((await ana.page.locator('.guide-topic').count()) === 1 && (await ana.page.locator('.guide-topic h3').innerText()) === 'Pinned designs', 'the guide finds a feature by its words')
  await ana.page.getByLabel('Find a feature').fill('')
  await ana.page.goto(base + '/about')
  await ana.page.goto(base + '/guide#code-links')
  await ana.page.locator('#code-links').waitFor()
  check(await ana.page.waitForFunction(() => { const r = document.getElementById('code-links').getBoundingClientRect(); return r.top >= 0 && r.top < 200 }, null, { timeout: 3000 }).then(() => true, () => false), 'a link to a topic of the guide opens at that topic')
  await shot(ana.page, 'guide')
  await ana.page.goto(base + '/')
  await ana.page.locator('.landing-nav').getByRole('link', { name: 'Sign in' }).click()
  await ana.page.getByLabel('Email').waitFor()
  check(ana.page.url().endsWith('/sign-in'), 'its Sign in button leads to signing in')
  await shot(ana.page, 'sign-in')
  // A link to a page goes straight to signing in, and back to the page after.
  await ana.page.goto(base + '/w/handbook/doc/README.md')
  check(await ana.page.getByLabel('Email').count() === 1, 'a link to a page skips the landing page')
  await signIn(ana, 'ana@example.com')
  await ana.page.getByRole('heading', { name: 'Workspaces' }).waitFor()
  check(ana.page.url() === base + '/', 'after signing in, the workspaces')
  await ana.page.getByLabel('Name').fill('Team Handbook')
  await ana.page.getByLabel('Address').fill('handbook')
  await ana.page.getByRole('button', { name: 'Create workspace' }).click()
  await ana.page.locator('.prose h1').waitFor()
  check(ana.page.url().endsWith('/w/handbook/doc/README.md'), 'a new workspace opens on its front page')
  // Everyone who signs in can read a new workspace. The rest of this check has Ben edit too.
  check((await ana.api('GET', W + '/members')).body?.default_role === 'viewer', 'everyone who signs in can read a new workspace')
  await ana.api('PATCH', W, { default_role: 'editor' })
  await shot(ana.page, 'front-page')

  // ---- write a page with a diagram -------------------------------------------------
  console.log('\nWriting a page in the rich editor')
  const sidebar = ana.page.getByRole('navigation', { name: 'Pages' })
  const dialog = ana.page.getByRole('dialog')
  await sidebar.getByRole('button', { name: 'New folder' }).click()
  await dialog.getByLabel('Name').fill('guides')
  await dialog.getByRole('button', { name: 'Create folder' }).click()
  await ana.page.getByText('This folder is empty.').waitFor()
  check(ana.page.url().endsWith('/w/handbook/doc/guides') && (await sidebar.locator('.nav-row.active').innerText()).trim() === 'Guides', 'a new folder is made, selected and shown as empty')
  await shot(ana.page, 'empty-folder')
  await sidebar.getByRole('button', { name: 'New page' }).click()
  check((await dialog.innerText()).includes('In Guides'), 'a new page goes into the selected folder, and the dialog says so')
  await dialog.getByLabel('Title').fill('release process.md')
  await dialog.getByRole('button', { name: 'Create page' }).click()
  const surface = ana.page.locator('.editor-surface')
  await surface.waitFor()
  check(ana.page.url().endsWith('/w/handbook/edit/guides/release%20process.md'), 'the new page opens in the editor')
  await surface.click()
  await ana.page.keyboard.press('ControlOrMeta+End')
  await ana.page.keyboard.type('How a release goes from a merged change to production.')
  await ana.page.keyboard.press('Enter')
  await ana.page.keyboard.type('## Steps')
  await ana.page.keyboard.press('Enter')
  await ana.page.keyboard.type('- Cut the release branch')
  await ana.page.keyboard.press('Enter')
  await ana.page.keyboard.type('Run the smoke tests')
  await ana.page.keyboard.press('Enter')
  await ana.page.keyboard.press('Enter')
  await ana.page.getByRole('button', { name: 'Insert a diagram' }).click()
  await ana.page.getByRole('menuitem', { name: 'Mermaid flowchart' }).click()
  await ana.page.locator('.code-block-preview svg').waitFor({ timeout: 20000 })
  check(true, 'a Mermaid block draws itself under its source while editing')
  await ana.page.getByText('Draft stored').waitFor()
  await shot(ana.page, 'rich-editor')

  const draft = await ana.api('GET', `${W}/drafts/guides/release%20process.md`)
  check(draft.body?.content?.includes('- Cut the release branch\n- Run the smoke tests') && draft.body.content.includes('```mermaid\nflowchart LR'), 'the draft on the server is Markdown')
  check(draft.body?.editor?.name === 'Ana' && draft.body.exclusive === false, 'the draft records who is writing it, and is open to others')

  await ana.page.getByRole('button', { name: 'Save…' }).click()
  await ana.page.getByLabel('What changed? (optional)').fill('Describe the release process')
  await ana.page.getByRole('button', { name: 'Save', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/release%20process\.md$/)
  await ana.page.locator('article .prose .diagram svg').waitFor({ timeout: 20000 })
  check(await ana.page.locator('.prose h1').innerText() === 'Release process#', 'the saved page is shown for reading, with its title from the path')
  check((await ana.page.locator('.nav-title').allInnerTexts()).includes('Guides'), 'the navigation shows the new folder')
  await shot(ana.page, 'saved-page')

  // ---- everything a page can hold ---------------------------------------------------
  console.log('\nReading a page with every kind of content')
  const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='
  const rich = [
    '---', 'title: Architecture', 'order: 1', '---', '',
    '# Architecture', '',
    'The service has three parts. See the [release process](release%20process.md#steps) for how it ships, and press <kbd>/</kbd> to search.', '',
    '> [!WARNING]', '> The queue is not durable yet.', '',
    '## Components', '',
    '| Part | Owner | Status |', '|:-----|:------|-------:|', '| API | Platform | **live** |', '| Worker | Data | beta |', '',
    '- [x] Decide on the queue', '- [ ] Write the runbook', '',
    '```go', 'func main() {', '\tfmt.Println("hello")', '}', '```', '',
    '## Data flow', '',
    '```dot', 'digraph { rankdir=LR; client -> api -> queue -> worker; api -> db }', '```', '',
    '```d2', 'client -> api: request', 'api -> db: query', '```', '',
    '![A pixel](images/pixel.png)', '',
    '<details>', '<summary>Old design</summary>', '', 'It used cron.', '', '</details>', '',
    '<!-- TODO: add the capacity numbers -->', '',
    'Last paragraph, with a [broken link](missing.md).', '',
  ].join('\n')
  const seeded = await ana.api('POST', `${W}/commits`, {
    base_commit: '', message: 'Add the architecture page',
    changes: [{ path: 'guides/architecture.md', content: rich }, { path: 'guides/images/pixel.png', content_base64: png }],
  })
  check(seeded.status === 201, 'pages can be added through the API')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.locator('.diagram[data-kind="graphviz"] img').waitFor({ timeout: 30000 })
  await ana.page.locator('.diagram[data-kind="d2"] img').waitFor({ timeout: 60000 })
  await ana.page.locator('pre code.hljs').waitFor()
  const architecture = ana.page.locator('.prose')
  check(await architecture.locator('.callout-warning').count() === 1, 'a GitHub-style alert is shown as a callout')
  check(await architecture.locator('table td').count() === 6 && await architecture.locator('input[type=checkbox]').count() === 2, 'tables and checklists are shown')
  check(await architecture.locator('details summary').innerText() === 'Old design', 'safe HTML in a page is kept')
  check(await architecture.locator('a.broken-link').count() === 1, 'a link to a page that does not exist is marked')
  check((await architecture.locator('img[alt="A pixel"]').getAttribute('src'))?.endsWith('/raw/guides/images/pixel.png'), 'an image path is resolved relative to the page')
  check(await ana.page.locator('.toc a').allInnerTexts().then(t => t.join('|')) === 'Components|Data flow', 'the table of contents lists the headings')
  check((await ana.page.locator('.nav-title').allInnerTexts()).join('|').includes('Architecture|Release process'), 'front matter sets the title and the order in the navigation')
  await shot(ana.page, 'reading-everything')
  await architecture.getByRole('link', { name: 'release process' }).click()
  await ana.page.waitForURL(/release%20process\.md#steps$/)
  check(true, 'a link between pages opens the other page at the heading')

  // A Figma link on a line of its own shows the live design; one in a sentence stays a link.
  await ana.context.route(url => /(^|\.)figma\.com$/.test(url.hostname), route => route.abort()) // no requests to Figma from the test
  const designLink = 'https://www.figma.com/design/AbC123xyz/Checkout?node-id=1-2'
  check((await ana.api('POST', `${W}/commits`, { base_commit: '', message: 'Add the checkout design', changes: [{ path: 'guides/checkout.md', content: `# Checkout\n\n[Checkout screens](${designLink})\n\nThe [same design](${designLink}) in a sentence.\n` }] })).status === 201, 'a page with a Figma link is added')
  await ana.page.goto(`${base}/w/handbook/doc/guides/checkout.md`)
  const embed = ana.page.locator('.figma-embed iframe')
  await embed.waitFor({ state: 'attached' })
  check((await embed.getAttribute('src')) === 'https://embed.figma.com/design/AbC123xyz/Checkout?node-id=1-2&embed-host=seealso' && (await ana.page.locator('.figma-embed figcaption').innerText()) === 'Checkout screens · Open in Figma', 'a Figma link on a line of its own is shown as the live design, with a link to open it in Figma')
  check(await ana.page.locator('.prose p a', { hasText: 'same design' }).count() === 1, 'a Figma link inside a sentence stays a link')
  check(((await ana.context.request.get(`${base}/w/handbook`)).headers()['content-security-policy'] ?? '').includes('frame-src \'self\' https://embed.figma.com'), 'the page policy lets Figma’s viewer be framed, and nothing else')
  await ana.page.getByRole('link', { name: 'Edit' }).click()
  await ana.page.locator('.editor-surface h1').waitFor()
  await ana.page.locator('.editor-surface p', { hasText: 'in a sentence' }).click()
  await ana.page.keyboard.press('End')
  await ana.page.getByRole('button', { name: 'Figma design' }).click()
  await ana.page.getByRole('dialog').getByLabel(/Link to a Figma design/).fill('https://example.com/design/x')
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Add design' }).click()
  await ana.page.getByRole('dialog').getByText('not a link to a Figma design').waitFor()
  await ana.page.getByRole('dialog').getByLabel(/Link to a Figma design/).fill('https://www.figma.com/board/Board42/Retro')
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Add design' }).click()
  await ana.page.getByRole('button', { name: /^Save/ }).click()
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Save', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/checkout\.md$/)
  await ana.page.locator('.figma-embed iframe[src^="https://embed.figma.com/board/Board42/Retro"]').waitFor({ state: 'attached' })
  check(true, 'the editor’s Figma button adds a design on a line of its own, and refuses other links')
  await shot(ana.page, 'figma')

  // A page that tries to run a script.
  await ana.api('POST', `${W}/commits`, { base_commit: '', message: 'x', changes: [{ path: 'unsafe.md', content: '# Unsafe\n\n<script>window.hacked = 1</script>\n\n<img src=x onerror="window.hacked = 2">\n\n<a href="javascript:window.hacked = 3">click</a>\n\n<p style="position:fixed;inset:0">overlay</p>\n' }] })
  await ana.page.goto(`${base}/w/handbook/doc/unsafe.md`)
  await ana.page.locator('.prose h1').waitFor()
  await ana.page.locator('.prose').getByText('click').click()
  check(await ana.page.evaluate(() => window.hacked) === undefined, 'scripts in a page do not run')
  check(await ana.page.locator('.prose [style]').count() === 0, 'inline styles in a page are dropped')

  // ---- the editor keeps what it does not touch ------------------------------------------
  console.log('\nEditing one sentence of that page')
  await ana.page.goto(`${base}/w/handbook/edit/guides/architecture.md`)
  await ana.page.locator('.editor-surface h1').waitFor()
  check(await ana.page.locator('.raw-html textarea').count() === 3 && await ana.page.locator('[data-raw-inline]').count() === 1, 'HTML is shown as source blocks in the editor')
  await ana.page.locator('.code-block-preview img').first().waitFor({ timeout: 30000 })
  await shot(ana.page, 'editing-everything')
  await ana.page.locator('.editor-surface p', { hasText: 'Last paragraph' }).click()
  await ana.page.keyboard.press('ControlOrMeta+End')
  await ana.page.keyboard.type(' Edited in the browser.')
  await ana.page.getByText('Draft stored').waitFor()
  await ana.page.keyboard.press('ControlOrMeta+s')
  await ana.page.getByRole('button', { name: 'Save', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  const after = (await ana.api('GET', `${W}/files/guides/architecture.md`)).body.content
  check(after === rich.replace('(missing.md).', '(missing.md). Edited in the browser.'), 'saving changed only the sentence that was edited: every other byte of the file is the same')
  if (after !== rich.replace('(missing.md).', '(missing.md). Edited in the browser.')) console.log(JSON.stringify(after))

  // ---- source mode ----------------------------------------------------------------------
  await ana.page.goto(`${base}/w/handbook/edit/guides/architecture.md`)
  await ana.page.locator('.editor-surface h1').waitFor()
  await ana.page.getByRole('button', { name: 'Markdown' }).click()
  await ana.page.locator('.cm-content').waitFor()
  check((await ana.page.locator('.cm-content').innerText()).includes('title: Architecture'), 'source mode shows the file as it is, front matter included')
  await shot(ana.page, 'source-mode')
  await ana.page.getByRole('button', { name: 'Rich' }).click()
  await ana.page.locator('.editor-surface h1').waitFor()
  await ana.page.getByRole('button', { name: 'Close', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  await ana.page.waitForTimeout(400)
  const left = (await ana.api('GET', `${W}/drafts`)).body.drafts
  check(left.length === 0, 'opening and closing the editor without a change leaves no draft')
  if (left.length) {
    const kept = (await ana.api('GET', `${W}/drafts/${left[0].path}`)).body.content.split('\n')
    const file = (await ana.api('GET', `${W}/files/${left[0].path}`)).body.content.split('\n')
    const at = kept.findIndex((line, i) => line !== file[i])
    console.log(`       draft of ${left[0].path} differs at line ${at + 1}: ${JSON.stringify(kept[at])} / file: ${JSON.stringify(file[at])} (${kept.length} / ${file.length} lines)`)
  }

  // ---- images, links, other files -------------------------------------------------------
  console.log('\nImages, links and other kinds of files')
  await ana.page.goto(`${base}/w/handbook/edit/guides/release%20process.md`)
  await ana.page.locator('.editor-surface h1').waitFor()
  await ana.page.locator('.editor-surface li', { hasText: 'Run the smoke tests' }).click()
  await ana.page.keyboard.press('End')
  await ana.page.keyboard.type(', then read ')
  await ana.page.getByRole('button', { name: 'Link', exact: true }).click()
  await ana.page.getByLabel('Address, or the path of a page in this workspace').fill('guides/architecture.md')
  await ana.page.getByRole('button', { name: 'Apply' }).click()
  await ana.page.locator('.editor-surface p', { hasText: 'How a release goes' }).click()
  await ana.page.keyboard.press('End')
  await ana.page.locator('.rich-editor input[type=file]').setInputFiles({ name: 'Build Pipeline.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64') })
  const uploaded = ana.page.locator('.editor-surface img[alt="Build Pipeline"]')
  await uploaded.waitFor()
  check((await uploaded.getAttribute('src')).endsWith('/raw/guides/images/Build-Pipeline.png'), 'an image chosen in the editor is uploaded next to the page and shown')
  await ana.page.getByText('Draft stored').waitFor()
  await ana.page.getByRole('button', { name: 'Save…' }).click()
  await ana.page.getByRole('button', { name: 'Save', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/release%20process\.md$/)
  const release = (await ana.api('GET', `${W}/files/guides/release%20process.md`)).body.content
  check(release.includes('![Build Pipeline](images/Build-Pipeline.png)'), 'the image is written as Markdown with a path relative to the page')
  check(release.includes('[guides/architecture.md](architecture.md)'), 'a link to another page is written as a relative link')
  await ana.page.locator('article .prose img[alt="Build Pipeline"]').waitFor()
  check(await ana.page.locator('article .prose img[alt="Build Pipeline"]').evaluate(img => img.complete && img.naturalWidth > 0), 'the uploaded image loads on the saved page')

  await ana.page.getByLabel('Show images and other files').check()
  await ana.page.locator('.nav-title', { hasText: 'Build-Pipeline.png' }).click()
  await ana.page.locator('figure.media img').waitFor()
  check(true, 'an image file has a page of its own')
  await ana.api('POST', `${W}/commits`, { base_commit: '', message: 'Add a diagram file', changes: [{ path: 'diagrams/flow.d2', content: 'user -> web -> api\napi -> db\n' }] })
  await ana.page.goto(`${base}/w/handbook/doc/diagrams/flow.d2`)
  await ana.page.locator('.diagram[data-kind="d2"] img').waitFor({ timeout: 60000 })
  check(await ana.page.locator('.code-file').innerText().then(t => t.includes('user -> web -> api')), 'a .d2 file is drawn, with its source below')
  await ana.page.getByLabel('Show images and other files').uncheck()

  // What is around a page: who links to it, and what changed lately.
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.locator('.backlinks a', { hasText: 'Release process' }).waitFor()
  check(true, 'a page lists the pages that link to it')
  await ana.page.goto(`${base}/w/handbook`)
  await ana.page.locator('.recent-changes li').first().waitFor()
  const recent = await ana.page.locator('.recent-changes li').allInnerTexts()
  check(recent[0].includes('flow.d2') && recent.some(t => t.includes('Release process') && t.includes('Ana')), 'the front page lists what changed most recently, newest first, with who did it')
  await shot(ana.page, 'front-page-recent')

  // ---- search ---------------------------------------------------------------------------
  console.log('\nSearching, history, restoring')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.getByLabel('Search this workspace').fill('durable queue')
  await ana.page.locator('.search-results a strong', { hasText: 'Architecture' }).waitFor()
  await shot(ana.page, 'search')
  await ana.page.keyboard.press('Enter')
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  check(!(await ana.page.locator('.search-results').isVisible()), 'choosing a result closes the search')

  // Cmd+K: straight to a page by name.
  await ana.page.keyboard.press('ControlOrMeta+k')
  const switcher = ana.page.getByRole('dialog', { name: 'Go to a page' })
  await switcher.getByRole('heading', { name: 'Recent' }).waitFor()
  check((await switcher.locator('.switcher-item strong').first().innerText()) === 'Architecture', 'the switcher opens on the pages opened most recently')
  await switcher.getByRole('textbox').fill('rel pro')
  await switcher.locator('.switcher-item strong', { hasText: 'Release process' }).waitFor()
  await switcher.getByRole('textbox').fill('durable')
  await switcher.getByRole('heading', { name: 'In the text' }).waitFor()
  check((await switcher.locator('.switcher-item strong').first().innerText()) === 'Architecture', 'words not in any title find the page by its text')
  await shot(ana.page, 'quick-switcher')
  await switcher.getByRole('textbox').fill('release')
  await switcher.locator('.switcher-item.selected strong', { hasText: 'Release process' }).waitFor()
  await ana.page.keyboard.press('Enter')
  await ana.page.waitForURL(/\/doc\/guides\/release%20process\.md$/)
  check(true, 'Enter goes to the chosen page')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.locator('.prose h1').waitFor()

  // ---- history, diff, restore -------------------------------------------------------------
  await ana.page.getByRole('link', { name: 'History' }).first().click()
  await ana.page.locator('.rendered-diff ins').first().waitFor()
  check(await ana.page.locator('.versions li').count() === 2, 'history lists both versions of the page')
  check((await ana.page.locator('.rendered-diff ins').allInnerTexts()).some(t => t.includes('Edited in the browser.')), 'the newest version shows what it changed, marked in the page as it reads')
  check((await ana.page.locator('.rendered-diff .prose p').count()) > 3 && (await ana.page.locator('.rd-block').count()) === 1, 'unchanged paragraphs are shown plainly around the one that changed')
  await shot(ana.page, 'history')
  await ana.page.getByRole('button', { name: 'Markdown', exact: true }).click()
  await ana.page.locator('.diff-add').first().waitFor()
  check((await ana.page.locator('.diff-add .diff-text').allInnerTexts()).some(t => t.includes('Edited in the browser.')), 'the same change can be read as Markdown lines')
  await shot(ana.page, 'history-source')
  await ana.page.getByRole('button', { name: 'As the page reads' }).click()
  await ana.page.locator('.rendered-diff ins').first().waitFor()
  await ana.page.locator('.versions li').nth(1).click()
  await ana.page.getByRole('button', { name: 'Restore' }).click()
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Restore' }).click()
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  check((await ana.api('GET', `${W}/files/guides/architecture.md`)).body.content === rich, 'restoring brings the earlier text back exactly')

  // ---- two people ---------------------------------------------------------------------------
  console.log('\nTwo people on one page')
  await signIn(ben, 'ben@example.com')
  await ben.page.waitForURL(/\/w\/handbook/)
  await ben.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ben.page.locator('.prose h1').waitFor()
  await ana.page.locator('.topbar .people .avatar[title^="Ben is reading guides/architecture.md"]').waitFor()
  check(true, 'Ana sees that Ben is reading the page')

  await ana.page.getByRole('link', { name: 'Edit' }).click()
  await ana.page.locator('.editor-surface h1').waitFor()
  await ana.page.locator('.editor-surface p', { hasText: 'three parts' }).click()
  await ana.page.keyboard.press('End')
  await ana.page.keyboard.type(' Ana is writing this.')
  await ana.page.getByText('Draft stored').waitFor()
  await ben.page.locator('.banner-draft', { hasText: 'Ana is editing this page.' }).waitFor()
  await ben.page.getByRole('link', { name: 'Edit with them' }).click()
  await ben.page.locator('.editor-surface p', { hasText: 'Ana is writing this.' }).waitFor()
  check(true, 'Ben joins Ana in the editor and finds what she typed')
  await ana.page.locator('.edit-peers .avatar[title="Ben"]').waitFor()
  check(true, 'Ana sees that Ben is editing with her')
  await ben.page.locator('.editor-surface p', { hasText: 'Last paragraph' }).click()
  await ben.page.keyboard.press('End')
  await ben.page.keyboard.type(' Ben is here too.')
  await ana.page.locator('.editor-surface p', { hasText: 'Ben is here too.' }).waitFor()
  check(true, 'what Ben types appears in Ana’s editor as he types')
  await ana.page.locator('.collaboration-carets__label', { hasText: 'Ben' }).waitFor()
  check(true, 'Ben’s cursor is shown in Ana’s editor, with his name on it')
  await shot(ana.page, 'editing-together')

  // Meanwhile the page changes elsewhere (as a git push or an agent would do it).
  const outside = await ben.api('POST', `${W}/commits`, { base_commit: '', message: 'Fix the worker status', changes: [{ path: 'guides/architecture.md', content: rich.replace('| Worker | Data | beta |', '| Worker | Data | live |') }] })
  check(outside.status === 201, 'the page is changed from outside while they edit it')
  await ana.page.locator('.notice', { hasText: 'merged into the shared draft' }).waitFor()
  const mergedText = await ana.page.locator('.editor-surface').innerText()
  check(mergedText.includes('Ana is writing this.') && mergedText.includes('Ben is here too.') && /Worker\s+Data\s+live/.test(mergedText), 'the outside change is merged into the shared draft, next to what both typed')
  await ben.page.waitForFunction(() => /Worker\s+Data\s+live/.test(document.querySelector('.editor-surface')?.innerText ?? ''))
  check(true, 'and Ben sees the merged change in his editor too')
  await shot(ana.page, 'merged-into-draft')

  // The Markdown source is edited by one person at a time.
  await ben.page.getByRole('button', { name: 'Markdown' }).click()
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Open the Markdown' }).click()
  await ben.page.locator('.cm-content').waitFor()
  await ana.page.locator('.banner-draft', { hasText: 'Ben is editing the Markdown source' }).waitFor()
  check((await ana.page.locator('.prose').innerText()).includes('Ben is here too.'), 'when Ben opens the Markdown source, Ana is asked to wait, and can read the draft as it stands')
  await shot(ana.page, 'waiting-for-ben')
  await ben.page.getByRole('button', { name: 'Rich' }).click()
  await ben.page.locator('.editor-surface h1').waitFor()
  await ana.page.getByRole('button', { name: 'Edit with them' }).click()
  await ana.page.locator('.editor-surface p', { hasText: 'Ben is here too.' }).waitFor()
  check(true, 'when Ben is back in the rich editor, Ana joins him again')

  await ben.page.getByRole('button', { name: 'Discard draft' }).click()
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Discard' }).click()
  await ben.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  await ana.page.locator('.notice', { hasText: 'Ben discarded the draft' }).waitFor()
  check(true, 'when Ben discards the draft, Ana is told and taken back to the page')

  // A clash: both change the same line.
  await ben.page.getByRole('link', { name: 'Edit' }).click()
  await ben.page.locator('.editor-surface h1').waitFor()
  await ben.page.locator('.editor-surface p', { hasText: 'Last paragraph' }).click()
  await ben.page.keyboard.press('End')
  await ben.page.keyboard.type(' Ben adds this.')
  await ben.page.getByText('Draft stored').waitFor()
  const current = (await ana.api('GET', `${W}/files/guides/architecture.md`)).body.content
  await ana.api('POST', `${W}/commits`, { base_commit: '', message: 'Reword the ending', changes: [{ path: 'guides/architecture.md', content: current.replace('Last paragraph, with', 'The final paragraph has') }] })
  const clash = ben.page.getByRole('region', { name: 'Clash 1 of 1' })
  await clash.waitFor()
  check((await clash.locator('.clash-mine pre').innerText()).includes('Ben adds this.') && (await clash.locator('.clash-theirs pre').innerText()).includes('The final paragraph'), 'a clash on the same line is shown as the two texts, side by side')
  await shot(ben.page, 'conflict')
  await ben.page.getByRole('button', { name: 'Save…' }).click()
  await ben.page.getByRole('button', { name: 'Save', exact: true }).click()
  await ben.page.locator('.notice-error', { hasText: 'Settle the clashes first' }).waitFor()
  check(true, 'a page with unsettled clashes cannot be saved')
  await ben.page.getByRole('button', { name: 'Edit by hand' }).click()
  await ben.page.getByRole('button', { name: 'Show the first one' }).click()
  check((await ben.page.locator('.cm-content').innerText()).includes('<<<<<<<'), 'the markers can still be edited by hand')
  await ben.page.getByRole('button', { name: 'Choose what to keep' }).click()
  await clash.getByRole('button', { name: 'Keep theirs' }).click()
  await ben.page.locator('.editor-surface p', { hasText: 'The final paragraph has' }).waitFor()
  const settled = await ben.page.locator('.editor-surface').innerText()
  check(!settled.includes('Ben adds this.') && !settled.includes('<<<<<<<'), 'choosing a side settles the clash and brings the rich editor back')
  await ben.page.getByRole('button', { name: 'Discard draft' }).click()
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Discard' }).click()
  await ben.page.waitForURL(/\/doc\/guides\/architecture\.md$/)

  // ---- an agent proposes a change ----------------------------------------------------------
  console.log('\nAn agent proposes a change over MCP')
  await ana.page.goto(`${base}/w/handbook/settings`)
  await ana.page.getByPlaceholder('for example: laptop, docs agent').fill('docs agent')
  await ana.page.getByRole('button', { name: 'Create token' }).click()
  const secret = (await ana.page.locator('.token-fresh pre').innerText()).trim()
  check(secret.startsWith('sa_'), 'a token is created and shown once')
  check((await ana.page.locator('.copy-block pre', { hasText: 'claude mcp add' }).innerText()).includes(secret), 'the agent instructions are filled in with the token')
  await shot(ana.page, 'settings')

  let rpc = 0
  const mcp = async (name, args) => {
    const res = await fetch(`${base}/mcp`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', Authorization: `Bearer ${secret}` },
      body: JSON.stringify({ jsonrpc: '2.0', id: ++rpc, method: 'tools/call', params: { name, arguments: args } }),
    })
    const body = await res.json()
    const error = body.result?.isError ? body.result.content[0].text : body.error?.message
    const first = body.result?.content?.[0]
    return { error, raw: body.result, data: error ? null : (body.result?.structuredContent ?? (first?.type === 'text' ? JSON.parse(first.text) : null)) }
  }
  const archSummary = 'The four parts of the system (web, API, worker, scheduler), how data flows between them, and the old design it replaced.'
  const overview = await mcp('get_overview', { workspace: 'handbook' })
  check(overview.data?.documents?.some(d => d.path === 'guides/architecture.md') && overview.data.missing_summaries > 0, 'an agent starts from the overview: every document, and how many lack a summary')
  const unsummarised = await mcp('edit_document', { workspace: 'handbook', path: 'guides/architecture.md', proposal: '1', edits: [{ old_text: 'three parts', new_text: 'four parts' }] })
  check(/summary/.test(unsummarised.error ?? ''), 'an agent must give a summary when it changes a document')
  const direct = await mcp('edit_document', { workspace: 'handbook', path: 'guides/architecture.md', summary: archSummary, edits: [{ old_text: 'three parts', new_text: 'four parts' }] })
  check(/create_proposal/.test(direct.error ?? ''), 'an agent with a “propose” token cannot change the workspace directly')
  const proposal = await mcp('create_proposal', { workspace: 'handbook', title: 'Document the scheduler', description: 'The scheduler was added last sprint and is missing from the docs.' })
  check(!proposal.error, 'the agent opens a proposal')
  const edit = await mcp('edit_document', { workspace: 'handbook', path: 'guides/architecture.md', proposal: proposal.data.proposal, summary: archSummary, edits: [{ old_text: 'three parts', new_text: 'four parts' }] })
  const added = await mcp('write_document', { workspace: 'handbook', path: 'guides/scheduler.md', proposal: proposal.data.proposal, content: '# Scheduler\n\nRuns the nightly jobs.\n', summary: 'What the scheduler runs each night.' })
  check(!edit.error && !added.error, 'the agent edits one page and adds another, inside the proposal')

  await ana.page.locator('.topbar-link .count', { hasText: '1' }).waitFor()
  await ana.page.getByRole('link', { name: /Proposals/ }).click()
  await ana.page.getByRole('link', { name: /Document the scheduler/ }).click()
  await ana.page.locator('.changed-file').nth(0).locator('.rendered-diff ins', { hasText: 'four' }).waitFor()
  await ana.page.locator('.changed-file').nth(1).locator('.diff-add').first().waitFor()
  check(await ana.page.locator('.changed-file').count() === 2, 'the proposal shows both changed files: the edited page as it reads, the new page as lines')
  await shot(ana.page, 'proposal')
  await ana.page.getByRole('button', { name: 'Accept changes' }).click()
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Accept' }).click()
  await ana.page.waitForURL(/\/proposals$/)
  check((await ana.api('GET', `${W}/files/guides/architecture.md`)).body.content.includes('four parts'), 'accepting it changes the workspace')
  check((await ana.page.locator('.nav-title').allInnerTexts()).includes('Scheduler'), 'the page the agent added appears in the navigation')
  check((await mcp('get_overview', { workspace: 'handbook', path: 'guides' })).data?.documents?.find(d => d.path === 'guides/architecture.md')?.summary === archSummary, 'the overview now has the summary the agent wrote')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  check((await ana.page.locator('.doc-summary').innerText()).includes(archSummary), 'the page shows its summary above the text')
  const markOf = title => sidebar.locator('.nav-row', { has: ana.page.locator('.nav-title', { hasText: new RegExp(`^${title}$`) }) }).locator('.summary-mark')
  check(await markOf('Architecture').getAttribute('class') === 'summary-mark summary-current' && await markOf('Release process').getAttribute('class') === 'summary-mark summary-missing', 'the list of pages marks which pages have a summary')
  await shot(ana.page, 'summary')

  // Every page says who made it and who last changed it.
  check(await ana.page.locator('.byline .avatar').count() >= 1 && (await ana.page.locator('.byline').innerText()).includes('Created by'), 'a page shows who created it, with their picture')

  // A change an agent saves shows on a page someone already has open, without a reload.
  const writer = (await ana.api('POST', '/api/tokens', { name: 'writing agent', scope: 'write' })).body.secret
  await ben.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ben.page.locator('.doc-summary').waitFor()
  const agentEdit = await fetch(`${base}/mcp`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', Authorization: `Bearer ${writer}` },
    body: JSON.stringify({ jsonrpc: '2.0', id: ++rpc, method: 'tools/call', params: { name: 'edit_document', arguments: { workspace: 'handbook', path: 'guides/architecture.md', summary: archSummary, edits: [{ old_text: 'service has four parts', new_text: 'service has four main parts' }] } } }),
  }).then(r => r.json())
  check(!agentEdit.result?.isError && !agentEdit.error, 'an agent with a “write” token saves a change directly')
  await ben.page.locator('.prose', { hasText: 'four main parts' }).waitFor()
  await ben.page.locator('.notice', { hasText: 'through an AI agent' }).waitFor()
  check(true, 'the change shows at once on a page someone has open, with a notice that an agent made it')
  check((await ben.page.locator('.byline').innerText()).includes('Last edited by'), 'the page then names its last editor beside its creator')
  await shot(ben.page, 'byline')

  // Light or dark, whatever the computer is set to.
  check(await ana.page.evaluate(() => document.documentElement.dataset.theme) === 'light', 'pages follow the computer’s light setting at first')
  await ana.page.getByRole('button', { name: /^Appearance/ }).click()
  await ana.page.getByRole('menuitem', { name: 'Dark' }).click()
  check(await ana.page.evaluate(() => document.documentElement.dataset.theme) === 'dark', 'the appearance menu switches to dark')
  await ana.page.reload()
  await ana.page.locator('.doc-summary').waitFor()
  check(await ana.page.evaluate(() => document.documentElement.dataset.theme) === 'dark', 'the choice is kept on the next visit')
  await shot(ana.page, 'dark')
  await ana.page.getByRole('button', { name: /^Appearance/ }).click()
  await ana.page.getByRole('menuitem', { name: 'Same as the computer' }).click()
  check(await ana.page.evaluate(() => document.documentElement.dataset.theme) === 'light', 'and goes back to the computer’s setting')

  // ---- pages linked to code ------------------------------------------------------------------
  console.log('\nPages linked to code')
  await ana.page.goto(`${base}/w/handbook/settings`)
  await ana.page.getByLabel('Repository name').fill('acme/billing-api')
  await ana.page.getByRole('button', { name: 'Add repository' }).click()
  const fresh = ana.page.locator('.code-repo-fresh .copy-block pre')
  await fresh.first().waitFor()
  const codeHook = (await fresh.nth(0).innerText()).trim()
  const codeSecret = (await fresh.nth(1).innerText()).trim()
  check(codeHook.includes('/api/hooks/code/') && codeSecret.length > 20 && (await ana.page.locator('.code-repo-fresh').innerText()).includes('GitHub'), 'an administrator adds a code repository and gets its webhook address and secret, with set-up steps')
  check(await ana.page.locator('table td strong', { hasText: /^billing-api$/ }).count() === 1, 'the repository is listed by its short name')
  await shot(ana.page, 'code-repos')

  // A page about no code shows nothing of this.
  await ana.page.goto(`${base}/w/handbook/doc/guides/release%20process.md`)
  await ana.page.locator('.doc-summary').waitFor()
  check(await ana.page.locator('.doc-code').count() === 0, 'a page about no code shows no code box, only an optional button to link it')

  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.getByRole('button', { name: 'Link to code or services' }).click()
  await ana.page.getByRole('dialog').getByLabel('Code it describes').fill('billing-api:services/billing/\nbilling-api:cmd/billing/main.go')
  await ana.page.getByRole('dialog').getByLabel('Provides').fill('event:invoice.created billing-api:services/billing/events/')
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
  await ana.page.locator('.doc-code code', { hasText: 'billing-api:services/billing/' }).waitFor()
  check((await ana.api('GET', `${W}/files/guides/architecture.md`)).body.content.includes('covers:\n  - billing-api:services/billing/\n  - billing-api:cmd/billing/main.go\nprovides:\n  - event:invoice.created billing-api:services/billing/events/'), 'a page is linked to the code it describes and the event its service provides, in its front matter')

  // A page about the release process, not code, depends on that event.
  await ana.page.goto(`${base}/w/handbook/doc/guides/release%20process.md`)
  await ana.page.getByRole('button', { name: 'Link to code or services' }).click()
  await ana.page.getByRole('dialog').getByLabel('Uses').fill('event:invoice.created')
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
  await ana.page.locator('.code-interfaces', { hasText: 'provided by' }).getByRole('link', { name: 'Architecture' }).waitFor()
  check(true, 'a page that is not about code says what it depends on, and links to the page that provides it')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.locator('.code-interfaces', { hasText: 'used by' }).getByRole('link', { name: 'Release process' }).waitFor()
  check(true, 'the providing page lists who uses what it provides')

  await ben.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ben.page.locator('.doc-code').waitFor()
  const reported = await fetch(codeHook, {
    method: 'POST',
    headers: { Authorization: `Bearer ${codeSecret}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ branch: 'main', commit: '9f8e7d6c5b4a', author: 'Sam', message: 'Round invoice totals', url: 'https://example.com/commit/9f8e7d6c5b4a', paths: ['services/billing/round.go', 'web/app.ts'] }),
  }).then(r => r.json())
  check(reported.flagged?.length === 1 && reported.flagged[0] === 'guides/architecture.md', 'a push that changes covered code marks the page that covers it, and no other')
  await ben.page.locator('.code-box-changed', { hasText: 'Round invoice totals' }).waitFor()
  check((await ben.page.locator('.code-box-changed').innerText()).includes('services/billing/round.go'), 'a page someone has open says at once which change to its code it has not caught up with')
  await ben.page.locator('.nav-row', { has: ben.page.locator('.nav-title', { hasText: /^Architecture$/ }) }).locator('.code-mark').waitFor()
  check(true, 'the list of pages marks it too')
  await shot(ben.page, 'code-changed')

  const forPaths = await mcp('docs_for_paths', { workspace: 'handbook', repo: 'acme/billing-api', paths: ['services/billing/invoice.go', 'cmd/other/main.go'] })
  const found = forPaths.data?.documents ?? []
  check(found.length === 1 && found[0].path === 'guides/architecture.md' && found[0].summary === archSummary && found[0].code_changes?.length === 1, 'an agent about to change code finds the page that describes it, with its summary and the change it has not caught up with')
  check(forPaths.data?.uncovered?.[0] === 'cmd/other/main.go', 'and learns which files no page describes')

  // A pull request check, as the CI workflow runs it.
  const prCheck = await fetch(`${codeHook}/check`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${codeSecret}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ paths: ['services/billing/events/created.go', 'README.md'] }),
  }).then(r => r.json())
  check(prCheck.matched && prCheck.comment.startsWith('<!-- seealso-docs-check -->') && prCheck.comment.includes('[Architecture](http'), 'a pull request check lists the pages that describe the changed code, as a comment ready to post')
  check(/used by \[Release process\]\(http[^)]*release%20process\.md\)/.test(prCheck.comment), 'and the pages that depend on the event it changes')
  await ana.page.goto(`${base}/w/handbook/settings`)
  await ana.page.locator('details.pr-check summary').first().click()
  check((await ana.page.locator('details.pr-check pre').first().innerText()).includes('secrets.SEEALSO_SECRET'), 'Settings gives the GitHub Actions workflow for the check')
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)

  await ana.page.getByRole('button', { name: 'Still accurate' }).click()
  await ana.page.locator('.doc-code:not(.code-box-changed)').waitFor()
  await ben.page.locator('.doc-code:not(.code-box-changed)').waitFor()
  check(true, 'someone checks the page and says it still holds, and the mark goes, for everyone')

  // A Figma design pinned at the version agreed, with pictures of its frames.
  const frameImage = async (label, colour) =>
    Buffer.from(
      (
        await ana.page.evaluate(
          ([label, colour]) => {
            const c = document.createElement('canvas')
            c.width = 480
            c.height = 360
            const g = c.getContext('2d')
            g.fillStyle = '#fff'
            g.fillRect(0, 0, 480, 360)
            g.fillStyle = colour
            g.fillRect(24, 24, 432, 64)
            g.fillStyle = '#ddd'
            for (let i = 0; i < 3; i++) g.fillRect(24, 120 + i * 60, 432, 40)
            g.fillStyle = '#222'
            g.font = '28px sans-serif'
            g.fillText(label, 36, 66)
            return c.toDataURL('image/png').split(',')[1]
          },
          [label, colour],
        )
      ),
      'base64',
    )
  const pinLink = 'https://www.figma.com/design/AbCdEfGhIjKlMnOp/Checkout?node-id=12-34&version-id=5678'
  await ana.page.goto(`${base}/w/handbook/doc/guides/checkout.md`)
  await ana.page.getByRole('button', { name: 'Pin a Figma design' }).click()
  const pinDialog = ana.page.getByRole('dialog')
  await pinDialog.getByLabel('Title').fill('Checkout – payment step')
  await pinDialog.getByLabel('Figma link').fill(pinLink.replace(/&version-id=\d+/, ''))
  await pinDialog.getByText('opens the design as it is now').waitFor()
  check(true, 'a link without a version warns that it opens the design as it is now, and says how to copy a version link')
  await pinDialog.getByLabel('Figma link').fill(pinLink)
  await pinDialog.getByText('Version links open only for people who can edit').waitFor()
  await pinDialog.getByLabel('Version', { exact: true }).fill('Checkout v3 – approved')
  await pinDialog.getByTestId('pin-file').setInputFiles({ name: 'Payment-form.png', mimeType: 'image/png', buffer: await frameImage('Payment form', '#1f4fd8') })
  await pinDialog.getByTestId('pin-file').setInputFiles({ name: 'Card_error.png', mimeType: 'image/png', buffer: await frameImage('Card error', '#b3261e') })
  check((await pinDialog.getByLabel('Frame name').nth(1).inputValue()) === 'Card error', 'pictures added become frames named after their files')
  await pinDialog.getByLabel('Not part of this work').fill('Saved cards (later), the promo banner')
  await pinDialog.getByRole('button', { name: 'Pin', exact: true }).click()
  const pinCard = ana.page.locator('.design-pin')
  await pinCard.locator('.design-pin-frame img').nth(1).waitFor()
  check(
    (await pinCard.locator('.design-pin-version').innerText()) === 'Checkout v3 – approved' &&
      (await pinCard.locator('.design-pin-scope').innerText()).includes('Saved cards (later)') &&
      (await pinCard.getByRole('link', { name: 'Open this version in Figma' }).getAttribute('href')) === pinLink,
    'the pinned design shows its version, what is not part of the work, and a link to that version',
  )
  await ana.page.waitForFunction(() => [...document.querySelectorAll('.design-pin-frame img')].every(i => i.complete && i.naturalWidth > 0), null, { timeout: 5000 }).catch(() => {})
  check(await pinCard.locator('.design-pin-frame img').evaluateAll(imgs => imgs.length === 2 && imgs.every(i => i.naturalWidth === 480)), 'its frames show from pictures kept next to the page')
  const pinned = (await ana.api('GET', `${W}/files/guides/checkout.md`)).body.content
  check(pinned.includes('```figma-pin\ntitle: Checkout – payment step\nversion: Checkout v3 – approved\n') && pinned.includes('image: designs/checkout-payment-step/payment-form.png'), 'the pin is a block in the page’s Markdown, so git, search and agents see it')
  await pinCard.locator('summary', { hasText: 'Compare with the latest design' }).click()
  check((await pinCard.locator('.design-pin-live iframe').getAttribute('src')) === 'https://embed.figma.com/design/AbCdEfGhIjKlMnOp/Checkout?node-id=12-34&embed-host=seealso', 'the latest design can be opened beside it, without the version, and is labelled as possibly ahead of the work')
  await shot(ana.page, 'design-pin')
  const seen = await mcp('read_image', { workspace: 'handbook', path: 'guides/designs/checkout-payment-step/payment-form.png' })
  check(seen.raw?.content?.[0]?.type === 'image' && seen.raw.content[0].mimeType === 'image/png', 'an agent can look at the pinned frames')

  // Another page pins the same file under another link: the dialog says so.
  await ana.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await ana.page.getByRole('button', { name: 'Pin a Figma design' }).click()
  await pinDialog.getByLabel('Version', { exact: true }).fill('Checkout v4')
  await pinDialog.getByLabel('Figma link').fill('https://figma.com/file/AbCdEfGhIjKlMnOp/Checkout-copy?version-id=9999')
  await pinDialog.locator('.pin-elsewhere', { hasText: 'Checkout v3 – approved' }).getByRole('link', { name: 'Checkout' }).waitFor()
  check((await pinDialog.locator('.pin-elsewhere').innerText()).includes('another version'), 'pinning a design already pinned elsewhere at another version warns, with a link to that page')
  await pinDialog.getByRole('button', { name: 'Cancel' }).click()

  // Moving the pin to a new version, then unpinning.
  await ana.page.goto(`${base}/w/handbook/doc/guides/checkout.md`)
  await pinCard.getByRole('button', { name: 'Update pin' }).click()
  await pinDialog.getByLabel('Version', { exact: true }).fill('Checkout v4')
  await pinDialog.getByRole('button', { name: 'Save', exact: true }).click()
  await pinCard.locator('.design-pin-version', { hasText: 'Checkout v4' }).waitFor()
  const moved = (await ana.api('GET', `${W}/history?path=guides/checkout.md&limit=1`)).body.versions[0]
  check(moved.message.startsWith('Move the pinned design “Checkout – payment step” to (Checkout v4)') && (await pinCard.locator('.design-pin-frame img').count()) === 2, 'moving a pin to a later version is its own change in the history, and keeps its pictures')
  await pinCard.getByRole('button', { name: 'Update pin' }).click()
  await pinDialog.getByRole('button', { name: 'Unpin' }).click()
  await ana.page.getByRole('dialog').filter({ hasText: 'Unpin the design?' }).getByRole('button', { name: 'Unpin' }).click()
  await pinCard.waitFor({ state: 'detached' })
  check(!(await ana.api('GET', `${W}/files/guides/checkout.md`)).body.content.includes('figma-pin'), 'a pin can be removed')

  await ana.page.locator('.topbar').getByRole('link', { name: 'Guide' }).click()
  await ana.page.getByRole('heading', { level: 1, name: 'How to use SeeAlso' }).waitFor()
  check(await ana.page.locator('.landing-nav').getByRole('link', { name: /Open SeeAlso/ }).count() === 1, 'the guide is one click away inside the app, with a way back')

  // A page without one says so, and a person adds it there.
  await ana.page.goto(`${base}/w/handbook/doc/guides/release%20process.md`)
  await ana.page.locator('.summary-box-missing', { hasText: 'no summary yet' }).waitFor()
  await ana.page.getByRole('button', { name: 'Add a summary' }).click()
  await ana.page.getByRole('dialog').getByLabel('Summary').fill('How a release is cut, tested and shipped, step by step.')
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Save summary' }).click()
  await ana.page.locator('.doc-summary', { hasText: 'How a release is cut' }).waitFor()
  await markOf('Release process').and(ana.page.locator('.summary-current')).waitFor()
  check((await ana.api('GET', `${W}/files/guides/release%20process.md`)).body.content.split('\n---\n')[0].includes('\nsummary: How a release is cut'), 'a person adds a summary from the page, and it is saved in the front matter')
  await ana.page.goto(`${base}/w/handbook/doc/guides`)
  await ana.page.locator('.folder-item-summary', { hasText: 'How a release is cut' }).waitFor()
  check(await ana.page.locator('.folder-list .summary-mark').count() >= 3, 'a folder lists its pages with their summaries')
  await shot(ana.page, 'folder-summaries')

  // ---- organising: folders, dragging, renaming ----------------------------------------------
  console.log('\nOrganising pages and folders')
  const navRow = title => sidebar.locator('.nav-row', { has: ana.page.locator('.nav-title', { hasText: new RegExp(`^${title}$`) }) })
  const paths = async () => (await ana.api('GET', `${W}/tree`)).body.entries.map(e => e.path)
  const textOf = async path => (await ana.api('GET', `${W}/files/${encodeURI(path)}`)).body?.content
  const notice = text => ana.page.locator('.notice', { hasText: text }).last().waitFor()
  const act = async (title, action) => {
    await navRow(title).hover()
    await navRow(title).getByRole('button', { name: `Actions for ${title}` }).click()
    await ana.page.getByRole('menuitem', { name: action, exact: true }).click()
  }

  // Select a folder, make a folder in it, make a page in that.
  await navRow('Guides').locator('.nav-link').click()
  await ana.page.waitForURL(/\/doc\/guides$/)
  await sidebar.getByRole('button', { name: 'New folder' }).click()
  await dialog.getByLabel('Name').fill('Run books')
  await dialog.getByRole('button', { name: 'Create folder' }).click()
  await ana.page.getByText('This folder is empty.').waitFor()
  check(decodeURI(ana.page.url()).endsWith('/doc/guides/Run books') && await navRow('Run books').count() === 1, 'a folder is made inside the selected folder')
  await ben.page.locator('.nav-title', { hasText: 'Run books' }).waitFor()
  check(true, 'someone else sees the new folder at once')
  await ana.page.locator('main').getByRole('button', { name: 'New page' }).click()
  await dialog.getByLabel('Title').fill('On-call rota')
  check((await dialog.locator('.hint').innerText()).includes('guides/Run books/on-call-rota.md'), 'the dialog shows the file name it makes from the title')
  await shot(ana.page, 'new-page-dialog')
  await dialog.getByRole('button', { name: 'Create page' }).click()
  await ana.page.locator('.editor-surface h1', { hasText: 'On-call rota' }).waitFor()
  await ana.page.waitForFunction(() => document.activeElement?.classList.contains('editor-surface'))
  await ana.page.keyboard.type('Who is on call this week. See the ')
  await ana.page.getByRole('button', { name: 'Link', exact: true }).click()
  await ana.page.getByLabel('Address, or the path of a page in this workspace').fill('guides/release process.md')
  await ana.page.getByRole('button', { name: 'Apply' }).click()
  await ana.page.getByText('Draft stored').waitFor()
  await ana.page.getByRole('button', { name: 'Save…' }).click()
  await ana.page.getByRole('button', { name: 'Save', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/Run%20books\/on-call-rota\.md$/)
  check((await textOf('guides/Run books/on-call-rota.md')) === '# On-call rota\n\nWho is on call this week. See the [guides/release process.md](../release%20process.md)\n',
    'a new page starts with its title, typing goes under it, and a link through a name with a space is encoded')
  check(await ana.page.locator('article .prose a.broken-link').count() === 0, 'that link works')

  // Drag a page into a folder.
  await navRow('Scheduler').dragTo(navRow('Run books'))
  await notice('Moved “Scheduler” to Run books.')
  check((await paths()).includes('guides/Run books/scheduler.md') && !(await paths()).includes('guides/scheduler.md'), 'dragging a page onto a folder moves it there')

  // Drag a page that has links and a picture: they keep working, in it and in the pages that link to it.
  const before = { architecture: await textOf('guides/architecture.md'), release: await textOf('guides/release process.md') }
  await navRow('Architecture').dragTo(navRow('Run books'))
  await notice('Links in 2 pages were updated to match.')
  const movedPage = await textOf('guides/Run books/architecture.md')
  check(movedPage.includes('[release process](../release%20process.md#steps)') && movedPage.includes('![A pixel](../images/pixel.png)') && movedPage.includes('[broken link](missing.md)'),
    'the links and the picture in a dragged page are rewritten for its new place')
  check((await textOf('guides/release process.md')).includes('[guides/architecture.md](Run%20books/architecture.md)'), 'a link to the dragged page from another page follows it')
  await navRow('Architecture').locator('.nav-link').click()
  await ana.page.locator('article .prose img[alt="A pixel"]').waitFor()
  check(await ana.page.locator('article .prose img[alt="A pixel"]').evaluate(img => img.complete && img.naturalWidth > 0), 'the picture still shows on the moved page')
  await shot(ana.page, 'after-dragging')

  // The same without dragging: Move to… And back where it was, the page is what it was.
  await act('Architecture', 'Move to…')
  check(await dialog.getByRole('radio', { name: /^Run books/ }).isDisabled(), 'the folder a page is already in cannot be chosen')
  await dialog.getByRole('radio', { name: 'Guides', exact: true }).check()
  await shot(ana.page, 'move-to-dialog')
  await dialog.getByRole('button', { name: 'Move', exact: true }).click()
  await ana.page.waitForURL(/\/doc\/guides\/architecture\.md$/)
  check((await textOf('guides/architecture.md')) === before.architecture && (await textOf('guides/release process.md')) === before.release,
    'moved back with “Move to…”, both pages are byte for byte what they were')

  // Rename in place: a folder, then a file.
  await navRow('Run books').click({ button: 'right' })
  await ana.page.getByRole('menuitem', { name: 'Rename', exact: true }).waitFor()
  await shot(ana.page, 'right-click-menu')
  await ana.page.getByRole('menuitem', { name: 'Rename', exact: true }).click()
  await sidebar.locator('.nav-rename').fill('Runbooks')
  await shot(ana.page, 'renaming-in-place')
  await sidebar.locator('.nav-rename').press('Enter')
  await navRow('Runbooks').waitFor()
  check((await paths()).includes('guides/Runbooks/on-call-rota.md') && !(await paths()).some(p => p.startsWith('guides/Run books/')), 'a folder is renamed in place from the right-click menu')
  await act('Scheduler', 'Rename file')
  check(await sidebar.locator('.nav-rename').inputValue() === 'scheduler.md', 'renaming a page shows its file name')
  await sidebar.locator('.nav-rename').fill('nightly jobs')
  await sidebar.locator('.nav-rename').press('Enter')
  await notice('The name shown is still “Scheduler”')
  check((await paths()).includes('guides/Runbooks/nightly jobs.md'), 'a file is renamed and keeps its ending; the title in the page is left alone')

  // Drag out to the top level.
  const tree = sidebar.locator('.sidebar-tree')
  await navRow('Scheduler').dragTo(tree, { targetPosition: { x: 120, y: (await tree.boundingBox()).height - 16 } })
  await notice('Moved “Scheduler” to the top level.')
  check((await paths()).includes('nightly jobs.md'), 'dragging to the bottom of the list moves a page to the top level')

  // A folder into a folder, made from the right-click menu of the empty space.
  await tree.click({ button: 'right', position: { x: 120, y: (await tree.boundingBox()).height - 16 } })
  await ana.page.getByRole('menuitem', { name: 'New folder' }).click()
  await dialog.getByLabel('Name').fill('Operations')
  await dialog.getByRole('button', { name: 'Create folder' }).click()
  await ana.page.waitForURL(/\/doc\/Operations$/)
  // By hand this time, to look at the list while the folder is in the air.
  const centre = async row => {
    const box = await row.boundingBox()
    return [box.x + box.width / 2, box.y + box.height / 2]
  }
  await ana.page.mouse.move(...(await centre(navRow('Runbooks'))))
  await ana.page.mouse.down()
  await ana.page.mouse.move(...(await centre(navRow('Release process'))), { steps: 4 })
  await ana.page.mouse.move(...(await centre(navRow('Operations'))), { steps: 6 })
  await sidebar.locator('li.drop-target').waitFor()
  check(await navRow('Operations').locator('xpath=..').evaluate(li => li.classList.contains('drop-target')) && await sidebar.locator('.drop-top').isVisible(),
    'while dragging, the folder under the pointer lights up and the list offers the top level')
  await shot(ana.page, 'dragging')
  await ana.page.mouse.up()
  await notice('Moved “Runbooks” to Operations.')
  check((await textOf('Operations/Runbooks/on-call-rota.md'))?.includes('[guides/release process.md](../../guides/release%20process.md)'),
    'dragging a folder into a folder moves everything in it, and its links out of the folder follow')
  await shot(ana.page, 'folders')

  // A folder stays when the last page leaves it.
  await navRow('On-call rota').dragTo(navRow('Operations'))
  await notice('Moved “On-call rota” to Operations.')
  await navRow('Runbooks').locator('xpath=..').locator('.nav-empty').waitFor()
  check((await paths()).includes('Operations/on-call-rota.md') && (await paths()).includes('Operations/Runbooks/.gitkeep'), 'a folder stays, empty, when its last page is dragged out')

  // A file dropped in from the computer.
  const carried = await ana.page.evaluateHandle(() => {
    const data = new DataTransfer()
    data.items.add(new File(['# Dropped in\n\nFrom the desktop.\n'], 'dropped notes.md', { type: 'text/markdown' }))
    return data
  })
  await navRow('Runbooks').dispatchEvent('dragover', { dataTransfer: carried })
  check(await navRow('Runbooks').locator('xpath=..').evaluate(li => li.classList.contains('drop-target')), 'a folder lights up when a file from the computer is held over it')
  await navRow('Runbooks').dispatchEvent('drop', { dataTransfer: carried })
  await navRow('Dropped in').waitFor()
  check((await paths()).includes('Operations/Runbooks/dropped-notes.md'), 'a file dropped on a folder is added to it')

  // Someone writing in a page keeps it where it is.
  await ben.page.goto(`${base}/w/handbook/edit/Operations/on-call-rota.md`)
  await ben.page.locator('.editor-surface h1').waitFor()
  await sidebar.locator('.nav-row .avatar[title="Ben is editing this"]').waitFor()
  await navRow('On-call rota').dragTo(navRow('Guides'))
  await ana.page.locator('.notice-error', { hasText: 'Ben is editing Operations/on-call-rota.md' }).waitFor()
  check((await paths()).includes('Operations/on-call-rota.md'), 'a page someone is writing in is not moved, and the person dragging is told why')
  await ben.page.getByRole('button', { name: 'Close', exact: true }).click()
  await ben.page.waitForURL(/\/doc\//)

  // Delete a folder with everything in it, and a page.
  await act('Operations', 'Delete')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await navRow('Operations').waitFor({ state: 'detached' })
  check(!(await paths()).some(p => p.startsWith('Operations/')), 'a folder is deleted with everything in it')
  await act('Scheduler', 'Delete')
  await dialog.getByRole('button', { name: 'Delete' }).click()
  await navRow('Scheduler').waitFor({ state: 'detached' })
  check(!(await paths()).includes('nightly jobs.md'), 'a page is deleted')

  // ---- files of every kind (Phase 2) -----------------------------------------------------------
  console.log('\nPreviews, API references, drawings, server diagrams, large files')
  const fixtures = await makeFixtures()
  await ana.api('POST', `${W}/commits`, {
    base_commit: '', message: 'Add files of every kind',
    changes: [
      { path: 'files/report.pdf', content_base64: fixtures.pdf },
      { path: 'files/notes.docx', content_base64: fixtures.docx },
      { path: 'files/budget.xlsx', content_base64: fixtures.xlsx },
      { path: 'files/people.csv', content: 'name,team\nAna,Docs\nBen,Platform\n' },
      { path: 'api/pets.yaml', content: fixtures.openapi },
      { path: 'api/events.yaml', content: fixtures.asyncapi },
      { path: 'api/pets.proto', content: fixtures.proto },
      { path: 'drawings/sketch.excalidraw', content: fixtures.excalidraw },
      { path: 'drawings/boxes.drawio', content: fixtures.drawio },
      { path: 'diagrams/server.md', content: '# Server diagrams\n\n```plantuml\n@startuml\nAna -> Ben: Hello\n@enduml\n```\n\n```dbml\nTable users {\n  id int [pk]\n  name varchar\n}\n```\n' },
    ],
  })
  const open = async path => {
    await ana.page.goto(`${base}/w/handbook/doc/${path}`)
  }

  await open('diagrams/server.md')
  await ana.page.locator('.diagram[data-kind="plantuml"] img').waitFor({ timeout: 30000 })
  await ana.page.locator('.diagram[data-kind="dbml"] img').waitFor({ timeout: 30000 })
  check(true, 'PlantUML and DBML diagrams are drawn by the server')
  await shot(ana.page, 'server-diagrams')

  await open('files/report.pdf')
  await ana.page.locator('canvas.pdf-page.drawn').first().waitFor({ timeout: 20000 })
  check((await ana.page.locator('canvas.pdf-page').count()) === 2 && (await ana.page.locator('.preview-note').innerText()) === '2 pages', 'a PDF is shown page by page')
  await shot(ana.page, 'pdf')

  await open('files/notes.docx')
  await ana.page.locator('.office-doc h1', { hasText: 'Meeting notes' }).waitFor({ timeout: 20000 })
  check((await ana.page.locator('.office-doc').innerText()).includes('Decisions were made.'), 'a Word document is shown as a page')
  await shot(ana.page, 'word')

  await open('files/budget.xlsx')
  await ana.page.locator('.sheet td', { hasText: 'Travel' }).waitFor({ timeout: 20000 })
  await ana.page.getByRole('tab', { name: 'Summary' }).click()
  await ana.page.locator('.sheet td', { hasText: 'Total' }).waitFor()
  check(true, 'a spreadsheet is shown as a table, one tab per sheet')
  await shot(ana.page, 'spreadsheet')
  await open('files/people.csv')
  await ana.page.locator('.sheet td', { hasText: 'Platform' }).waitFor({ timeout: 20000 })
  check(true, 'a CSV file is shown as a table')

  await open('api/pets.yaml')
  const scalar = ana.page.frameLocator('iframe.sandbox-frame')
  await scalar.getByRole('heading', { name: 'List all pets' }).waitFor({ timeout: 30000 })
  check(await ana.page.locator('iframe.sandbox-frame').getAttribute('sandbox') === 'allow-scripts allow-popups', 'an OpenAPI description is shown as a reference, in a sandbox')
  await shot(ana.page, 'openapi')
  await open('api/events.yaml')
  await ana.page.frameLocator('iframe.sandbox-frame').getByText('user/signedup').filter({ visible: true }).first().waitFor({ timeout: 30000 })
  check(true, 'an AsyncAPI description is shown as a reference')
  await shot(ana.page, 'asyncapi')
  await open('api/pets.proto')
  await ana.page.locator('.proto-service h2', { hasText: 'PetStore' }).waitFor({ timeout: 20000 })
  check(await ana.page.locator('.proto-message a[href="#proto-pets.v1.Pet"]').count() > 0, 'a Protobuf file is shown as tables, with types linked to their definitions')
  await shot(ana.page, 'protobuf')

  await open('drawings/sketch.excalidraw')
  await ana.page.locator('.drawing img').waitFor({ timeout: 30000 })
  check(await ana.page.locator('.drawing img').evaluate(img => img.naturalWidth > 50), 'an Excalidraw drawing is shown as a picture')
  await shot(ana.page, 'excalidraw')
  await open('drawings/boxes.drawio')
  await ana.page.frameLocator('iframe.sandbox-frame').locator('svg').first().waitFor({ timeout: 30000 })
  check(true, 'a draw.io diagram is shown with the draw.io viewer, in a sandbox')
  await shot(ana.page, 'drawio')

  // A video, uploaded from the menu: kept in the large-file store, played with seeking.
  await open('files/report.pdf')
  await sidebar.getByLabel('Show images and other files').check()
  const choosing = ana.page.waitForEvent('filechooser')
  await act('Files', 'Upload files…')
  await (await choosing).setFiles({ name: 'demo.mp4', mimeType: 'video/mp4', buffer: fixtures.video })
  await navRow('demo.mp4').waitFor({ timeout: 20000 })
  const afterUpload = await ana.api('GET', `${W}/tree`)
  check(afterUpload.body.entries.some(e => e.path === 'files/demo.mp4' && e.media), 'an uploaded video goes to the large-file store')
  const ranged = await ana.context.request.get(`${base}${W}/raw/files/demo.mp4`, { headers: { Range: 'bytes=0-9' } })
  check(ranged.status() === 206 && (await ranged.body()).length === 10, 'a video can be read from the middle (range requests), so it can be seeked')
  await open('files/demo.mp4')
  await ana.page.locator('video').evaluate(v => new Promise((ok, fail) => (v.readyState >= 1 ? ok() : ((v.onloadedmetadata = ok), (v.onerror = () => fail(new Error('the video did not load')))))))
  check(await ana.page.locator('video').evaluate(v => v.duration > 0.5), 'the video plays in the page')
  await shot(ana.page, 'video')

  // Without Google sign-in configured, nothing offers to link a Google Doc.
  await navRow('Files').hover()
  await navRow('Files').getByRole('button', { name: 'Actions for Files' }).click()
  await ana.page.getByRole('menuitem', { name: 'Upload files…' }).waitFor()
  check((await ana.page.getByRole('menuitem', { name: /Google Doc/ }).count()) === 0, 'linking Google Docs is not offered when the server cannot do it')
  await ana.page.keyboard.press('Escape')
  await sidebar.getByLabel('Show images and other files').uncheck()

  // ---- reviewers, proposals, comments ------------------------------------------------------------
  console.log('\nReviewers, proposals and comments')
  const policy = '# Leave\n\nEveryone gets twenty-five days of paid leave each year.\n\nAsk your lead two weeks ahead for anything longer than a week.\n'
  check((await ana.api('POST', `${W}/commits`, { base_commit: '', message: 'Add the leave policy', changes: [{ path: 'policies/leave.md', content: policy }] })).status === 201, 'a policy page is added')
  await ana.page.goto(`${base}/w/handbook/settings`)
  await ana.page.getByRole('button', { name: 'Change the rules' }).click()
  await ana.page.getByLabel('Reviewer rules').fill('# Policies are approved by Ana\n/policies/  ana@example.com\n')
  await ana.page.getByRole('button', { name: 'Save rules' }).click()
  await ana.page.locator('.reviewer-rules td', { hasText: 'ana@example.com' }).waitFor()
  check((await ana.api('GET', `${W}/files/.seealso/reviewers`)).body?.content?.includes('/policies/'), 'an administrator sets reviewers for a folder in Settings, and the rules are kept in the workspace')
  await shot(ana.page, 'reviewer-rules')

  // Ben is not a reviewer there: saving becomes proposing.
  await ben.page.goto(`${base}/w/handbook/edit/policies/leave.md`)
  await ben.page.getByRole('button', { name: 'Propose…' }).waitFor()
  check(true, 'in a reviewed folder, the editor offers to propose instead of saving')
  await ben.page.locator('.editor-surface p', { hasText: 'twenty-five' }).click()
  await ben.page.keyboard.press('End')
  await ben.page.keyboard.type(' Unused days carry over.')
  await ben.page.getByText('Draft stored').waitFor()
  await ben.page.getByRole('button', { name: 'Propose…' }).click()
  const benDialog = ben.page.getByRole('dialog')
  check((await benDialog.innerText()).includes('approved by ana@example.com'), 'the dialog says who will approve the change')
  await benDialog.getByLabel('Title').fill('Let unused leave carry over')
  await benDialog.getByLabel('Why, for the reviewer (optional)').fill('People lose days they could not take.')
  await shot(ben.page, 'propose-dialog')
  await benDialog.getByRole('button', { name: 'Propose', exact: true }).click()
  await ben.page.waitForURL(/\/proposals\/\d+$/)
  const proposalUrl = ben.page.url()
  check((await ana.api('GET', `${W}/files/policies/leave.md`)).body.content === policy, 'the page itself stays as it was until the proposal is accepted')
  const sneaked = await ben.api('POST', `${W}/commits`, { base_commit: '', message: 'Sneak it in', changes: [{ path: 'policies/leave.md', content: policy + 'More.\n' }] })
  check(sneaked.status === 403 && sneaked.body?.error?.code === 'review_required', `a direct save to a reviewed folder is refused (${sneaked.status})`)

  // Ana finds it in her inbox, asks for changes.
  await ana.page.goto(`${base}/w/handbook/doc/README.md`)
  await ana.page.getByRole('button', { name: /^Waiting for you: 1$/ }).click()
  await shot(ana.page, 'inbox-review')
  await ana.page.getByRole('dialog', { name: 'Waiting for you' }).getByRole('link', { name: /Let unused leave carry over/ }).click()
  await ana.page.waitForURL(proposalUrl)
  const reviewBox = ana.page.getByRole('region', { name: 'Review' })
  await reviewBox.waitFor()
  check((await reviewBox.innerText()).includes('needs ana@example.com'), 'the proposal shows which paths need whose approval')
  await ana.page.getByRole('button', { name: 'Ask for changes' }).click()
  await ana.page.locator('.review-box.review-changes').waitFor()
  check(await ana.page.getByRole('button', { name: /accept/i }).isDisabled(), 'a request for changes blocks accepting')
  await ana.page.getByLabel('Comment on this proposal').fill('Please say how many days can carry over.')
  await ana.page.locator('.proposal-discussion').getByRole('button', { name: 'Comment', exact: true }).click()
  await ana.page.locator('.proposal-discussion .comment-body', { hasText: 'how many days' }).waitFor()

  // Ben changes the proposal; Ana's earlier review no longer counts.
  await ben.page.locator('.review-box.review-changes').waitFor()
  await ben.page.locator('.proposal-discussion .comment-body', { hasText: 'how many days' }).waitFor()
  check(true, 'the author sees the request and the discussion live')
  await ben.page.locator('.changed-file-edit').first().click()
  await ben.page.locator('.editor-surface p', { hasText: 'carry over' }).click()
  await ben.page.keyboard.press('End')
  await ben.page.keyboard.type(' Up to five days.')
  await ben.page.getByRole('button', { name: 'Save to the proposal…' }).click()
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Save', exact: true }).click()
  await ben.page.waitForURL(proposalUrl)
  await ana.page.locator('.review-list', { hasText: 'on an earlier version' }).waitFor()
  check(true, 'a new version of the proposal makes earlier reviews stale')
  await ana.page.locator('.changed-file .rendered-diff ins', { hasText: 'Up to five days.' }).waitFor()
  check(true, 'the reviewer sees the new version of the change')
  await shot(ana.page, 'proposal-review')
  await ana.page.getByRole('button', { name: 'Approve and accept' }).click()
  await ana.page.getByRole('dialog').getByRole('button', { name: 'Accept', exact: true }).click()
  await ana.page.waitForURL(/\/proposals$/)
  check((await ana.api('GET', `${W}/files/policies/leave.md`)).body.content.includes('Unused days carry over. Up to five days.'), 'the reviewer approves and accepts, and the page has the change')

  // A new page in the reviewed folder starts as a draft to propose.
  await ben.page.goto(`${base}/w/handbook/doc/policies`)
  await ben.page.getByRole('navigation', { name: 'Pages' }).getByRole('button', { name: 'New page' }).click()
  await ben.page.getByRole('dialog').getByLabel('Title').fill('remote work.md')
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Create page' }).click()
  await ben.page.waitForURL(/\/edit\/policies\/remote%20work\.md$/)
  await ben.page.getByRole('button', { name: 'Propose…' }).waitFor()
  check(true, 'a new page in a reviewed folder opens as a draft to propose')

  // Comments on a passage.
  await ana.page.goto(`${base}/w/handbook/doc/policies/leave.md`)
  await ana.page.locator('.prose p', { hasText: 'twenty-five' }).waitFor()
  await ana.page.evaluate(() => {
    const p = [...document.querySelectorAll('.prose p')].find(e => e.textContent.includes('twenty-five'))
    const node = [...p.childNodes].find(n => n.nodeType === 3 && n.data.includes('twenty-five'))
    const at = node.data.indexOf('twenty-five days')
    const r = document.createRange()
    r.setStart(node, at)
    r.setEnd(node, at + 'twenty-five days'.length)
    getSelection().removeAllRanges()
    getSelection().addRange(r)
  })
  await ana.page.locator('.selection-comment').click()
  const panel = ana.page.getByRole('complementary', { name: 'Comments' })
  await panel.getByLabel('Comment on this passage').fill('Is this the same in every country?')
  await panel.getByRole('button', { name: 'Comment', exact: true }).click()
  await panel.locator('.comment-body', { hasText: 'every country' }).waitFor()
  const marked = await ana.page.evaluate(() => {
    const h = CSS.highlights.get('seealso-comment-active')
    return h ? [...h].map(r => r.toString()).join('|') : ''
  })
  check(marked === 'twenty-five days', 'the commented passage is highlighted in the page')
  await shot(ana.page, 'comment-on-passage')
  await ana.page.goto(`${base}/w/handbook/doc/README.md`) // away, so Ben's reply is unread

  await ben.page.goto(`${base}/w/handbook/doc/policies/leave.md`)
  const commentsButton = ben.page.getByRole('button', { name: /^Comments/ })
  await commentsButton.locator('.count', { hasText: '1' }).waitFor()
  check(true, 'the page shows how many open comments it has')
  // An icon in the margin, level with the passage, opens its thread.
  const marker = ben.page.locator('.comment-marker')
  await marker.waitFor()
  const markerBox = await marker.boundingBox()
  const passageBox = await ben.page.locator('.prose p', { hasText: 'twenty-five' }).boundingBox()
  check(markerBox.x >= passageBox.x + passageBox.width - 4 && markerBox.y < passageBox.y + passageBox.height && markerBox.y + markerBox.height > passageBox.y, 'a commented passage has a comment icon in the margin beside it')
  await shot(ben.page, 'comment-marker')
  await marker.click()
  const benPanel = ben.page.getByRole('complementary', { name: 'Comments' })
  await benPanel.locator('.thread-active .comment-body', { hasText: 'every country' }).waitFor()
  check(await ben.page.locator('.comment-marker.current').count() === 1, 'clicking the icon opens that thread')
  await benPanel.getByRole('button', { name: 'Reply' }).click()
  await benPanel.getByLabel('Reply').fill('No, Germany has thirty.')
  await benPanel.getByRole('button', { name: 'Reply', exact: true }).click()
  await benPanel.locator('.comment-body', { hasText: 'thirty' }).waitFor()

  await ana.page.getByRole('button', { name: /^Waiting for you: 1$/ }).waitFor()
  await ana.page.getByRole('button', { name: /^Waiting for you/ }).click()
  await ana.page.getByRole('dialog', { name: 'Waiting for you' }).getByRole('link', { name: /Germany has thirty/ }).click()
  await ana.page.waitForURL(/\/doc\/policies\/leave\.md#thread-/)
  const activeThread = ana.page.locator('.comments-panel .thread-active')
  await activeThread.locator('.comment-body', { hasText: 'thirty' }).waitFor()
  check(true, 'a reply shows in the inbox and opens its thread on the page')
  await activeThread.getByRole('button', { name: 'Resolve' }).click()
  await ana.page.getByRole('button', { name: 'Show 1 resolved' }).waitFor()
  await ana.page.getByRole('button', { name: 'Nothing waiting for you' }).waitFor()
  check(true, 'resolving the thread leaves nothing waiting')
  await ana.page.locator('.comment-marker').waitFor({ state: 'detached' })
  check(true, 'a resolved thread has no icon in the margin')
  await shot(ana.page, 'comment-resolved')

  // ---- people and roles ----------------------------------------------------------------------------
  console.log('\nPeople and roles')
  await ana.page.goto(`${base}/w/handbook/settings`)
  const people = ana.page.locator('.settings-section', { has: ana.page.getByRole('heading', { name: 'People' }) })
  await people.getByLabel('Add someone by email').fill('dana@example.com')
  await people.getByRole('combobox', { name: /^As\b/ }).selectOption('editor')
  await people.getByRole('button', { name: 'Add', exact: true }).click()
  await people.locator('tr', { hasText: 'dana@example.com' }).getByText('has not signed in yet').waitFor()
  check(true, 'an administrator adds someone who has not signed in yet')

  // Ben, reading a page, becomes a viewer: his page changes at once.
  await ben.page.goto(`${base}/w/handbook/doc/policies/leave.md`)
  await ben.page.getByRole('link', { name: 'Edit' }).waitFor()
  await people.getByLabel('Add someone by email').fill('ben@example.com')
  await people.getByRole('combobox', { name: /^As\b/ }).selectOption('viewer')
  await people.getByRole('button', { name: 'Add', exact: true }).click()
  await people.getByLabel('Role of Ben').waitFor()
  await ben.page.getByRole('link', { name: 'Edit' }).waitFor({ state: 'detached' })
  check((await ben.api('POST', `${W}/commits`, { base_commit: '', message: 'x', changes: [{ path: 'x.md', content: 'x\n' }] })).status === 403, 'a viewer can no longer save, and the Edit button is gone from the page he has open')
  await shot(ana.page, 'people')

  // ---- the Scratchpad ------------------------------------------------------------------------------
  console.log('\nThe Scratchpad')
  // Ben, a viewer, still starts a note, and Ana writes in it with him.
  await ben.page.getByRole('button', { name: 'New note in the Scratchpad' }).click()
  await ben.page.getByRole('dialog').getByLabel('Title').fill('Onboarding plan')
  await ben.page.getByRole('dialog').getByRole('button', { name: 'Create note' }).click()
  await ben.page.waitForURL(/\/w\/handbook\/scratch\/[0-9a-f-]{36}$/)
  const noteUrl = ben.page.url()
  await ben.page.locator('.editor-surface[contenteditable="true"] h1', { hasText: 'Onboarding plan' }).waitFor()
  await ben.page.locator('.editor-surface h1').click()
  await ben.page.keyboard.press('End')
  await ben.page.keyboard.press('Enter')
  await ben.page.keyboard.type('Ben drafts the first week.')
  await ben.page.locator('.edit-status-saved').waitFor()
  check(true, 'a viewer starts a note in the Scratchpad and writes in it, and it is kept without a Save')
  check(await ben.page.getByRole('button', { name: /Move to pages/ }).count() === 0, 'a viewer cannot move a note into the pages')

  await ana.page.goto(`${base}/w/handbook/doc/README.md`)
  const noteInSidebar = ana.page.locator('.scratch-notes .nav-row', { hasText: 'Onboarding plan' })
  await noteInSidebar.locator('.avatar[title^="Ben"]').waitFor()
  check(true, 'the note is listed in everyone’s sidebar under the pages, with who is in it')
  await noteInSidebar.getByRole('link').click()
  // Opened from the list, a note is for reading first, and says who is writing in it.
  await ana.page.locator('.scratch-view .prose p', { hasText: 'Ben drafts the first week.' }).waitFor()
  await ana.page.locator('.banner', { hasText: 'Ben is writing in this note' }).waitFor()
  check(await ana.page.locator('.editor-surface').count() === 0, 'a note opens for reading, and says who is writing in it')
  await ben.page.keyboard.type(' Monday is setup.')
  await ana.page.locator('.scratch-view .prose p', { hasText: 'Monday is setup.' }).waitFor()
  check(true, 'what Ben writes shows in Ana’s view as he goes')
  await shot(ana.page, 'scratchpad-reading')
  await ana.page.getByRole('button', { name: 'Edit with them' }).click()
  await ana.page.locator('.editor-surface[contenteditable="true"] p', { hasText: 'Ben drafts the first week.' }).click()
  await ana.page.keyboard.press('End')
  await ana.page.keyboard.type(' Ana adds the second week.')
  await ben.page.locator('.editor-surface p', { hasText: 'Ana adds the second week.' }).waitFor()
  await ana.page.locator('.edit-peers .avatar[title="Ben"]').waitFor()
  check(true, 'Ana joins the note and they write in it together')
  await ben.page.getByRole('button', { name: 'Done' }).click()
  await ben.page.locator('.scratch-view .prose p', { hasText: 'Ana adds the second week.' }).waitFor()
  check(await ben.page.locator('.editor-surface').count() === 0, 'Done goes back to reading the note, with everything written so far')
  await ana.page.locator('.edit-status-saved').waitFor()
  await shot(ana.page, 'scratchpad-note')

  // Ana, an editor, makes it a page.
  await ana.page.getByRole('button', { name: /Move to pages/ }).click()
  const moveDialog = ana.page.getByRole('dialog')
  await moveDialog.getByRole('radio', { name: /Guides/ }).check()
  check(await moveDialog.getByLabel('File name').inputValue() === 'onboarding-plan.md', 'the file name is suggested from the note’s title')
  await shot(ana.page, 'scratchpad-move')
  await moveDialog.getByRole('button', { name: 'Move to pages' }).click()
  await ana.page.waitForURL(/\/doc\/guides\/onboarding-plan\.md$/)
  const madePage = (await ana.api('GET', `${W}/files/guides/onboarding-plan.md`)).body?.content ?? ''
  check(madePage.includes('Ben drafts the first week. Monday is setup. Ana adds the second week.'), 'moving it makes a page in the chosen folder, with what both wrote')
  await ben.page.locator('.banner', { hasText: 'moved this note to the pages' }).waitFor()
  check(await ben.page.locator('.editor-surface').count() === 0 && (await ben.page.locator('.prose').innerText()).includes('Ana adds the second week.'), 'Ben’s note turns read only and points at the new page')
  await ana.page.locator('.scratch-notes .nav-row', { hasText: 'Onboarding plan' }).waitFor({ state: 'detached' })
  check(true, 'a moved note leaves the sidebar')
  await ben.page.getByRole('link', { name: 'Open the page' }).click()
  await ben.page.waitForURL(/\/doc\/guides\/onboarding-plan\.md$/)
  await ben.page.goto(noteUrl)
  await ben.page.locator('.banner', { hasText: 'moved this note to the pages' }).waitFor()
  await ben.page.goto(`${base}/w/handbook/scratch`)
  await ben.page.locator('.recent-changes li', { hasText: 'Onboarding plan' }).waitFor()
  check(true, 'the Scratchpad page lists the moved note under “Moved to the pages”')
  await shot(ben.page, 'scratchpad')
  await ben.page.goto(`${base}/w/handbook/doc/policies/leave.md`)
  await ana.page.goto(`${base}/w/handbook/settings`)

  // Only members can see the workspace now; Ben is removed and loses it at once.
  await people.getByLabel('Everyone else who signs in').selectOption('none')
  await ana.page.getByText('Everyone else who signs in cannot see this workspace.').waitFor()
  await people.getByRole('button', { name: 'Remove Ben' }).click()
  await ben.page.getByRole('heading', { name: 'No such workspace' }).waitFor()
  check((await ben.api('GET', W)).status === 404, 'removed from a private workspace, Ben can no longer open it, and the page he had open says so')
  await shot(ben.page, 'no-access')
  await people.getByLabel('Everyone else who signs in').selectOption('editor')

  // The installation's administrators.
  await ana.page.getByRole('button', { name: 'Account: Ana' }).click()
  await ana.page.getByRole('menuitem', { name: 'People and administrators' }).click()
  await ana.page.waitForURL(/\/people$/)
  await ana.page.getByRole('checkbox', { name: 'Ana is an administrator' }).waitFor()
  check(await ana.page.getByRole('checkbox', { name: 'Ana is an administrator' }).isChecked(), 'administrators of the installation are listed, and chosen, on the People page')
  await shot(ana.page, 'instance-people')

  // The app's own pages have a Content-Security-Policy.
  const pageRes = await ana.context.request.get(`${base}/w/handbook`)
  const csp = pageRes.headers()['content-security-policy'] ?? ''
  check(csp.includes("script-src 'self'") && csp.includes("frame-ancestors 'none'"), 'the app is served with a Content-Security-Policy')

  // ---- other windows ----------------------------------------------------------------------------
  console.log('\nLinks check, narrow and dark windows')
  await ana.page.goto(`${base}/w/handbook/settings`)
  await ana.page.getByRole('button', { name: 'Check links' }).click()
  await ana.page.locator('td code', { hasText: 'missing.md' }).waitFor()
  check(true, 'the link check finds the broken link')

  const phone = await person('Ana (phone)', { viewport: { width: 390, height: 780 }, storageState: await ana.context.storageState() })
  await phone.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await phone.page.locator('.prose h1').waitFor()
  await phone.page.locator('.diagram[data-kind="graphviz"] img').waitFor({ timeout: 30000 })
  check(await phone.page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'a page fits a phone without sideways scrolling')
  await shot(phone.page, 'phone')
  await phone.page.getByRole('button', { name: 'Pages' }).click()
  await phone.page.locator('.nav-title', { hasText: 'Release process' }).waitFor()
  await shot(phone.page, 'phone-navigation')

  const dark = await person('Ana (dark)', { colorScheme: 'dark', storageState: await ana.context.storageState() })
  await dark.page.goto(`${base}/w/handbook/doc/guides/architecture.md`)
  await dark.page.locator('.diagram[data-kind="graphviz"] img').waitFor({ timeout: 30000 })
  await shot(dark.page, 'dark')
  await dark.page.goto(`${base}/w/handbook/edit/guides/release%20process.md`)
  await dark.page.locator('.code-block-preview svg').waitFor({ timeout: 20000 })
  await shot(dark.page, 'dark-editor')
  await dark.page.getByRole('button', { name: 'Close', exact: true }).click()
  await dark.page.waitForURL(/\/doc\//)
} catch (error) {
  problems.push(`stopped: ${error.message.split('\n')[0]}`)
  console.log(`\n  STOPPED: ${error.message}`)
  await shot(ana.page, 'failure-ana').catch(() => {})
  await shot(ben.page, 'failure-ben').catch(() => {})
} finally {
  await browser.close()
}

console.log(problems.length ? `\n${problems.length} problem(s):\n${problems.map(p => `  - ${p}`).join('\n')}` : '\nAll checks passed.')
console.log(`Screenshots: ${shots}`)
process.exit(problems.length ? 1 : 0)
