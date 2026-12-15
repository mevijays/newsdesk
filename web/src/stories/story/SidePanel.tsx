import type { Media, Profile, Term } from '../../api/types'
import { SEOSection } from '../../companion/SEOSection'
import { seoOf } from '../../companion/seo'
import { can } from '../../lib/abilities'
import { formatSite, localTimeIfDifferent, zoneName } from '../../lib/siteTime'
import { Badge, Button, Field, Icon, Select, StatusDot, Switch, TextArea } from '../../ui'
import type { Edits, Fields, FullPost } from '../fields'
import { canMakeSticky, canTrashStory } from '../publishing'
import { statusText, statusTone, syncWords } from '../words'
import { Checklist, type ChecklistResult } from '../checklist/Checklist'
import type { FixTarget } from '../checklist/rules'
import { Categories, FeaturedImage, PanelSection, SlugField, Tags } from './panelParts'

interface Props {
  post: FullPost
  fields: Fields
  profile: Profile
  categories: Term[]
  tags: Term[]
  featured: Media | null
  readOnly: boolean
  onChange: (e: Edits) => void
  onPickFeatured: () => void
  onHistory: () => void
  onTrash: () => void
  /** The pre-publish checklist; left out for stories this account cannot change. */
  checklist?: ChecklistResult
  onFix: (target: FixTarget) => void
}

const languages = [
  ['auto', 'Find out from the text'],
  ['en', 'English'],
  ['hi', 'Hindi'],
  ['hinglish', 'Hinglish'],
] as const

export function SidePanel({ post, fields, profile, categories, tags, featured, readOnly, onChange, onPickFeatured, onHistory, onTrash, checklist, onFix }: Props) {
  const sync = syncWords[post.syncState]
  const local = post.scheduledAt && localTimeIfDifferent(post.scheduledAt, profile)
  return (
    <div className="text-[0.9375rem]">
      <PanelSection title="Status">
        <div className="space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={statusTone(post.status)}>{statusText(post)}</Badge>
            <StatusDot tone={sync.tone}>{sync.text}</StatusDot>
          </div>
          {post.status === 'future' && post.scheduledAt && (
            <p className="text-sm">
              Goes out {formatSite(post.scheduledAt, profile, 'full')}
              <span className="block text-faint">
                Site time, {zoneName(profile)}
                {local && `. On this computer: ${local}`}
              </span>
            </p>
          )}
          {post.link && post.remoteStatus === 'publish' && (
            <a href={post.link} target="_blank" rel="noopener noreferrer" className="block text-sm text-accent underline underline-offset-3 wrap-anywhere">
              See it on the site <Icon name="external-link" />
              <span className="sr-only">(new tab)</span>
            </a>
          )}
          <Field label="Story language" hint="Helps spelling checks. Hinglish is never treated as English.">
            <Select value={(fields.meta.language as string) ?? 'auto'} disabled={readOnly} onChange={(e) => onChange({ meta: { ...fields.meta, language: e.target.value as 'auto' } })}>
              {languages.map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
            </Select>
          </Field>
          {canMakeSticky(profile.user) && (
            <Switch label="Keep at the top of the front page" checked={fields.sticky} onChange={(sticky) => !readOnly && onChange({ sticky })} />
          )}
        </div>
      </PanelSection>
      {checklist && (
        <PanelSection title="Ready to publish?">
          <Checklist list={checklist} title="Ready to publish?" compact onFix={onFix} className="border-0 p-0" />
        </PanelSection>
      )}
      <PanelSection title="Categories" fix="categories">
        <Categories all={categories} value={fields.categories} readOnly={readOnly} onChange={(c) => onChange({ categories: c })} />
      </PanelSection>
      <PanelSection title="Tags">
        <Tags all={tags} value={fields.tags} readOnly={readOnly} onChange={(t) => onChange({ tags: t })} />
      </PanelSection>
      <PanelSection title="Featured image" fix="featured">
        <FeaturedImage
          image={featured}
          missing={!!fields.featuredMediaId && !featured}
          canUpload={can(profile.user, 'upload_files')}
          readOnly={readOnly}
          onPick={onPickFeatured}
          onRemove={() => onChange({ featuredMediaId: '' })}
        />
      </PanelSection>
      <PanelSection title="Summary" defaultOpen={!!fields.excerpt} fix="excerpt">
        <Field label={<span className="sr-only">Summary</span>} hint="Shown in lists and when the story is shared. Leave it empty to use the first lines.">
          <TextArea rows={3} value={fields.excerpt} readOnly={readOnly} onChange={(e) => onChange({ excerpt: e.target.value })} />
        </Field>
      </PanelSection>
      {profile.hasCompanion && (
        <PanelSection title="Search engines (SEO)" defaultOpen={hasSEO(fields)} fix="seo">
          <SEOSection meta={fields.meta} headline={fields.title} readOnly={readOnly} onChange={(meta) => onChange({ meta })} />
        </PanelSection>
      )}
      <PanelSection title="Web address" defaultOpen={false}>
        <SlugField slug={fields.slug} title={fields.title} link={post.link} readOnly={readOnly} onChange={(slug) => onChange({ slug })} />
      </PanelSection>
      <div className="flex flex-wrap gap-2 py-3">
        <Button size="sm" icon="history" onClick={onHistory}>
          History
        </Button>
        {post.status !== 'trash' && canTrashStory(profile.user, post) && (
          <Button size="sm" icon="trash-o" variant="ghost" className="text-danger" onClick={onTrash}>
            Move to trash
          </Button>
        )}
      </div>
    </div>
  )
}

const hasSEO = (fields: Fields) => {
  const seo = seoOf(fields.meta)
  return !!(seo.title || seo.description || seo.focusKeyword)
}
