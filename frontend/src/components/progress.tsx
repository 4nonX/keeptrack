import type { Item } from '../types'
import { clock, isEpisodic, unfinished } from '../format'
import { t } from '../language'

const maxTicks = 26

/** One tick per episode, filled as they are watched. Long shows get a plain bar. */
export function Ticks({ item }: { item: Item }) {
  if (item.kind === 'book') {
    if (item.total_episodes === 0 || item.progress_episode === 0) return null
    return <Bar value={item.progress_episode / item.total_episodes} label={t('Page {page} of {total}', { page: item.progress_episode, total: item.total_episodes })} />
  }
  if (!isEpisodic(item)) {
    if (item.duration_seconds === 0) return null
    return <Bar value={item.position_seconds / item.duration_seconds} label={t('{time} of {length}', { time: clock(item.position_seconds), length: clock(item.duration_seconds) })} />
  }
  const total = Math.max(item.total_episodes, item.aired_count, item.watched_count)
  if (total === 0) return null
  const label = item.total_episodes
    ? t('{watched} of {n} episodes watched', { watched: item.watched_count, n: item.total_episodes })
    : t('{watched} of {n} aired episodes watched', { watched: item.watched_count, n: total })
  if (total > maxTicks) return <Bar value={item.watched_count / total} label={label} />
  const aired = item.air_status === 'airing' ? Math.max(item.aired_count, item.watched_count) : total
  const part = unfinished(item) && item.duration_seconds > 0 ? item.position_seconds / item.duration_seconds : 0
  return (
    <span className="ticks" role="img" aria-label={label}>
      {Array.from({ length: total }, (_, i) => (
        <i key={i} className={i < item.watched_count ? 'seen' : i >= aired ? 'unaired' : ''}>
          {i === item.watched_count && part > 0 && <b style={{ width: `${part * 100}%` }} />}
        </i>
      ))}
    </span>
  )
}

function Bar({ value, label }: { value: number; label: string }) {
  return (
    <span className="bar" role="img" aria-label={label}>
      <b style={{ width: `${Math.min(1, value) * 100}%` }} />
    </span>
  )
}

/** Progress in words. */
export function progressText(item: Item): string {
  if (item.kind === 'book') {
    if (item.progress_episode === 0 || item.status === 'completed') return ''
    return item.total_episodes > 0 ? t('page {page} of {total}', { page: item.progress_episode, total: item.total_episodes }) : t('page {page}', { page: item.progress_episode })
  }
  if (isEpisodic(item)) {
    const total = item.total_episodes
    if (item.watched_count === 0 && total === 0) return ''
    return total > 0 ? t('{count} of {total}', { count: item.watched_count, total }) : t('{n} so far', { n: item.watched_count })
  }
  if (item.duration_seconds > 0) return t('{time} of {length}', { time: clock(item.position_seconds), length: clock(item.duration_seconds) })
  return ''
}
