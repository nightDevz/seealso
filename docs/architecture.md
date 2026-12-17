# How SeeAlso is built

For people who want to change the code or know how it works. To run it, start with the [README](../README.md).

## Where things are

```
cmd/seealso         the server's entry point and configuration
internal/gitstore   git, driven through the git binary: commits without a checkout, merges, HTTP
internal/store      Postgres: people, tokens, drafts, the search index, remotes, proposals, reviews, comments
internal/review     the reviewer rules and the git pre-receive hook that enforces them
internal/markdown   titles, headings and links of a Markdown file
internal/core       the rules: every change, from any source, goes through here
internal/media      the large-file store: S3 or disk, Git LFS pointers
internal/server     the HTTP API, the live channel and the relay for editing together (WebSocket), git over HTTP, Google sign-in, roles, the security policy
internal/mcpserver  the MCP tools
web/                the web app: React, Tiptap for the rich editor, CodeMirror for source
web/src/viewers     previews of files: pdf.js, mammoth, SheetJS, Excalidraw, Scalar, AsyncAPI, draw.io
spikes/             the two experiments from before Phase 1 that the design rests on
```

## Design decisions

These decisions shape most of the code.

**Git holds the content, Postgres holds everything else.** Pages, images and their history live in one bare git repository per workspace. Postgres holds what git cannot: who people are, drafts, the search index, sync state. The search index can be rebuilt from git, and is at startup if it has fallen behind.

**One path for changes.** A save in the browser, a git push, an agent's edit and a sync from GitHub all end in the same function (`core.HeadChanged`), which updates the index, tells open browsers, and pushes to remotes. A change that arrives while someone is editing is merged into that person's draft with a three-way merge, the same way for every source.

**A folder is a path, with one exception.** Git stores files, not folders, so a folder exists because something is in it. A folder that is made empty, or emptied by moving or deleting, is kept with an empty `.gitkeep` file, which the web app does not show. A move (`core.Move`) is one commit that also rewrites the relative links inside the moved pages and the links to them from other pages (`markdown.RewriteLinks`, which changes link destinations and nothing else), and takes an unsaved draft along with its page.

**Other people's viewers run in a sandbox.** The API references (Scalar, AsyncAPI) and the draw.io viewer are large third-party programs fed with whatever is in a file. They run in iframes (the server's `/sandbox` page, given its document by `postMessage`) with no access to this site (no cookies, no API) and a policy that lets them load nothing but their own script from this server; the OpenAPI reference may call only the servers its description lists, for "try it". Scalar's telemetry is off. Excalidraw's fonts and the draw.io viewer are served from this server, not a CDN: Excalidraw lists a CDN as a fallback for its fonts, and the browser did use it, so the build replaces that fallback with this server (`web/vite.config.ts`), and stops if a new Excalidraw version moves it. Diagrams drawn by Kroki, D2 and Graphviz are shown as images, so nothing in them can run.

**The app has a Content-Security-Policy**, a second line of defence behind DOMPurify (`internal/server/csp.go`). Scripts only from this server, no `eval`; inline styles are allowed (Mermaid puts `<style>` in its diagrams); pictures may come from any `https` address, because Markdown pages show pictures from elsewhere; requests go only to this server. The viewers could not run under it inside a `srcdoc` frame, which inherits the page's policy; that is why they run in `/sandbox`, which has a policy of its own.

**The rich editor does not rewrite what you did not touch.** A rich editor cannot represent every Markdown construct, and its own output reformats what it can. So a save copies the original text of every block that was not changed and generates Markdown only for the blocks that were (`web/src/editor/engine.ts`). A page nobody edited is saved byte for byte, and changing one sentence changes one paragraph in the file and in the diff. Raw HTML and front matter are never parsed by the editor; they are kept as written. Before saving, the new text is parsed again and compared with what the editor shows, and if they differ the person is told which part.

**Editing together is a shared document, relayed.** Everyone in a page's rich editor holds the same [Yjs](https://yjs.dev) document (a CRDT): each edit is an update that can be applied in any order and all copies come out the same. The server does not read the updates (`internal/server/collab.go`): it keeps those of each page being edited, hands them to whoever joins, and passes each new one to everyone else; the room ends when its last person leaves, and the next person starts it again from the stored draft. The browsers still turn the document into Markdown and store it as the draft as they type, with the same care for untouched blocks: the text the document was loaded from travels inside it, so everyone writes back from the same one. One of them, the leader, folds changes saved elsewhere into the shared document; a clash makes that person hold the page alone until it is settled. The Markdown source editor holds the page alone too, because two representations of one page cannot be edited at once.

**A change is shown as readers see it.** Both versions of a page are rendered, and the blocks at the top level (paragraphs, headings, lists, tables) are compared as whole units (`web/src/markdown/rendereddiff.ts`). A block that is the same in both is shown once. Where a block was replaced by one of the same kind that shares at least three words in ten, the words inside are compared, and the new block is shown with insertions underlined and the removed words put back where they were, struck through; a block rewritten entirely is shown twice, as removed and added. Code blocks and diagrams are compared as text, not drawn. The Markdown line view is always a switch away, and is the only view for files that are not Markdown.

**Summaries are front matter, staleness is in the index.** A summary is the `summary:` key of a page's front matter, so it is versioned, reviewed in proposals and present in a clone; the server writes it for agents without touching the rest of the file (`internal/markdown/summary.go`). The search index keeps each page's summary and a hash of its text, plus the hash the text had when the summary was last written or confirmed. They differ when the text changed under an unchanged summary, which is what "stale" means. An agent's direct save with a summary confirms it.

**Scratchpad notes are rows, not files.** A note is a row in Postgres (`internal/core/scratch.go`), written in the same shared editor as a page, with its own room in the relay. Whoever types stores the note's Markdown a moment later, and its title follows its first heading. Moving a note saves it as a page through the same path as any other save, so reviewers apply; its links, written as if from the top of the workspace, are rewritten for the folder it goes into.
