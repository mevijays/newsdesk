import { useId, useState, type FormEvent, type KeyboardEvent } from 'react'
import { Button, Dialog, Icon, RadioGroup, type Choice } from '../../ui'
import { findTemplate, kinds, languageNames, languagesOf, type TemplateKind, type TemplateLanguage } from './templates'

export type TemplatePick = { kind: 'blank' } | { kind: TemplateKind; language: TemplateLanguage; content: string }

/** The last language chosen, a layout preference kept in this browser. */
const LANGUAGE_KEY = 'newsdesk.template.language'
const storedLanguage = (): TemplateLanguage => {
  const v = localStorage.getItem(LANGUAGE_KEY)
  return v === 'hi' || v === 'hinglish' ? v : 'en'
}

const languageLabel = (l: TemplateLanguage) =>
  l === 'hi' ? (
    <>
      <span lang="hi">हिन्दी</span> (Hindi)
    </>
  ) : (
    languageNames[l]
  )

interface Props {
  title: string
  confirmLabel: string
  /** Offers "Blank" first, chosen at the start. */
  blank?: boolean
  busy?: boolean
  onClose: () => void
  onChoose: (pick: TemplatePick) => void
}

/** A choice of template and its language. Arrow keys move within a group, Enter starts. */
export function TemplateDialog({ title, confirmLabel, blank, busy, onClose, onChoose }: Props) {
  const formId = useId()
  const [kind, setKind] = useState<TemplateKind | 'blank'>(blank ? 'blank' : 'breaking')
  const [wanted, setWanted] = useState<TemplateLanguage>(storedLanguage)
  const languages = kind === 'blank' ? [] : languagesOf(kind)
  const language = languages.includes(wanted) ? wanted : 'en'

  const options: Choice<TemplateKind | 'blank'>[] = [
    ...(blank ? [{ value: 'blank' as const, label: 'Blank', hint: 'An empty story.' }] : []),
    ...kinds.map((k) => ({ value: k.kind, label: k.name, hint: k.description })),
  ]
  const submit = (e?: FormEvent) => {
    e?.preventDefault()
    if (busy) return
    if (kind === 'blank') return onChoose({ kind })
    localStorage.setItem(LANGUAGE_KEY, language)
    onChoose({ kind, language, content: findTemplate(kind, language)!.content })
  }
  // Browsers do not send a form from a radio button on Enter.
  const enter = (e: KeyboardEvent) => {
    if (e.key === 'Enter' && e.target instanceof HTMLInputElement && e.target.type === 'radio') submit(e)
  }

  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" form={formId} variant="primary" busy={busy}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      <form id={formId} onSubmit={submit} onKeyDown={enter} className="space-y-5">
        <RadioGroup legend="Kind of story" options={options} value={kind} onChange={setKind} autoFocus />
        {kind !== 'blank' && (
          <>
            <RadioGroup
              legend="Language"
              inline
              options={languages.map((l) => ({ value: l, label: languageLabel(l) }))}
              value={language}
              onChange={setWanted}
            />
            <p className="text-sm text-soft">
              The template has headings and short instructions in double brackets, like [[this]]. Click an instruction to replace it with your text.
              The checklist reminds you of any left before publishing.
            </p>
          </>
        )}
      </form>
    </Dialog>
  )
}

/** Shown above an empty story: start from a template instead. */
export function TemplateOffer({ onChoose }: { onChoose: (content: string, language: TemplateLanguage) => void }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2 text-sm text-soft">
      <Icon name="file-text-o" />
      <span>Empty story.</span>
      <Button size="sm" variant="ghost" className="text-accent" onClick={() => setOpen(true)}>
        Start from a template
      </Button>
      {open && (
        <TemplateDialog
          title="Start from a template"
          confirmLabel="Use template"
          onClose={() => setOpen(false)}
          onChoose={(pick) => {
            setOpen(false)
            if (pick.kind !== 'blank') onChoose(pick.content, pick.language)
          }}
        />
      )}
    </div>
  )
}
