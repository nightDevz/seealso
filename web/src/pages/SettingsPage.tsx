// Settings: connecting editors, git and agents; syncing with a remote repository; checking links.
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { Copy, RefreshCw, Trash2 } from 'lucide-react'
import { api as rootApi, type BrokenLink, type CodeRepo, type Remote, type ReviewRules, type Token } from '../api'
import { forgetRepoNames } from '../components/covers'
import { ConfirmDialog, messageOf, notify, notifyError, When } from '../components/ui'
import { Link, routes } from '../router'
import { WorkspacePeople } from '../components/people'
import { useWorkspace } from '../workspace'

function CopyBlock({ text, label }: { text: string; label: string }) {
  return (
    <div className="copy-block">
      <pre>{text}</pre>
      <button
        type="button"
        className="icon-button"
        aria-label={`Copy ${label}`}
        title="Copy"
        onClick={() => navigator.clipboard.writeText(text).then(() => notify('Copied.'), () => notify('Copying is not allowed in this browser.', 'error'))}
      >
        <Copy size={15} />
      </button>
    </div>
  )
}

function Section({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  return (
    <section className="settings-section">
      <h2>{title}</h2>
      {intro && <p className="muted">{intro}</p>}
      {children}
    </section>
  )
}

const scopeWords: Record<Token['scope'], string> = {
  read: 'Read only',
  propose: 'Read, and propose changes for review',
  write: 'Read and change directly',
}

function Tokens({ onCreated }: { onCreated(secret: string): void }) {
  const [tokens, setTokens] = useState<Token[] | null>(null)
  const [name, setName] = useState('')
  const [scope, setScope] = useState<Token['scope']>('propose')
  const [fresh, setFresh] = useState<{ name: string; secret: string } | null>(null)
  const [removing, setRemoving] = useState<Token | null>(null)
  const load = () => rootApi.tokens().then(r => setTokens(r.tokens), notifyError)
  useEffect(() => void load(), [])

  const create = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const made = await rootApi.createToken(name.trim() || 'token', scope)
      setFresh({ name: made.token.name, secret: made.secret })
      onCreated(made.secret)
      setName('')
      load()
    } catch (err) {
      notifyError(err)
    }
  }

  return (
    <>
      {fresh && (
        <div className="banner banner-draft token-fresh">
          <div>
            <strong>Token “{fresh.name}” was created.</strong> Copy it now: it is shown only this once.
            <CopyBlock text={fresh.secret} label="the token" />
          </div>
        </div>
      )}
      {tokens && tokens.length > 0 && (
        <table className="table">
          <thead>
            <tr>
              <th>Name</th>
              <th>Allows</th>
              <th>Created</th>
              <th>Last used</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tokens.map(t => (
              <tr key={t.id}>
                <td>{t.name}</td>
                <td>{scopeWords[t.scope]}</td>
                <td>
                  <When date={t.created_at} />
                </td>
                <td>{t.last_used_at ? <When date={t.last_used_at} /> : 'never'}</td>
                <td>
                  <button type="button" className="icon-button" aria-label={`Delete token ${t.name}`} title="Delete" onClick={() => setRemoving(t)}>
                    <Trash2 size={15} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="inline-form" onSubmit={create}>
        <label className="field">
          <span>Name</span>
          <input value={name} onChange={e => setName(e.target.value)} placeholder="for example: laptop, docs agent" />
        </label>
        <label className="field">
          <span>Allows</span>
          <select value={scope} onChange={e => setScope(e.target.value as Token['scope'])}>
            {(Object.keys(scopeWords) as Token['scope'][]).map(s => (
              <option key={s} value={s}>
                {scopeWords[s]}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" className="button">
          Create token
        </button>
      </form>
      {removing && (
        <ConfirmDialog
          title={`Delete token “${removing.name}”?`}
          action="Delete"
          danger
          onClose={() => setRemoving(null)}
          onConfirm={async () => {
            await rootApi.deleteToken(removing.id)
            load()
          }}
        >
          <p>Whatever uses this token will stop working at once.</p>
        </ConfirmDialog>
      )}
    </>
  )
}

function Remotes() {
  const { api } = useWorkspace()
  const [remotes, setRemotes] = useState<Remote[] | null>(null)
  const [hookUrl, setHookUrl] = useState('')
  const [form, setForm] = useState({ name: 'github', url: '', branch: 'main', username: '', token: '', webhook_secret: '' })
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Remote | null>(null)
  const load = () =>
    api.remotes().then(r => {
      setRemotes(r.remotes ?? [])
      setHookUrl(r.webhook_url)
    }, notifyError)
  useEffect(() => void load(), [api])

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setBusy('add')
    setError('')
    try {
      const { remote } = await api.addRemote(form)
      if (remote.last_status !== 'ok') notify(`Connected, but the first sync did not finish: ${remote.last_detail}`, 'error')
      else notify('Connected and synced.')
      setForm({ ...form, url: '', token: '', webhook_secret: '' })
      load()
    } catch (err) {
      setError(messageOf(err))
    } finally {
      setBusy('')
    }
  }
  const sync = async (remote: Remote) => {
    setBusy(remote.id)
    try {
      const result = await api.syncRemote(remote.id)
      notify(result.status === 'ok' ? 'Synced.' : `Sync did not finish: ${result.detail}`, result.status === 'ok' ? 'info' : 'error')
      load()
    } catch (err) {
      notifyError(err)
    } finally {
      setBusy('')
    }
  }
  const set = (key: keyof typeof form) => (e: { target: { value: string } }) => setForm({ ...form, [key]: e.target.value })

  return (
    <>
      {remotes?.map(remote => (
        <div className="remote" key={remote.id}>
          <div>
            <strong>{remote.name}</strong> <code>{remote.url}</code> <span className="muted">branch {remote.branch}</span>
            <div className="muted">
              <span className={`tag tag-sync-${remote.last_status || 'none'}`}>{remote.last_status || 'not synced yet'}</span>
              {remote.last_synced_at && (
                <>
                  {' '}
                  last tried <When date={remote.last_synced_at} />
                </>
              )}
              {remote.last_detail && remote.last_status !== 'ok' && <> · {remote.last_detail}</>}
            </div>
            <div className="hint">
              To sync as soon as someone pushes on GitHub, add a webhook there for pushes, with the content type <code>application/json</code>, the secret you set here, and
              this address:
              <CopyBlock text={hookUrl.replace('{id}', remote.id)} label="the webhook address" />
            </div>
          </div>
          <div className="row">
            <button type="button" className="button small" disabled={busy === remote.id} onClick={() => sync(remote)}>
              <RefreshCw size={14} className={busy === remote.id ? 'spin' : undefined} /> Sync now
            </button>
            <button type="button" className="icon-button" aria-label={`Disconnect ${remote.name}`} title="Disconnect" onClick={() => setRemoving(remote)}>
              <Trash2 size={15} />
            </button>
          </div>
        </div>
      ))}
      <form className="grid-form" onSubmit={add}>
        <label className="field">
          <span>Name</span>
          <input value={form.name} onChange={set('name')} required />
        </label>
        <label className="field wide">
          <span>Repository address (https)</span>
          <input value={form.url} onChange={set('url')} placeholder="https://github.com/your-org/docs.git" required />
        </label>
        <label className="field">
          <span>Branch</span>
          <input value={form.branch} onChange={set('branch')} required />
        </label>
        <label className="field">
          <span>User name</span>
          <input value={form.username} onChange={set('username')} placeholder="x-access-token" autoComplete="off" />
        </label>
        <label className="field">
          <span>Access token</span>
          <input type="password" value={form.token} onChange={set('token')} autoComplete="new-password" />
        </label>
        <label className="field">
          <span>Webhook secret (optional)</span>
          <input type="password" value={form.webhook_secret} onChange={set('webhook_secret')} autoComplete="new-password" />
        </label>
        {error && <p className="form-error wide">{error}</p>}
        <div className="wide">
          <button type="submit" className="button" disabled={busy === 'add'}>
            {busy === 'add' ? 'Connecting…' : 'Connect and sync'}
          </button>
        </div>
      </form>
      {removing && (
        <ConfirmDialog
          title={`Disconnect ${removing.name}?`}
          action="Disconnect"
          danger
          onClose={() => setRemoving(null)}
          onConfirm={async () => {
            await api.deleteRemote(removing.id)
            load()
          }}
        >
          <p>Syncing with this repository stops. Nothing is deleted here or there.</p>
        </ConfirmDialog>
      )}
    </>
  )
}

/** A GitHub Actions workflow that comments on each pull request with the pages it affects. */
export function prWorkflow(hookUrl: string) {
  const gh = (expr: string) => '$' + '{{ ' + expr + ' }}'
  return [
    '# .github/workflows/seealso-docs-check.yml',
    'name: Documentation check',
    'on: pull_request',
    'permissions:',
    '  contents: read',
    '  pull-requests: write',
    'jobs:',
    '  docs:',
    '    runs-on: ubuntu-latest',
    '    continue-on-error: true # never blocks a merge',
    '    steps:',
    '      - uses: actions/checkout@v4',
    '        with:',
    '          fetch-depth: 0',
    '      - name: Ask SeeAlso which pages this change affects',
    '        env:',
    `          SEEALSO_CHECK: ${hookUrl}/check`,
    `          SEEALSO_SECRET: ${gh('secrets.SEEALSO_SECRET')}`,
    `          GH_TOKEN: ${gh('github.token')}`,
    `          PR: ${gh('github.event.pull_request.number')}`,
    `          BASE: ${gh('github.event.pull_request.base.sha')}`,
    '        run: |',
    `          git diff --name-only "$BASE...HEAD" | jq -R . | jq -s '{paths: .}' > request.json`,
    '          curl -sSf -X POST "$SEEALSO_CHECK" -H "Authorization: Bearer $SEEALSO_SECRET" \\',
    '            -H "Content-Type: application/json" -d @request.json > answer.json',
    '          jq -r .comment answer.json > comment.md',
    '          # Update the earlier comment, if there is one, instead of adding another.',
    '          OLD=$(gh api "repos/$GITHUB_REPOSITORY/issues/$PR/comments" --paginate \\',
    `            --jq '.[] | select(.body | startswith("<!-- seealso-docs-check -->")) | .id' | head -n1)`,
    '          if [ -n "$OLD" ]; then',
    '            gh api -X PATCH "repos/$GITHUB_REPOSITORY/issues/comments/$OLD" -F body=@comment.md',
    '          elif [ "$(jq -r .matched answer.json)" = "true" ]; then',
    '            gh pr comment "$PR" --body-file comment.md',
    '          fi',
  ].join('\n')
}

function PullRequestCheck({ hookUrl }: { hookUrl: string }) {
  return (
    <details className="pr-check">
      <summary>Pull request check</summary>
      <p className="hint">
        Comments on each pull request with the pages that describe the code it changes, and the services, QA plans and decisions that depend on what it changes, so
        reviewers and agents see them before merging. On GitHub: add the repository’s secret as an Actions secret named <code>SEEALSO_SECRET</code>, then add this
        workflow. Elsewhere, post <code>{'{"paths": [...]}'}</code> to the address below with the secret as a Bearer token; the answer’s <code>comment</code> is Markdown
        ready to post.
      </p>
      <CopyBlock text={prWorkflow(hookUrl)} label="the workflow" />
    </details>
  )
}

/** Code repositories that report their pushes, so pages that cover their code are marked when it changes. */
function CodeRepos() {
  const { api, slug } = useWorkspace()
  const [repos, setRepos] = useState<CodeRepo[] | null>(null)
  const [hookUrl, setHookUrl] = useState('')
  const [form, setForm] = useState({ name: '', branch: 'main' })
  const [fresh, setFresh] = useState<{ repo: CodeRepo; secret: string; hook_url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<CodeRepo | null>(null)
  const load = () =>
    api.codeRepos().then(r => {
      setRepos(r.repos)
      setHookUrl(r.hook_url)
    }, notifyError)
  useEffect(() => void load(), [api])

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      setFresh(await api.addCodeRepo(form.name, form.branch))
      setForm({ name: '', branch: 'main' })
      forgetRepoNames(slug)
      load()
    } catch (err) {
      setError(messageOf(err))
    } finally {
      setBusy(false)
    }
  }
  const curl = (url: string, secret: string, branch: string) =>
    `curl -X POST ${url} \\
  -H "Authorization: Bearer ${secret}" -H "Content-Type: application/json" \\
  -d '{"branch": "${branch === '*' ? 'main' : branch}", "commit": "'$COMMIT'", "author": "'$AUTHOR'", "message": "'$MESSAGE'",
       "paths": ["services/billing/invoice.go", "services/billing/round.go"]}'`

  return (
    <>
      {fresh && (
        <div className="banner banner-draft token-fresh code-repo-fresh">
          <div>
            <strong>{fresh.repo.name} was added.</strong> Its secret is shown only this once. Set up one of these in the repository:
            <p>
              <strong>GitHub:</strong> Settings › Webhooks › Add webhook. Payload URL as below, content type <code>application/json</code>, this secret, and “Just the push
              event”.
            </p>
            <p>
              <strong>GitLab:</strong> Settings › Webhooks. This URL, this secret as the secret token, and “Push events”.
            </p>
            <CopyBlock text={fresh.hook_url} label="the webhook address" />
            <CopyBlock text={fresh.secret} label="the secret" />
            <p>
              <strong>Anywhere else</strong> (AWS CodeCommit, Bitbucket, a CI job): after each push to {fresh.repo.branch}, send the changed files:
            </p>
            <CopyBlock text={curl(fresh.hook_url, fresh.secret, fresh.repo.branch)} label="the command" />
            <PullRequestCheck hookUrl={fresh.hook_url} />
          </div>
        </div>
      )}
      {repos && repos.length > 0 && (
        <table className="table">
          <thead>
            <tr>
              <th>Repository</th>
              <th>Branch</th>
              <th>Last push</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {repos.map(r => (
              <tr key={r.id}>
                <td>
                  <strong>{r.name}</strong>
                  <div className="hint">
                    <code>{hookUrl.replace('{id}', r.id)}</code>
                  </div>
                  <PullRequestCheck hookUrl={hookUrl.replace('{id}', r.id)} />
                </td>
                <td>{r.branch === '*' ? 'any' : r.branch}</td>
                <td>{r.last_push_at ? <When date={r.last_push_at} /> : <span className="muted">none yet</span>}</td>
                <td>
                  <button type="button" className="icon-button" aria-label={`Remove ${r.name}`} title="Remove" onClick={() => setRemoving(r)}>
                    <Trash2 size={15} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="grid-form" onSubmit={add}>
        <label className="field">
          <span>Repository name</span>
          <input value={form.name} onChange={e => setForm({ ...form, name: e.target.value })} placeholder="billing-api" required />
        </label>
        <label className="field">
          <span>Branch to follow</span>
          <input value={form.branch} onChange={e => setForm({ ...form, branch: e.target.value })} required />
        </label>
        {error && <p className="form-error wide">{error}</p>}
        <div className="wide">
          <button type="submit" className="button" disabled={busy}>
            {busy ? 'Adding…' : 'Add repository'}
          </button>
        </div>
      </form>
      {removing && (
        <ConfirmDialog
          title={`Remove ${removing.name}?`}
          action="Remove"
          danger
          onClose={() => setRemoving(null)}
          onConfirm={async () => {
            await api.deleteCodeRepo(removing.id)
            forgetRepoNames(slug)
            load()
          }}
        >
          <p>Its pushes are no longer received. Pages keep their covers, and changes already marked stay until the pages are checked.</p>
        </ConfirmDialog>
      )}
    </>
  )
}

const rulesExample = `# Changes in a folder need approval from one of the people after it.
# The last line that matches a file decides.
/policies/          hr-lead@example.com ana@example.com
/policies/drafts/
*.proto             platform-lead@example.com
`

/** Which folders need review, and by whom. Administrators change it; everyone can read it. */
function Reviewers() {
  const ws = useWorkspace()
  const [rules, setRules] = useState<ReviewRules | null>(null)
  const [text, setText] = useState('')
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [reload, setReload] = useState(0)
  useEffect(() => {
    ws.api.reviewRules().then(r => {
      setRules(r)
      setText(r.content)
    }, notifyError)
  }, [ws.api, reload])
  if (!rules) return <p className="muted">Loading…</p>

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      await ws.api.saveReviewRules(text)
      await ws.refresh().catch(() => {})
      notify('The reviewer rules are saved.')
      setEditing(false)
      setReload(n => n + 1)
    } catch (err) {
      setError(messageOf(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      {rules.rules.length === 0 ? (
        <p>No folder needs review yet: anyone who can edit saves changes directly.</p>
      ) : (
        <table className="table reviewer-rules">
          <thead>
            <tr>
              <th>Files</th>
              <th>Approved by</th>
            </tr>
          </thead>
          <tbody>
            {rules.rules.map(r => (
              <tr key={r.line}>
                <td>
                  <code>{r.pattern}</code>
                </td>
                <td>{r.reviewers === null ? 'a workspace administrator' : r.reviewers.length === 0 ? <span className="muted">no review</span> : r.reviewers.join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {rules.problems.length > 0 && (
        <p className="form-error">
          {rules.problems.map(p => (
            <span key={p.line}>
              Line {p.line}: {p.message}
              <br />
            </span>
          ))}
        </p>
      )}
      <p className="hint">
        Administrators can approve anything. The rules are kept in the workspace as <code>{rules.path}</code>, written like GitHub’s CODEOWNERS, so they have a history and
        can be changed with git too, by an administrator.
      </p>
      {ws.isAdmin &&
        (editing ? (
          <form onSubmit={save} className="reviewer-form">
            <textarea value={text} onChange={e => setText(e.target.value)} rows={Math.max(8, text.split('\n').length + 2)} spellCheck={false} aria-label="Reviewer rules" placeholder={rulesExample} />
            {error && <p className="form-error">{error}</p>}
            <div className="row">
              <button type="button" className="button" onClick={() => (setEditing(false), setText(rules.content), setError(''))} disabled={saving}>
                Cancel
              </button>
              {!text.trim() && (
                <button type="button" className="button" onClick={() => setText(rulesExample)}>
                  Start from an example
                </button>
              )}
              <button type="submit" className="button primary" disabled={saving || text === rules.content}>
                {saving ? 'Saving…' : 'Save rules'}
              </button>
            </div>
          </form>
        ) : (
          <button type="button" className="button" onClick={() => setEditing(true)}>
            Change the rules
          </button>
        ))}
    </>
  )
}

function LinkCheck() {
  const { api, slug } = useWorkspace()
  const [broken, setBroken] = useState<BrokenLink[] | null>(null)
  const [busy, setBusy] = useState(false)
  const check = async () => {
    setBusy(true)
    try {
      setBroken((await api.links()).broken ?? [])
    } catch (e) {
      notifyError(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <button type="button" className="button" onClick={check} disabled={busy}>
        {busy ? 'Checking…' : 'Check links'}
      </button>
      {broken && broken.length === 0 && <p>Every link between pages leads somewhere.</p>}
      {broken && broken.length > 0 && (
        <table className="table">
          <thead>
            <tr>
              <th>Page</th>
              <th>Link</th>
              <th>Problem</th>
            </tr>
          </thead>
          <tbody>
            {broken.map((b, i) => (
              <tr key={i}>
                <td>
                  <Link to={routes.doc(slug, b.path)}>{b.path}</Link>
                </td>
                <td>
                  <code>{b.href}</code>
                </td>
                <td>{b.reason}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </>
  )
}

export function SettingsPage() {
  const ws = useWorkspace()
  const [secret, setSecret] = useState('')
  useEffect(() => {
    document.title = `Settings · ${ws.workspace.name}`
  }, [ws.workspace.name])
  const token = secret || 'YOUR_TOKEN'
  const origin = new URL(ws.cloneUrl || location.origin).origin

  return (
    <article className="page">
      <h1 className="plain-title">Settings</h1>
      <p className="muted">
        Workspace <strong>{ws.workspace.name}</strong> · you are {ws.workspace.role === 'admin' ? 'an administrator' : `a${ws.workspace.role === 'editor' ? 'n editor' : ' viewer'}`} here.
      </p>

      {ws.isAdmin && (
        <Section title="People" intro="Who can read this workspace and who can change it. Reviewers for folders are set under Review, below.">
          <WorkspacePeople />
        </Section>
      )}

      <Section
        title="Access tokens"
        intro="A token lets git, a script or an agent act as you. Give each use its own token, with no more access than it needs, so it can be removed on its own."
      >
        <Tokens onCreated={setSecret} />
      </Section>

      <Section title="Edit with your own tools" intro="The workspace is a git repository. Clone it, edit the files in any editor, and push. Pushed changes appear here at once.">
        <CopyBlock text={`git clone ${ws.cloneUrl}`} label="the clone command" />
        <p className="hint">
          When git asks, enter any user name and, as the password, a token. Reading needs any token; pushing needs one that allows direct changes. History cannot be
          rewritten from outside: a forced push is refused.
        </p>
      </Section>

      <Section
        title="Connect an agent (MCP)"
        intro="Agents connect over the Model Context Protocol. With a “propose” token an agent can read everything, but its changes wait under Proposals until a person accepts them."
      >
        <p>Address of the server:</p>
        <CopyBlock text={`${origin}/mcp`} label="the MCP address" />
        <p>For Claude Code:</p>
        <CopyBlock text={`claude mcp add --transport http seealso ${origin}/mcp --header "Authorization: Bearer ${token}"`} label="the command" />
        <p>For other clients, as JSON configuration:</p>
        <CopyBlock
          text={JSON.stringify({ mcpServers: { seealso: { type: 'http', url: `${origin}/mcp`, headers: { Authorization: `Bearer ${token}` } } } }, null, 2)}
          label="the configuration"
        />
        {!secret && <p className="hint">Create a token above and it is filled in here.</p>}
      </Section>

      <Section
        title="Review"
        intro="Some folders can need a reviewer’s approval. Changes to them, from the browser, from git and from agents, become proposals that a reviewer accepts."
      >
        <Reviewers />
      </Section>

      {ws.isAdmin && (
        <Section
          title="Code repositories"
          intro="Pages can say which code they describe (Link to code, on the page). Add the repositories that code lives in, and each push that changes it marks those pages as possibly out of date. Agents about to change code are pointed to the pages first."
        >
          <CodeRepos />
        </Section>
      )}

      {ws.isAdmin && (
        <Section
          title="Sync with GitHub or another git host"
          intro="Keeps this workspace and a repository elsewhere the same, in both directions. Changes made here are pushed; changes made there are pulled and merged."
        >
          <Remotes />
        </Section>
      )}

      <Section title="Links between pages" intro="Finds links that point to a page, file or heading that does not exist.">
        <LinkCheck />
      </Section>
    </article>
  )
}
