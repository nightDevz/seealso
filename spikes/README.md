# Spikes

Two throwaway experiments that test the riskiest assumptions in the plan. Neither is product code.

## markdown-roundtrip

**Question:** if someone opens a Markdown file in the rich editor and saves it, how much of the file gets rewritten?

```sh
cd markdown-roundtrip
npm install
node run.mjs                      # the bundled corpus
node run.mjs path/to/your/doc.md  # plus your own files
```

It loads each file into an unmounted Tiptap 3.35.2 editor and saves it two ways:

- **Plain save:** Tiptap's own `getMarkdown()`.
- **Block-preserving save** (`engine.mjs`): copies the original source of every top-level block that still matches, and serializes only the blocks that changed.

**Result (40 constructs, 7 documents, 30 simulated edits):**

| | Plain save | Block-preserving save |
|---|---|---|
| Unedited constructs saved byte-for-byte | 15 of 40 | 40 of 40 |
| Unedited constructs whose meaning changed | 5 of 40 | 0 |
| Unedited documents saved byte-for-byte | 0 of 7 | 7 of 7 |
| Lines touched by 30 one-block edits | 3660 | 229 |
| Saved file reloads to the edited document | 14 of 30 | 28 of 30 |

The five constructs a plain save damages are raw HTML blocks, inline HTML, HTML comments, front matter, and adjacent lists with different bullet characters.

The two remaining failures are a Tiptap serializer bug: bold code followed directly by more code (`` **`a`**`b` ``) is written back incorrectly. It only bites when that block itself is edited.

Known limits: a list or table is one block, so editing one item rewrites the whole list or table. `engine.mjs` calls three internal methods of Tiptap's Markdown manager, so it is tied to this Tiptap version.

## git-server

**Question:** can a Go service use the git binary to save files without a checkout, merge saves that raced each other, and let people clone and push against it?

```sh
cd git-server
go test -race ./...
```

**Result:** yes. The tests cover:

- Saving, deleting, reading, listing and history on a bare repository.
- A save based on an old version: merged automatically when it touches another file or another part of the same file, refused with the conflicting file names when it touches the same lines.
- Twelve saves at once: all land, none overwrites another.
- Merging an outside change into an open draft (`MergeFile`).
- Clone, local commit, push and pull over HTTP through git's own backend.

Needs git 2.38 or newer on the server. Not covered: authentication in front of the HTTP endpoint, telling the app about a push (hooks), large files, and speed on big repositories.
