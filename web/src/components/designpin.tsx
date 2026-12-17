// Pinning a Figma design on a page: the dialog that adds, updates or removes
// a ```figma-pin block, with pictures of its frames. See markdown/designpin.ts.
import { useEffect, useMemo, useRef, useState } from 'react'
import { ImagePlus, Plus, Trash2 } from 'lucide-react'
import type { DesignPin, PinnedDesign } from '../api'
import { figmaRef } from '../markdown/designpin'
import { resolvePath } from '../paths'
import { navigate, routes } from '../router'
import { useWorkspace } from '../workspace'
import { ConfirmDialog, messageOf, Modal, notify } from './ui'

interface FrameRow {
  key: number
  name: string
  image?: string // stored, relative to the page
  file?: File // a new picture
  preview?: string
}

let nextKey = 0

interface Props {
  path: string
  commit: string
  /** The pin's number on the page; -1 to add one. */
  index: number
  initial?: DesignPin
  onClose(): void
  onSaved(): void
}

export function DesignPinDialog({ path, commit, index, initial, onClose, onSaved }: Props) {
  const ws = useWorkspace()
  const [title, setTitle] = useState(initial?.title ?? '')
  const [link, setLink] = useState(initial?.link ?? '')
  const [version, setVersion] = useState(initial?.version ?? '')
  const [frames, setFrames] = useState<FrameRow[]>(() => (initial?.frames ?? []).map(f => ({ key: nextKey++, name: f.name, image: f.image })))
  const [outOfScope, setOutOfScope] = useState(initial?.out_of_scope ?? '')
  const [notes, setNotes] = useState(initial?.notes ?? '')
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState('')
  const [removing, setRemoving] = useState(false)
  const [elsewhere, setElsewhere] = useState<PinnedDesign[]>([])
  const fileInput = useRef<HTMLInputElement>(null)
  const pickingFor = useRef<number | null>(null)

  const ref = useMemo(() => (link.trim() ? figmaRef(link) : null), [link])
  const badLink = link.trim() !== '' && !ref

  // Free the pictures' previews.
  const previews = useRef(new Set<string>())
  useEffect(() => () => previews.current.forEach(u => URL.revokeObjectURL(u)), [])

  // Other pages pinning the same Figma file: often the same design under another link.
  useEffect(() => {
    setElsewhere([])
    if (!ref) return
    const timer = setTimeout(() => {
      ws.api
        .designPins(link)
        .then(res => setElsewhere((res.pins ?? []).filter(p => p.path !== path)))
        .catch(() => {})
    }, 400)
    return () => clearTimeout(timer)
  }, [ref?.file, link, path, ws.api]) // eslint-disable-line react-hooks/exhaustive-deps

  const pick = (key: number | null) => {
    pickingFor.current = key
    fileInput.current?.click()
  }
  const picked = (files: FileList | null) => {
    if (!files?.length) return
    const rows = [...files].map(file => {
      const preview = URL.createObjectURL(file)
      previews.current.add(preview)
      return { file, preview }
    })
    const key = pickingFor.current
    if (key !== null) {
      setFrames(fs => fs.map(f => (f.key === key ? { ...f, ...rows[0] } : f)))
    } else {
      // New frames, named after their files, as Figma names exports after frames.
      setFrames(fs => [...fs, ...rows.map(r => ({ key: nextKey++, name: r.file.name.replace(/\.[^.]+$/, '').replace(/[-_]+/g, ' ').trim(), ...r }))])
    }
    if (fileInput.current) fileInput.current.value = ''
  }

  const imageUrl = (f: FrameRow) => {
    if (f.preview) return f.preview
    if (!f.image) return null
    const target = resolvePath(path, f.image)
    return target === null ? null : ws.api.rawUrl(target)
  }

  const finish = async (pin: DesignPin | null, images: Map<number, File>, done: string) => {
    setBusy(true)
    setProblem('')
    try {
      const res = await ws.api.savePin(path, index, pin, images, commit)
      onClose()
      if (res.proposal) {
        notify('Pages here are reviewed, so the change was proposed. It shows once the proposal is accepted.')
        navigate(routes.proposal(ws.slug, res.proposal.number))
        return
      }
      notify(done)
      await ws.refresh()
      onSaved()
    } catch (e) {
      setProblem(messageOf(e))
      setBusy(false)
      setRemoving(false)
    }
  }

  const save = () => {
    const images = new Map<number, File>()
    frames.forEach((f, i) => f.file && images.set(i, f.file))
    const pin: DesignPin = {
      title: title.trim(),
      version: version.trim() || undefined,
      link: link.trim() || undefined,
      frames: frames.map(f => ({ name: f.name.trim(), image: f.file ? undefined : f.image })),
      out_of_scope: outOfScope.trim() || undefined,
      notes: notes.trim() || undefined,
    }
    const moved = initial && (initial.version ?? '') !== (pin.version ?? '')
    finish(pin, images, index < 0 ? 'The design is pinned.' : moved ? `The pin now points at ${pin.version || 'no named version'}.` : 'The pinned design is updated.')
  }

  const ready = title.trim() !== '' && !badLink && frames.every(f => f.name.trim() !== '')

  return (
    <>
      <Modal title={index < 0 ? 'Pin a Figma design' : 'Update the pinned design'} onClose={() => !busy && onClose()} wide>
        <form
          className="modal-body pin-dialog"
          onSubmit={e => {
            e.preventDefault()
            if (ready) save()
          }}
        >
          <p className="modal-intro">
            Record the version of the design agreed for this work, with pictures of the frames that are in it. The pictures are kept with the page, so they still show
            what was agreed after the design moves on in Figma.
          </p>
          <label className="field">
            <span>Title</span>
            <input value={title} onChange={e => setTitle(e.target.value)} placeholder="Checkout – payment step" maxLength={200} autoFocus required />
          </label>
          <label className="field">
            <span>Figma link</span>
            <input value={link} onChange={e => setLink(e.target.value)} placeholder="https://www.figma.com/design/…?version-id=…" spellCheck={false} className="mono" />
          </label>
          {badLink ? (
            <p className="form-error">This is not a link to a Figma file. Copy the link from Figma's Share button: it starts with https://www.figma.com/design/, /proto/, /board/, /slides/ or /make/.</p>
          ) : ref && !ref.version ? (
            <p className="hint warn">
              This link opens the design as it is now, not the version agreed. For a link to the version: in Figma, open the version history, right-click the version and
              choose “Copy link”.
            </p>
          ) : ref ? (
            <p className="hint">
              Links to a version from the file’s history{ref.node ? `, at frame ${ref.node}` : ''}. Version links open only for people who can edit the file.
            </p>
          ) : (
            <p className="hint">Optional, but it leads back to the source.</p>
          )}
          {elsewhere.length > 0 && (
            <div className="pin-elsewhere">
              <strong>This Figma file is also pinned on</strong>
              <ul>
                {elsewhere.map((p, i) => (
                  <li key={i}>
                    <a href={routes.doc(ws.slug, p.path)} target="_blank" rel="noopener">
                      {p.page_title || p.path}
                    </a>{' '}
                    — “{p.title}”{p.version ? `, at ${p.version}` : ', with no version named'}
                    {p.version && version.trim() && p.version !== version.trim() ? ' (another version: check which one is agreed)' : ''}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <label className="field">
            <span>Version</span>
            <input value={version} onChange={e => setVersion(e.target.value)} placeholder="Checkout v3 – approved" maxLength={200} />
          </label>
          <p className="hint">The name the designer gave the version in Figma’s version history.</p>

          <div className="field">
            <span>Frames in this work</span>
            {frames.length > 0 && (
              <ul className="pin-frames-edit">
                {frames.map(f => {
                  const src = imageUrl(f)
                  return (
                    <li key={f.key}>
                      <button type="button" className="pin-thumb" onClick={() => pick(f.key)} title={src ? 'Replace the picture' : 'Add a picture'}>
                        {src ? <img src={src} alt="" /> : <ImagePlus size={18} />}
                      </button>
                      <input value={f.name} onChange={e => setFrames(fs => fs.map(x => (x.key === f.key ? { ...x, name: e.target.value } : x)))} placeholder="Frame name" aria-label="Frame name" />
                      <button type="button" className="icon-button" aria-label={`Remove ${f.name || 'the frame'}`} onClick={() => setFrames(fs => fs.filter(x => x.key !== f.key))}>
                        <Trash2 size={15} />
                      </button>
                    </li>
                  )
                })}
              </ul>
            )}
            <div className="row">
              <button type="button" className="button small" onClick={() => pick(null)} disabled={frames.length >= 40}>
                <ImagePlus size={14} /> Add pictures
              </button>
              <button type="button" className="button small quiet" onClick={() => setFrames(fs => [...fs, { key: nextKey++, name: '' }])} disabled={frames.length >= 40}>
                <Plus size={14} /> Add a frame without a picture
              </button>
            </div>
            <input ref={fileInput} type="file" accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml" multiple={false} hidden onChange={e => picked(e.target.files)} data-testid="pin-file" />
          </div>
          <p className="hint">Export each frame from Figma (PNG at 2×) and add it here. Leave out the frames that are not part of this work.</p>

          <label className="field">
            <span>Not part of this work</span>
            <textarea value={outOfScope} onChange={e => setOutOfScope(e.target.value)} rows={2} placeholder="Saved cards (later), the promo banner" maxLength={4000} />
          </label>
          <p className="hint">What the design shows that should not be built now. Agents read this too.</p>
          <label className="field">
            <span>Notes</span>
            <textarea value={notes} onChange={e => setNotes(e.target.value)} rows={2} maxLength={4000} />
          </label>
          {problem && <p className="form-error">{problem}</p>}
          <div className="modal-actions">
            {index >= 0 && (
              <button type="button" className="button danger" onClick={() => setRemoving(true)} disabled={busy}>
                Unpin
              </button>
            )}
            <span className="spacer" />
            <button type="button" className="button" onClick={onClose} disabled={busy}>
              Cancel
            </button>
            <button type="submit" className="button primary" disabled={busy || !ready}>
              {busy ? 'Saving…' : index < 0 ? 'Pin' : 'Save'}
            </button>
          </div>
        </form>
      </Modal>
      {removing && (
        <ConfirmDialog title="Unpin the design?" action="Unpin" danger onClose={() => setRemoving(false)} onConfirm={() => finish(null, new Map(), 'The design is unpinned.')}>
          The block leaves the page. Its pictures stay in the workspace and in the page’s history.
        </ConfirmDialog>
      )}
    </>
  )
}
