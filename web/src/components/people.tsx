// Who can read and change a workspace (Settings › People), and who
// administers the installation (on the list of workspaces).
import { useEffect, useState, type FormEvent } from 'react'
import { Trash2 } from 'lucide-react'
import { api as rootApi, type DefaultRole, type Member, type Members, type Person, type Role } from '../api'
import { useWorkspace } from '../workspace'
import { Avatar, ConfirmDialog, notify, notifyError, When } from './ui'

const roleWords: Record<Role, string> = {
  viewer: 'Viewer: reads and comments',
  editor: 'Editor: also changes pages',
  admin: 'Administrator: also manages the workspace',
}
const defaultWords: Record<DefaultRole, string> = {
  none: 'cannot see this workspace',
  viewer: 'can read and comment',
  editor: 'can read and change pages',
}

function PersonCell({ person, you }: { person: Person; you: boolean }) {
  const added = !person.signed_in_at
  return (
    <span className="person">
      <Avatar name={person.name} />
      <span>
        <strong>
          {added ? person.email : person.name}
          {you && <span className="muted"> (you)</span>}
        </strong>
        <small className="muted">{added ? 'has not signed in yet' : person.email}</small>
      </span>
    </span>
  )
}

/** Settings › People, for a workspace's administrators. */
export function WorkspacePeople() {
  const ws = useWorkspace()
  const [data, setData] = useState<Members | null>(null)
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<Role>('editor')
  const [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState<{ member: Member; role: Role | null } | null>(null)
  const [name, setName] = useState(ws.workspace.name)

  useEffect(() => {
    ws.api.members().then(setData, notifyError)
  }, [ws.api])
  if (!data) return <p className="muted">Loading…</p>

  const change = async (member: Member, next: Role | null) => {
    setData(next ? await ws.api.putMember(member.email, next) : await ws.api.deleteMember(member.id))
    notify(next ? `${member.name} is now ${next === 'admin' ? 'an administrator' : `a${next === 'editor' ? 'n editor' : ' viewer'}`} here.` : `${member.name} no longer has access here.`)
  }
  // Changing your own role away from administrator loses this page: ask first.
  const ask = (member: Member, next: Role | null) => {
    if (member.id === ws.user.id) setConfirm({ member, role: next })
    else change(member, next).catch(notifyError)
  }

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      setData(await ws.api.putMember(email.trim(), role))
      notify(`${email.trim()} is ${role === 'admin' ? 'an administrator' : `a${role === 'editor' ? 'n editor' : ' viewer'}`} here.`)
      setEmail('')
    } catch (err) {
      notifyError(err)
    } finally {
      setBusy(false)
    }
  }

  const setDefault = async (value: DefaultRole) => {
    try {
      await ws.api.updateWorkspace({ default_role: value })
      setData({ ...data, default_role: value })
      notify(`Everyone else who signs in ${defaultWords[value]}.`)
    } catch (err) {
      notifyError(err)
    }
  }

  const rename = async (e: FormEvent) => {
    e.preventDefault()
    try {
      await ws.api.updateWorkspace({ name: name.trim() })
      notify('The workspace is renamed.')
    } catch (err) {
      notifyError(err)
    }
  }

  const memberEmails = new Set(data.members.map(m => m.email))
  return (
    <>
      <table className="table members">
        <thead>
          <tr>
            <th>Person</th>
            <th>Role</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {data.members.map(m => (
            <tr key={m.id}>
              <td>
                <PersonCell person={m} you={m.id === ws.user.id} />
              </td>
              <td>
                {m.instance ? (
                  <span className="muted">Administrator of the whole installation</span>
                ) : (
                  <select value={m.role} aria-label={`Role of ${m.name}`} onChange={e => ask(m, e.target.value as Role)}>
                    {(Object.keys(roleWords) as Role[]).map(r => (
                      <option key={r} value={r}>
                        {roleWords[r]}
                      </option>
                    ))}
                  </select>
                )}
              </td>
              <td>
                {!m.instance && (
                  <button type="button" className="icon-button" aria-label={`Remove ${m.name}`} title="Remove" onClick={() => ask(m, null)}>
                    <Trash2 size={15} />
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <form className="inline-form" onSubmit={add}>
        <label className="field">
          <span>Add someone by email</span>
          <input type="email" value={email} onChange={e => setEmail(e.target.value)} list="known-people" placeholder={data.domain ? `name@${data.domain}` : 'name@example.com'} required />
          <datalist id="known-people">
            {data.people
              .filter(p => !memberEmails.has(p.email))
              .map(p => (
                <option key={p.email} value={p.email}>
                  {p.name}
                </option>
              ))}
          </datalist>
        </label>
        <label className="field">
          <span>As</span>
          <select value={role} onChange={e => setRole(e.target.value as Role)}>
            {(Object.keys(roleWords) as Role[]).map(r => (
              <option key={r} value={r}>
                {roleWords[r]}
              </option>
            ))}
          </select>
        </label>
        <button type="submit" className="button" disabled={busy}>
          Add
        </button>
      </form>
      <p className="hint">People can be added before they first sign in{data.domain ? `, with an address at ${data.domain}` : ''}. Their role applies at once, also in pages they have open.</p>

      <label className="field default-role">
        <span>Everyone else who signs in</span>
        <select value={data.default_role} onChange={e => setDefault(e.target.value as DefaultRole)}>
          {(Object.keys(defaultWords) as DefaultRole[]).map(r => (
            <option key={r} value={r}>
              {defaultWords[r]}
            </option>
          ))}
        </select>
      </label>

      <form className="inline-form workspace-name" onSubmit={rename}>
        <label className="field">
          <span>Name of the workspace</span>
          <input value={name} onChange={e => setName(e.target.value)} maxLength={100} required />
        </label>
        <button type="submit" className="button" disabled={!name.trim() || name.trim() === ws.workspace.name}>
          Rename
        </button>
      </form>

      {confirm && (
        <ConfirmDialog
          title={confirm.role ? 'Change your own role?' : 'Remove yourself?'}
          action={confirm.role ? 'Change' : 'Remove'}
          danger
          onClose={() => setConfirm(null)}
          onConfirm={() => change(confirm.member, confirm.role)}
        >
          <p>
            You will no longer be an administrator of this workspace
            {confirm.role ? '' : `, and will have the role everyone else has: you ${defaultWords[data.default_role]}`}. Only another administrator can change it back.
          </p>
        </ConfirmDialog>
      )}
    </>
  )
}

/** The installation's administrators, shown to them on the list of workspaces. */
export function InstanceAdmins({ me }: { me: string }) {
  const [people, setPeople] = useState<Person[] | null>(null)
  const [leaving, setLeaving] = useState<Person | null>(null)
  const [deactivating, setDeactivating] = useState<Person | null>(null)
  useEffect(() => {
    rootApi.people().then(r => setPeople(r.people), notifyError)
  }, [])
  const setDisabled = async (p: Person, disabled: boolean) => {
    try {
      setPeople((await rootApi.setDisabled(p.id, disabled)).people)
      notify(disabled ? `${p.name} is deactivated: signed out everywhere, tokens deleted.` : `${p.name} can sign in again.`)
    } catch (err) {
      notifyError(err)
    }
  }
  if (!people) return null
  const toggle = async (p: Person) => {
    try {
      setPeople((await rootApi.setInstanceAdmin(p.id, !p.is_admin)).people)
      notify(p.is_admin ? `${p.name} is no longer an administrator.` : `${p.name} administers the installation now.`)
      if (p.id === me) location.reload()
    } catch (err) {
      notifyError(err)
    }
  }
  return (
    <section className="instance-admins">
      <h2>People</h2>
      <p className="muted">Everyone who has signed in or been given a role. Administrators can create workspaces and administer all of them, and choose other administrators.</p>
      <table className="table">
        <thead>
          <tr>
            <th>Person</th>
            <th>Last signed in</th>
            <th>Administrator</th>
            <th>Access</th>
          </tr>
        </thead>
        <tbody>
          {people.map(p => (
            <tr key={p.id}>
              <td>
                <PersonCell person={p} you={p.id === me} />
              </td>
              <td>{p.signed_in_at ? <When date={p.signed_in_at} /> : <span className="muted">never</span>}</td>
              <td>
                <label className="admin-cell" title={p.configured ? 'Set in the server’s configuration (SEEALSO_ADMIN_EMAILS). Change it there.' : undefined}>
                  <input
                    type="checkbox"
                    checked={p.is_admin}
                    disabled={p.configured}
                    aria-label={`${p.name} is an administrator`}
                    onChange={() => (p.id === me && p.is_admin ? setLeaving(p) : toggle(p))}
                  />
                  {p.configured && <small className="muted">set by the server</small>}
                </label>
              </td>
              <td>
                {p.disabled ? (
                  <button type="button" className="button small" onClick={() => setDisabled(p, false)}>
                    Reactivate
                  </button>
                ) : p.id === me || p.is_admin ? (
                  <span className="muted" title={p.is_admin ? 'Administrators cannot be deactivated. Make them stop being one first.' : undefined}>
                    active
                  </span>
                ) : (
                  <button type="button" className="button small" onClick={() => setDeactivating(p)}>
                    Deactivate
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {deactivating && (
        <ConfirmDialog
          title={`Deactivate ${deactivating.name}?`}
          action="Deactivate"
          danger
          onClose={() => setDeactivating(null)}
          onConfirm={() => setDisabled(deactivating, true)}
        >
          <p>They are signed out everywhere and cannot sign in again. Their access tokens are deleted, so agents and git using them stop working. Their pages, comments and history stay.</p>
          <p>You can reactivate them later; they would then make new tokens.</p>
        </ConfirmDialog>
      )}
      {leaving && (
        <ConfirmDialog title="Stop being an administrator?" action="Stop" danger onClose={() => setLeaving(null)} onConfirm={() => toggle(leaving)}>
          <p>You will keep only the roles you have in each workspace. Only another administrator can make you one again.</p>
        </ConfirmDialog>
      )}
    </section>
  )
}
