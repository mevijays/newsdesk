import { plainText } from '../editor'

/** Headline and text as words, for comparisons. */
export const readable = (title: string, content: string) => `${title.trim()}\n\n${plainText(content)}`.trim()

export function languageTag(language: string | undefined, sample: string): string | undefined {
  if (language === 'hi') return 'hi'
  if (language === 'en') return 'en'
  // No spelling dictionary knows Hinglish. Marking it as Hindi in Latin letters stops English checking.
  if (language === 'hinglish') return 'hi-Latn'
  return /[ऀ-ॿ]/.test(sample) ? 'hi' : undefined
}
