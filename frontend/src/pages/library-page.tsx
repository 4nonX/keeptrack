import { Link } from 'react-router'

import { messageOf } from '../api'
import { ItemBrowser } from '../components/item-browser'
import { Words } from '../components/words'
import { useItems, useTitle } from '../hooks'
import { t } from '../language'

export function LibraryPage() {
  useTitle(t('Library'))
  const items = useItems()
  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  return (
    <>
      <h1 className="visually-hidden">{t('Library')}</h1>
      <ItemBrowser
        items={items.data}
        empty={<Words text="Your library is empty. <0>Add a title</0> or <1>import your tabs</1>." tags={[<Link to="/add" />, <Link to="/import" />]} />}
      />
    </>
  )
}
