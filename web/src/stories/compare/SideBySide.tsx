import { useMemo } from 'react'
import { compareWords, type Piece } from '../../lib/compare'
import { cx } from '../../lib/cx'

interface Side {
  label: string
  text: string
}

const Marked = ({ pieces, tone }: { pieces: Piece[]; tone: 'left' | 'right' }) => (
  <>
    {pieces.map((p, i) =>
      p.changed ? (
        <mark
          key={i}
          className={cx(
            'rounded-sm text-ink underline decoration-2 underline-offset-4',
            tone === 'left' ? 'bg-warn-wash decoration-warn' : 'bg-accent-wash decoration-accent',
          )}
        >
          {p.text}
        </mark>
      ) : (
        <span key={i}>{p.text}</span>
      ),
    )}
  </>
)

/** Two texts beside each other, with the words that differ marked on both sides. */
export function SideBySide({ left, right, className }: { left: Side; right: Side; className?: string }) {
  const c = useMemo(() => compareWords(left.text, right.text), [left.text, right.text])
  return (
    <div className={className}>
      {c.same ? (
        <p className="mb-3 rounded-md bg-sunken px-3 py-2 text-soft">The words are the same. Only formatting or pictures differ.</p>
      ) : (
        <p className="mb-3 text-sm text-soft">Words that differ are marked and underlined.</p>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        {[
          [left, c.left, 'left'] as const,
          [right, c.right, 'right'] as const,
        ].map(([side, pieces, tone]) => (
          <section key={tone} className="min-w-0 rounded-lg border border-line bg-surface p-4">
            <h3 className="mb-2 text-sm font-semibold text-soft">{side.label}</h3>
            <div dir="auto" className="font-serif text-base/7 whitespace-pre-wrap wrap-anywhere">
              {side.text ? <Marked pieces={pieces} tone={tone} /> : <span className="text-faint">Empty</span>}
            </div>
          </section>
        ))}
      </div>
    </div>
  )
}
