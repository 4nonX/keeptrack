import { LayoutGrid, List } from 'lucide-react'
import type { ReactNode } from 'react'

import { filtered, useFilters } from '../filters'
import { t } from '../language'
import { useLook } from '../look'
import { sorts } from '../sorts'
import type { Item } from '../types'
import { FilterBar } from './filter-bar'
import { Entries } from './poster'
import { Segments } from './ui/tabs'

/** Items with everything needed to find one among them. */
export function ItemBrowser({ items, commonTag, empty }: { items: Item[]; commonTag?: string; empty: ReactNode }) {
  const { filters, set } = useFilters()
  const { look, change } = useLook()
  const shown = filtered(items, filters, look.groups).sort((sorts[filters.sort || look.sort] ?? sorts.recent!).compare)
  return (
    <>
      <FilterBar items={items} filters={filters} set={set} usualSort={look.sort} commonTag={commonTag}>
        <Segments
          label={t('Show titles as')}
          value={look.view}
          onPick={(view) => change({ view })}
          options={[
            { value: 'covers', name: t('Covers'), icon: LayoutGrid },
            { value: 'list', name: t('List'), icon: List },
          ]}
        />
      </FilterBar>
      {shown.length > 0 ? <Entries items={shown} /> : <p className="muted">{items.length === 0 ? empty : t('Nothing matches these filters.')}</p>}
    </>
  )
}
