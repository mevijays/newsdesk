import { useId } from 'react'
import type { PostMeta } from '../api/types'
import { cx } from '../lib/cx'
import { Field, Icon, Input } from '../ui'
import { descriptionAdvice, destination, SEO_LIMITS, seoOf, titleAdvice, withSEO, type Advice } from './seo'

interface Props {
  meta: PostMeta
  headline: string
  readOnly: boolean
  onChange: (meta: PostMeta) => void
}

const adviceTone = { ok: 'text-ok', warn: 'text-warn', neutral: 'text-faint' } as const

const AdviceLine = ({ advice }: { advice: Advice }) => (
  <span className={cx('flex gap-1.5', adviceTone[advice.tone])}>
    {advice.tone !== 'neutral' && <Icon name={advice.tone === 'ok' ? 'check' : 'exclamation-triangle'} className="mt-1" />}
    <span className={advice.tone === 'neutral' ? undefined : 'text-soft'}>{advice.text}</span>
  </span>
)

/** SEO title, description and focus keyword, for sites with the NewsDesk plugin. */
export function SEOSection({ meta, headline, readOnly, onChange }: Props) {
  const seo = seoOf(meta)
  const descId = useId()
  const set = (change: Parameters<typeof withSEO>[1]) => !readOnly && onChange(withSEO(meta, change))
  return (
    <div className="space-y-4">
      <p className="text-sm text-soft">{destination(seo)}</p>
      <Field label="SEO title" hint={<AdviceLine advice={titleAdvice(seo.title, headline)} />}>
        <Input
          value={seo.title}
          readOnly={readOnly}
          maxLength={SEO_LIMITS.title}
          placeholder={headline || 'The headline'}
          onChange={(e) => set({ title: e.target.value })}
        />
      </Field>
      <div>
        <label htmlFor={descId} className="mb-1.5 block font-semibold">
          Description for search results
        </label>
        <textarea
          id={descId}
          dir="auto"
          rows={3}
          value={seo.description}
          readOnly={readOnly}
          maxLength={SEO_LIMITS.description}
          aria-describedby={`${descId}-hint`}
          onChange={(e) => set({ description: e.target.value.replace(/\s*\n\s*/g, ' ') })}
          className="block w-full rounded-md border border-edge bg-surface px-3 py-2 text-base/7"
        />
        <p id={`${descId}-hint`} className="mt-1.5 text-sm">
          <AdviceLine advice={descriptionAdvice(seo.description)} />
        </p>
      </div>
      <Field label="Focus keyword" hint="The word or phrase readers would search for, such as “chunav results”.">
        <Input value={seo.focusKeyword} readOnly={readOnly} maxLength={SEO_LIMITS.focusKeyword} onChange={(e) => set({ focusKeyword: e.target.value })} />
      </Field>
    </div>
  )
}
