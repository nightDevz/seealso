// Source mode: the file's text as it is, in a code editor.
import { forwardRef, useEffect, useImperativeHandle, useRef } from 'react'
import { basicSetup } from 'codemirror'
import { EditorState, StateEffect } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { indentWithTab } from '@codemirror/commands'
import { HighlightStyle, LanguageDescription, syntaxHighlighting } from '@codemirror/language'
import { markdown } from '@codemirror/lang-markdown'
import { languages } from '@codemirror/language-data'
import { tags as t } from '@lezer/highlight'
import { basename } from '../paths'

export interface SourceEditorHandle {
  getText(): string
  /** Moves to the first line that matches, such as a conflict marker. */
  find(pattern: RegExp): void
}

// Colours come from the page's own variables, so light and dark both work.
const highlight = HighlightStyle.define([
  { tag: t.heading, color: 'var(--code-heading)', fontWeight: '600' },
  { tag: [t.strong], fontWeight: '700' },
  { tag: [t.emphasis], fontStyle: 'italic' },
  { tag: [t.link, t.url], color: 'var(--accent)' },
  { tag: [t.monospace, t.string, t.special(t.string)], color: 'var(--code-string)' },
  { tag: [t.keyword, t.operatorKeyword, t.modifier], color: 'var(--code-keyword)' },
  { tag: [t.comment, t.meta, t.processingInstruction], color: 'var(--code-comment)' },
  { tag: [t.number, t.bool, t.atom, t.null], color: 'var(--code-number)' },
  { tag: [t.typeName, t.className, t.tagName, t.propertyName, t.attributeName], color: 'var(--code-type)' },
  { tag: t.quote, color: 'var(--text-soft)' },
  { tag: t.strikethrough, textDecoration: 'line-through' },
])

const theme = EditorView.theme({
  '&': { color: 'var(--text)', backgroundColor: 'transparent', fontSize: '14px', height: '100%' },
  '.cm-content': { fontFamily: 'var(--mono)', padding: '20px 0 40vh', caretColor: 'var(--text)' },
  '.cm-line': { padding: '0 28px 0 12px' },
  '.cm-gutters': { backgroundColor: 'transparent', color: 'var(--text-faint)', border: 'none' },
  '.cm-activeLine, .cm-activeLineGutter': { backgroundColor: 'var(--hover)' },
  '&.cm-focused': { outline: 'none' },
  '.cm-cursor': { borderLeftColor: 'var(--text)' },
  '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': { backgroundColor: 'var(--selection) !important' },
  '.cm-scroller': { fontFamily: 'var(--mono)', lineHeight: '1.6' },
})

export const SourceEditor = forwardRef<SourceEditorHandle, { initial: string; path: string; onChange(): void }>(function SourceEditor(
  { initial, path, onChange },
  ref,
) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const changed = useRef(onChange)
  changed.current = onChange

  useEffect(() => {
    const isMarkdown = /\.(md|markdown|mdx)$/i.test(path)
    const other = isMarkdown ? null : LanguageDescription.matchFilename(languages, basename(path))
    const editor = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: initial,
        extensions: [
          basicSetup,
          keymap.of([indentWithTab]),
          EditorView.lineWrapping,
          isMarkdown ? markdown({ codeLanguages: languages }) : [],
          syntaxHighlighting(highlight),
          theme,
          EditorView.contentAttributes.of({ 'aria-label': 'Source of the page' }),
          EditorView.updateListener.of(update => update.docChanged && changed.current()),
        ],
      }),
    })
    view.current = editor
    // Other languages are loaded when needed.
    other?.load().then(support => view.current === editor && editor.dispatch({ effects: StateEffect.appendConfig.of(support) }))
    return () => {
      view.current = null
      editor.destroy()
    }
  }, [initial, path])

  useImperativeHandle(ref, () => ({
    getText: () => view.current?.state.doc.toString() ?? initial,
    find: pattern => {
      const editor = view.current
      if (!editor) return
      for (let n = 1; n <= editor.state.doc.lines; n++) {
        const line = editor.state.doc.line(n)
        if (!pattern.test(line.text)) continue
        editor.dispatch({ selection: { anchor: line.from }, effects: EditorView.scrollIntoView(line.from, { y: 'center' }) })
        editor.focus()
        return
      }
    },
  }), [initial])

  return <div className="source-editor" ref={host} />
})
