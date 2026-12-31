import { Plus } from 'lucide-react'
import { Link, useParams } from 'react-router'

import { messageOf } from '../api'
import { ItemBrowser } from '../components/item-browser'
import { ButtonLink } from '../components/ui/button'
import { Words } from '../components/words'
import { useItems, usePages, useTitle } from '../hooks'
import { t } from '../language'
import { isOn } from '../menu'

/** A page that the person made and named. */
export function OwnPage() {
  const { id = '' } = useParams()
  const pages = usePages()
  const items = useItems()
  const page = pages.data?.find((p) => p.id === id && p.name)
  useTitle(page?.name ?? '')
  if (pages.isPending || items.isPending) return null
  if (pages.isError) return <p className="problem">{messageOf(pages.error)}</p>
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  if (!page)
    return (
      <p className="muted">
        <Words text="This page no longer exists. Your pages are listed in <0>Settings</0>." tags={[<Link to="/settings#pages" />]} />
      </p>
    )
  return (
    <>
      <header className="page-head">
        <h1>{page.name}</h1>
        <ButtonLink icon={Plus} to={`/add?page=${page.id}`}>
          {t('Add to this page')}
        </ButtonLink>
      </header>
      <ItemBrowser
        key={page.id}
        items={items.data.filter((i) => isOn(i, page))}
        commonTag={page.name}
        empty={t('Nothing is on this page yet. Add a title or any web address, or open something in your library and tick this page there.')}
      />
    </>
  )
}
