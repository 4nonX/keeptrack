import { Link } from 'react-router'

import { messageOf } from '../api'
import { ItemBrowser } from '../components/item-browser'
import { useItems, useTitle } from '../hooks'

export function LibraryPage() {
  useTitle('Library')
  const items = useItems()
  if (items.isPending) return null
  if (items.isError) return <p className="problem">{messageOf(items.error)}</p>
  return (
    <>
      <h1 className="visually-hidden">Library</h1>
      <ItemBrowser
        items={items.data}
        empty={
          <>
            Your library is empty. <Link to="/add">Add a title</Link> or <Link to="/import">import your tabs</Link>.
          </>
        }
      />
    </>
  )
}
