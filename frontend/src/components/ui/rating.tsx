import { t } from '../../language'

/** Ten steps. Picking the current one again takes the rating away. */
export function Rating({ value, labelledBy, onPick }: { value: number; labelledBy: string; onPick: (rating: number) => void }) {
  return (
    <div className="rating" role="group" aria-labelledby={labelledBy}>
      {Array.from({ length: 10 }, (_, i) => i + 1).map((n) => (
        <button key={n} type="button" aria-pressed={value >= n} aria-label={t('{rating} of 10', { rating: n })} onClick={() => onPick(value === n ? 0 : n)}>
          {n}
        </button>
      ))}
    </div>
  )
}
