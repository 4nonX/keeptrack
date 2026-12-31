import { ArrowDown, ArrowUp, Pencil, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'

import { kindPlurals, kinds } from '../format'
import { groupName, storedName, usualGroups } from '../groups'
import { useItems } from '../hooks'
import { locale, t } from '../language'
import { useLook } from '../look'
import type { Group, Kind } from '../types'
import { Dialog } from './dialog'

const maxGroups = 40

const contentOf = (group: Group) => [...group.kinds.map((k) => kindPlurals[k]), ...(group.tag ? [t('tag “{tag}”', { tag: group.tag })] : [])].join(', ')

/** Where the person names, fills and orders the groups of the library and the Watch page. */
export function GroupSettings() {
  const { look, change } = useLook()
  const { groups } = look
  const [editing, setEditing] = useState<Group | null>(null)
  const loose = kinds.filter((k) => !groups.some((g) => g.kinds.includes(k)))

  const move = (from: number, by: number) => {
    const next = [...groups]
    const [group] = next.splice(from, 1)
    if (group) next.splice(from + by, 0, group)
    change({ groups: next })
  }
  const save = (group: Group) => {
    const known = groups.some((g) => g.id === group.id)
    // A type is in one group only, and a group that has nothing left goes.
    const next = (known ? groups : [...groups, group])
      .map((g) => (g.id === group.id ? group : { ...g, kinds: g.kinds.filter((k) => !group.kinds.includes(k)) }))
      .filter((g) => g.kinds.length > 0 || g.tag)
    change({ groups: next })
    setEditing(null)
  }
  return (
    <section id="groups">
      <h2>{t('Groups')}</h2>
      <p>{t('The library, the Watch page and your own pages are divided into these groups, in this order. Groups without titles stay hidden.')}</p>
      <ul className="order">
        {groups.map((group, index) => ({ group, index, name: groupName(group) })).map(({ group, index, name }) => (
          <li key={group.id}>
            <span>
              {name} <span className="muted">{contentOf(group) !== name && contentOf(group)}</span>
            </span>
            <button type="button" className="icon-button" aria-label={t('Edit {name}', { name })} onClick={() => setEditing(group)}>
              <Pencil aria-hidden />
            </button>
            <button type="button" className="icon-button" aria-label={t('Remove {name}', { name })} onClick={() => change({ groups: groups.filter((g) => g !== group) })}>
              <Trash2 aria-hidden />
            </button>
            <button type="button" className="icon-button" aria-label={t('Move {name} up', { name })} disabled={index === 0} onClick={() => move(index, -1)}>
              <ArrowUp aria-hidden />
            </button>
            <button type="button" className="icon-button" aria-label={t('Move {name} down', { name })} disabled={index === groups.length - 1} onClick={() => move(index, 1)}>
              <ArrowDown aria-hidden />
            </button>
          </li>
        ))}
      </ul>
      {loose.length > 0 && <p className="muted">{t('In no group: {types}. They are shown last, under “Other”.', { types: loose.map((k) => kindPlurals[k]).join(', ') })}</p>}
      <div className="group-actions">
        <button
          type="button"
          className="button"
          disabled={groups.length >= maxGroups}
          onClick={() => setEditing({ id: Date.now().toString(36) + Math.random().toString(36).slice(2, 8), name: '', kinds: [], tag: '' })}
        >
          {t('Add group')}
        </button>
        <button type="button" className="button" disabled={JSON.stringify(groups) === JSON.stringify(usualGroups)} onClick={() => change({ groups: usualGroups })}>
          {t('Back to one group for each type')}
        </button>
      </div>
      {editing && <GroupDialog group={editing} groups={groups} onSave={save} onClose={() => setEditing(null)} />}
    </section>
  )
}

function GroupDialog({ group, groups, onSave, onClose }: { group: Group; groups: Group[]; onSave: (group: Group) => void; onClose: () => void }) {
  const items = useItems()
  const [name, setName] = useState(group.name && groupName(group))
  const [has, setHas] = useState<Kind[]>(group.kinds)
  const [tag, setTag] = useState(group.tag)
  const tags = [...new Set((items.data ?? []).flatMap((i) => i.tags))].sort((a, b) => a.localeCompare(b, locale))
  const fits = name.trim() !== '' && !tag.includes(',') && (has.length > 0 || tag.trim() !== '')
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (fits) onSave({ id: group.id, name: storedName(group, name.trim().replace(/\s+/g, ' ')), kinds: kinds.filter((k) => has.includes(k)), tag: tag.trim() })
  }
  return (
    <Dialog title={group.name ? t('Edit {name}', { name: groupName(group) }) : t('Add group')} onClose={onClose}>
      <form className="fields" onSubmit={submit}>
        <label>
          {t('Name')}
          <input required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <fieldset className="choices">
          <legend>{t('Types in this group')}</legend>
          {kinds.map((kind) => {
            const from = groups.find((g) => g.id !== group.id && g.kinds.includes(kind))
            return (
              <label key={kind} className="check">
                <input type="checkbox" checked={has.includes(kind)} onChange={(e) => setHas(e.target.checked ? [...has, kind] : has.filter((k) => k !== kind))} />
                <span>
                  {kindPlurals[kind]}
                  {from && has.includes(kind) && <span className="muted"> {t('moves here from “{name}”', { name: groupName(from) })}</span>}
                </span>
              </label>
            )
          })}
        </fieldset>
        <label>
          {t('Everything with this tag')}
          <input maxLength={40} list="group-tags" placeholder={t('Optional, such as Manga')} value={tag} onChange={(e) => setTag(e.target.value)} />
          <datalist id="group-tags">
            {tags.map((t) => (
              <option key={t} value={t} />
            ))}
          </datalist>
        </label>
        <p className="muted">
          {tag.includes(',') ? t('A tag can’t contain a comma.') : t('Pick at least one type or a tag. A title with the tag is in this group instead of the one for its type.')}
        </p>
        <button type="submit" className="button button-main" disabled={!fits}>
          {t('Save')}
        </button>
      </form>
    </Dialog>
  )
}
