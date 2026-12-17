// Who made a document and who changed it last, with their avatars, at the top
// of every page and note.
import { Avatar, When } from './ui'

export interface Who {
  name: string
  date: string
}

export function Byline({ created, updated, label = 'document' }: { created?: Who | null; updated?: Who | null; label?: string }) {
  if (!created && !updated) return null
  // One version only: the person who made it is also the last to change it.
  const same = created && updated && created.name === updated.name && created.date === updated.date
  return (
    <p className="byline" aria-label={`Who made and changed this ${label}`}>
      {created && (
        <span className="byline-part">
          <Avatar name={created.name} title={`Created by ${created.name}`} />
          <span>
            Created by <strong>{created.name}</strong> <When date={created.date} />
          </span>
        </span>
      )}
      {updated && !same && (
        <span className="byline-part">
          <Avatar name={updated.name} title={`Last edited by ${updated.name}`} />
          <span>
            Last edited by <strong>{updated.name}</strong> <When date={updated.date} />
          </span>
        </span>
      )}
    </p>
  )
}
