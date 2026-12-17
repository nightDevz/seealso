// Front matter: the YAML between --- lines at the top of a file. It never enters
// the rich editor; it is kept beside it and written back as it was.
const frontMatterRe = /^---[ \t]*\r?\n([\s\S]*?)\r?\n(?:---|\.\.\.)[ \t]*(?:\r?\n|$)/

/**
 * Splits a file into its front matter (with the blank lines that follow it)
 * and the Markdown body. `yaml` is the text between the fences.
 */
export function splitFrontMatter(source: string): { prefix: string; yaml: string; body: string } {
  const m = frontMatterRe.exec(source)
  // "---" also starts a horizontal rule; it is front matter only if it holds keys.
  if (!m || !/^\s*(#.*\s*)*[\w"'-][^:\n]*:/.test(m[1])) return { prefix: '', yaml: '', body: source }
  const blank = /^(?:[ \t]*\r?\n)*/.exec(source.slice(m[0].length))![0]
  return { prefix: m[0] + blank, yaml: m[1], body: source.slice(m[0].length + blank.length) }
}

export function frontMatterPrefix(yaml: string, crlf = false): string {
  if (!yaml.trim()) return ''
  const text = `---\n${yaml.replace(/\r\n/g, '\n').replace(/\n+$/, '')}\n---\n\n`
  return crlf ? text.replace(/\n/g, '\r\n') : text
}
