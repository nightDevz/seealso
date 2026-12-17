// The rich editor: what you see is the page, and what is saved is Markdown.
//
// With a shared document (`collab`), the editor's content is the live document
// everyone editing the page shares, and other people's cursors show in it.
// The one who joins an empty room loads the text in; the others find it there.
import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState } from 'react'
import { EditorContent, useEditor, useEditorState } from '@tiptap/react'
import { EditorState } from '@tiptap/pm/state'
import type { Editor } from '@tiptap/core'
import { Collaboration } from '@tiptap/extension-collaboration'
import { CollaborationCaret } from '@tiptap/extension-collaboration-caret'
import { ySyncPluginKey, yUndoPluginKey } from '@tiptap/y-tiptap'
import {
  Bold, Code, Columns3, Heading1, Heading2, Heading3, ImagePlus, Italic, Link2, List, ListChecks, ListOrdered, Minus, Pilcrow, Quote, Redo2, Rows3,
  Frame, SquareCode, Strikethrough, Table, Trash2, Undo2, Workflow,
} from 'lucide-react'
import { figmaEmbedUrl } from '../markdown/figma'
import { Menu, PromptDialog, avatarColour, notifyError } from '../components/ui'
import { decodeLink, dirname, encodeLink, isExternal, joinPath, relativePath, resolvePath } from '../paths'
import { useWorkspace } from '../workspace'
import type { CollabProvider } from './collab'
import { keepHtmlVerbatim, load, prepare, save, saveBody, verify, type Loaded, type Verdict } from './engine'
import { codeLanguages, diagramTemplates, webExtensions } from './extensions'
import { treeLang, treeTemplate } from '../markdown/decisiontree'

export interface RichEditorHandle {
  /** The whole file, as it would be saved now. */
  getText(): string
  /** Whether the saved text will read back as what is shown. */
  check(): Verdict
  /** Scrolls to and selects a top-level block, by position. */
  reveal(index: number): void
  /** Puts other text in, for everyone: a merge result. What is not written yet is kept by the merge, not here. */
  replace(text: string, base: string): void
}

interface Props {
  initial: string
  /** The version `initial` is based on. */
  base: string
  path: string
  /** The content changed. `local`: by this person, not by someone else in the shared document. */
  onChange(local: boolean): void
  /** The shared document to edit in, if the page is edited together. */
  collab?: CollabProvider | null
}

function ToolButton({ label, active, disabled, onClick, children }: { label: string; active?: boolean; disabled?: boolean; onClick(): void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      className={`tool${active ? ' active' : ''}`}
      title={label}
      aria-label={label}
      aria-pressed={active}
      disabled={disabled}
      onMouseDown={e => e.preventDefault()} // keep the selection in the document
      onClick={onClick}
    >
      {children}
    </button>
  )
}

function Toolbar({ editor, onLink, onImage, onFigma }: { editor: Editor; onLink(): void; onImage(): void; onFigma?(): void }) {
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      bold: e.isActive('bold'),
      italic: e.isActive('italic'),
      strike: e.isActive('strike'),
      code: e.isActive('code'),
      link: e.isActive('link'),
      h1: e.isActive('heading', { level: 1 }),
      h2: e.isActive('heading', { level: 2 }),
      h3: e.isActive('heading', { level: 3 }),
      paragraph: e.isActive('paragraph'),
      bullet: e.isActive('bulletList'),
      ordered: e.isActive('orderedList'),
      task: e.isActive('taskList'),
      quote: e.isActive('blockquote'),
      codeBlock: e.isActive('codeBlock'),
      table: e.isActive('table'),
      canUndo: e.can().undo(),
      canRedo: e.can().redo(),
    }),
  })
  const run = () => editor.chain().focus()
  const size = 17
  return (
    <div className="toolbar" role="toolbar" aria-label="Formatting">
      <ToolButton label="Undo" disabled={!s.canUndo} onClick={() => run().undo().run()}><Undo2 size={size} /></ToolButton>
      <ToolButton label="Redo" disabled={!s.canRedo} onClick={() => run().redo().run()}><Redo2 size={size} /></ToolButton>
      <span className="tool-sep" />
      <ToolButton label="Normal text" active={s.paragraph} onClick={() => run().setParagraph().run()}><Pilcrow size={size} /></ToolButton>
      <ToolButton label="Heading 1" active={s.h1} onClick={() => run().toggleHeading({ level: 1 }).run()}><Heading1 size={size} /></ToolButton>
      <ToolButton label="Heading 2" active={s.h2} onClick={() => run().toggleHeading({ level: 2 }).run()}><Heading2 size={size} /></ToolButton>
      <ToolButton label="Heading 3" active={s.h3} onClick={() => run().toggleHeading({ level: 3 }).run()}><Heading3 size={size} /></ToolButton>
      <span className="tool-sep" />
      <ToolButton label="Bold" active={s.bold} onClick={() => run().toggleBold().run()}><Bold size={size} /></ToolButton>
      <ToolButton label="Italic" active={s.italic} onClick={() => run().toggleItalic().run()}><Italic size={size} /></ToolButton>
      <ToolButton label="Strikethrough" active={s.strike} onClick={() => run().toggleStrike().run()}><Strikethrough size={size} /></ToolButton>
      <ToolButton label="Inline code" active={s.code} onClick={() => run().toggleCode().run()}><Code size={size} /></ToolButton>
      <ToolButton label="Link" active={s.link} onClick={onLink}><Link2 size={size} /></ToolButton>
      <span className="tool-sep" />
      <ToolButton label="Bulleted list" active={s.bullet} onClick={() => run().toggleBulletList().run()}><List size={size} /></ToolButton>
      <ToolButton label="Numbered list" active={s.ordered} onClick={() => run().toggleOrderedList().run()}><ListOrdered size={size} /></ToolButton>
      <ToolButton label="Checklist" active={s.task} onClick={() => run().toggleTaskList().run()}><ListChecks size={size} /></ToolButton>
      <ToolButton label="Quote" active={s.quote} onClick={() => run().toggleBlockquote().run()}><Quote size={size} /></ToolButton>
      <span className="tool-sep" />
      <ToolButton label="Code block" active={s.codeBlock} onClick={() => run().toggleCodeBlock().run()}><SquareCode size={size} /></ToolButton>
      <Menu
        label="Insert a diagram"
        align="left"
        trigger={<Workflow size={size} />}
        items={[...diagramTemplates, { language: treeLang, label: 'Decision tree', source: treeTemplate }].map(t => ({
          label: t.label,
          onSelect: () => run().insertContent({ type: 'codeBlock', attrs: { language: t.language }, content: [{ type: 'text', text: t.source }] }).run(),
        }))}
      />
      <ToolButton label="Image" onClick={onImage}><ImagePlus size={size} /></ToolButton>
      {onFigma && <ToolButton label="Figma design" onClick={onFigma}><Frame size={size} /></ToolButton>}
      <ToolButton label="Table" active={s.table} onClick={() => run().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run()}><Table size={size} /></ToolButton>
      <ToolButton label="Divider" onClick={() => run().setHorizontalRule().run()}><Minus size={size} /></ToolButton>
      {s.table && (
        <>
          <span className="tool-sep" />
          <ToolButton label="Add a row below" onClick={() => run().addRowAfter().run()}><Rows3 size={size} /></ToolButton>
          <ToolButton label="Add a column to the right" onClick={() => run().addColumnAfter().run()}><Columns3 size={size} /></ToolButton>
          <Menu
            label="Delete from the table"
            align="left"
            trigger={<Trash2 size={size} />}
            items={[
              { label: 'Delete this row', onSelect: () => run().deleteRow().run() },
              { label: 'Delete this column', onSelect: () => run().deleteColumn().run() },
              { label: 'Delete the table', danger: true, onSelect: () => run().deleteTable().run() },
            ]}
          />
        </>
      )}
    </div>
  )
}

/** Loading the text is not something to undo: forget it. */
function forgetHistory(editor: Editor, shared: boolean) {
  if (shared) yUndoPluginKey.getState(editor.state)?.undoManager?.clear()
  else editor.view.updateState(EditorState.create({ doc: editor.state.doc, plugins: editor.state.plugins }))
}

export const RichEditor = forwardRef<RichEditorHandle, Props>(function RichEditor({ initial, base, path, onChange, collab = null }, ref) {
  const ws = useWorkspace()
  const loaded = useRef<Loaded | null>(null)
  const [yaml, setYaml] = useState('')
  const yamlRef = useRef('')
  const [linking, setLinking] = useState<string | null>(null)
  const [figma, setFigma] = useState(false)
  const filePicker = useRef<HTMLInputElement>(null)
  const changed = useRef(onChange)
  changed.current = onChange

  const insertImages = async (files: File[], editor: Editor) => {
    for (const file of files) {
      try {
        const uploaded = await ws.api.upload(joinPath(dirname(path), 'images'), file)
        const attrs = { src: encodeLink(relativePath(path, uploaded.path)), alt: file.name.replace(/\.[^.]+$/, '') }
        editor.chain().focus().insertContent(file.type.startsWith('image/') ? { type: 'image', attrs } : `[${file.name}](${attrs.src})`).run()
      } catch (error) {
        notifyError(error)
      }
    }
    ws.refresh().catch(() => {})
  }
  const insert = useRef(insertImages)
  insert.current = insertImages

  const extensions = useMemo(
    () =>
      webExtensions({
        resolveSrc: src => {
          if (isExternal(src) || src.startsWith('data:')) return src
          const target = resolvePath(path, decodeLink(src.split(/[?#]/)[0]))
          return target === null ? src : ws.api.rawUrl(target)
        },
        undoRedo: collab ? false : undefined,
        extra: collab
          ? [
              Collaboration.configure({ document: collab.doc }),
              CollaborationCaret.configure({ provider: collab, user: { name: ws.user.name, color: avatarColour(ws.user.name) } }),
            ]
          : [],
      }),
    [path, ws.api, ws.user.name, collab],
  )

  const editor = useEditor({
    extensions,
    content: collab ? undefined : { type: 'doc', content: [{ type: 'paragraph' }] },
    editable: !collab, // a shared document is editable once it has arrived
    editorProps: {
      attributes: { class: 'prose editor-surface', 'aria-label': 'Page content', spellcheck: 'true' },
      // Files dropped or pasted in are uploaded to the workspace and linked.
      handleDrop: (_view, event) => {
        const files = [...(event.dataTransfer?.files ?? [])]
        if (!files.length) return false
        event.preventDefault()
        insert.current(files, editor)
        return true
      },
      handlePaste: (_view, event) => {
        const files = [...(event.clipboardData?.files ?? [])]
        if (!files.length) return false
        event.preventDefault()
        insert.current(files, editor)
        return true
      },
    },
    onUpdate: ({ transaction }) => changed.current(!transaction.getMeta(ySyncPluginKey)?.isChangeOrigin),
  })

  // Put the file in once. A reload (after a merge, say) remounts this component.
  useEffect(() => {
    if (!editor || loaded.current) return
    keepHtmlVerbatim(editor)
    const placeCursor = () => {
      // A page that is only its title was just made: put the cursor under the title, ready for typing.
      if (/^\s*#[^\n]*\s*$/.test(initial)) editor.commands.focus('end')
    }
    if (!collab) {
      loaded.current = load(editor, initial)
      yamlRef.current = loaded.current.yaml
      setYaml(loaded.current.yaml)
      forgetHistory(editor, false)
      placeCursor()
      return
    }
    // Shared: the room's document is the content. Whoever finds the room empty loads the text in;
    // the others take the text it was loaded from out of the document, to write back what they do not touch.
    let done = false
    const ready = () => {
      editor.setEditable(true)
      placeCursor()
    }
    const setLoaded = (next: Loaded) => {
      // The front matter is each person's own while editing together; one not touched follows the text.
      const untouched = !loaded.current || yamlRef.current === loaded.current.yaml
      loaded.current = next
      if (untouched) {
        yamlRef.current = next.yaml
        setYaml(next.yaml)
      }
    }
    const take = (init: boolean) => {
      if (init && !collab.synced) {
        // Nobody has put the document in (or the one doing so left before it arrived): load the text.
        done = true
        collab.loadFrom(initial, base, () => setLoaded(load(editor, initial)))
        forgetHistory(editor, true)
        collab.markSynced()
        ready()
        return
      }
      if (done) return
      done = true
      setLoaded(prepare(editor, collab.meta.get('source') ?? initial))
      if (collab.synced) ready()
    }
    // The text the document was loaded from changed (a merge, folded in by someone): write back from that one now.
    const onMeta = () => {
      const source = collab.meta.get('source')
      if (done && typeof source === 'string' && source !== loaded.current?.source) setLoaded(prepare(editor, source))
    }
    collab.meta.observe(onMeta)
    const offs = [collab.on('hello', h => take(h.init)), collab.on('synced', () => (done ? ready() : take(false)))]
    if (collab.hello) take(collab.hello.init)
    return () => {
      collab.meta.unobserve(onMeta)
      offs.forEach(off => off())
    }
  }, [editor, initial, base, collab])

  useImperativeHandle(
    ref,
    () => ({
      getText: () => (loaded.current ? save(editor, loaded.current, yamlRef.current) : initial),
      check: () => (loaded.current ? verify(editor, saveBody(editor, loaded.current)) : { ok: true, changed: [] }),
      reveal: index => {
        let pos = 0
        editor.state.doc.forEach((_node, offset, i) => {
          if (i === index) pos = offset
        })
        editor.chain().focus().setNodeSelection(pos).scrollIntoView().run()
      },
      replace: (text, newBase) => {
        const put = () => {
          loaded.current = load(editor, text)
          yamlRef.current = loaded.current.yaml
          setYaml(loaded.current.yaml)
        }
        if (collab) collab.loadFrom(text, newBase, put)
        else put()
        forgetHistory(editor, !!collab)
      },
    }),
    [editor, initial, collab],
  )

  const pages = useMemo(() => ws.entries.filter(e => e.kind === 'markdown' && e.path !== path).map(e => e.path), [ws.entries, path])

  return (
    <div className="rich-editor">
      <Toolbar
        editor={editor}
        onLink={() => setLinking(editor.getAttributes('link').href ?? '')}
        onImage={() => filePicker.current?.click()}
        onFigma={ws.features.figma_embeds ? () => setFigma(true) : undefined}
      />
      <input
        ref={filePicker}
        type="file"
        accept="image/*"
        multiple
        hidden
        onChange={e => {
          insertImages([...(e.target.files ?? [])], editor)
          e.target.value = ''
        }}
      />
      <datalist id="code-languages">
        {codeLanguages.map(l => (
          <option key={l} value={l} />
        ))}
      </datalist>
      <div className="editor-scroll">
        <details className="front-matter">
          <summary>Page settings (front matter)</summary>
          <textarea
            value={yaml}
            spellCheck={false}
            rows={Math.max(yaml.split('\n').length, 2)}
            placeholder={'title: Name shown in the navigation\norder: 1\nsummary: Two to four sentences on what this page covers'}
            aria-label="Front matter, in YAML"
            onChange={e => {
              yamlRef.current = e.target.value
              setYaml(e.target.value)
              onChange(true)
            }}
          />
          <p className="hint">
            <code>title</code> names the page in the navigation and <code>order</code> sets its position. <code>summary</code> says in a few sentences what the page covers: AI agents read it before deciding to read the page, so update it when the page changes. Other keys are kept as they are.
            {collab && ' The front matter is not shared while editing together: the one who saves writes theirs.'}
          </p>
        </details>
        <EditorContent editor={editor} />
      </div>

      {figma && (
        <PromptDialog
          title="Figma design"
          label="Link to a Figma design, prototype or FigJam board"
          intro="Readers see the live design in the page. They need access to the file in Figma; Figma asks them to sign in if it is not public. Copy the link from Share in Figma, or from a frame to show just that frame."
          action="Add design"
          onClose={() => setFigma(false)}
          onSubmit={value => {
            const href = value.trim()
            if (!figmaEmbedUrl(href)) throw new Error('This is not a link to a Figma design, prototype or FigJam board. It should start with https://www.figma.com/design/, /proto/ or /board/.')
            // On a line of its own, which is what makes it show as the design.
            editor.chain().focus().insertContent([{ type: 'paragraph', content: [{ type: 'text', text: href, marks: [{ type: 'link', attrs: { href } }] }] }]).run()
          }}
        />
      )}
      {linking !== null && (
        <PromptDialog
          title="Link"
          label="Address, or the path of a page in this workspace"
          initial={linking}
          suggestions={pages}
          hint="Leave empty to remove the link."
          action="Apply"
          allowEmpty
          onClose={() => setLinking(null)}
          onSubmit={value => {
            const chain = editor.chain().focus().extendMarkRange('link')
            if (!value) return void chain.unsetLink().run()
            // A page chosen from the list is linked relative to this document, so the link also works on GitHub.
            // Folder names may have spaces in them, which a Markdown link cannot.
            const href = pages.includes(value) ? encodeLink(relativePath(path, value)) : value
            if (editor.state.selection.empty && !editor.isActive('link')) chain.insertContent({ type: 'text', text: value, marks: [{ type: 'link', attrs: { href } }] }).run()
            else chain.setLink({ href }).run()
          }}
        />
      )}
    </div>
  )
})
