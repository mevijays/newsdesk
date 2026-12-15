// Built-in story templates: headings and short instructions, in English, Hindi and Hinglish.
// Custom templates come in a later version.

import type { StoryLanguage } from '../../api/types'
import { wrapBlock } from '../../editor/blocks'
import { escapeText } from '../../editor/html'
import { instruction } from '../../editor/instructionText'

export type TemplateKind = 'breaking' | 'match' | 'obituary' | 'interview'
export type TemplateLanguage = Exclude<StoryLanguage, 'auto'>

export interface Template {
  id: string
  kind: TemplateKind
  language: TemplateLanguage
  /** Block markup, as the editor writes it. */
  content: string
}

export const kinds: { kind: TemplateKind; name: string; description: string }[] = [
  { kind: 'breaking', name: 'Breaking news', description: 'The main facts first, then what is known and not known yet.' },
  { kind: 'match', name: 'Match report', description: 'Result, how the match went, players, quotes, next match.' },
  { kind: 'obituary', name: 'Obituary', description: 'Who they were, their life and work, tributes, family.' },
  { kind: 'interview', name: 'Interview', description: 'Introduction, then questions and answers.' },
]

export const languageNames: Record<TemplateLanguage, string> = { en: 'English', hi: 'हिन्दी (Hindi)', hinglish: 'Hinglish' }

/** A heading, or a paragraph of instruction. */
type Part = { h: string } | { do: string }

const write = (parts: Part[]) =>
  parts
    .map((p) =>
      'h' in p
        ? wrapBlock('heading', '', `<h2 class="wp-block-heading">${escapeText(p.h)}</h2>`)
        : wrapBlock('paragraph', '', `<p>${escapeText(instruction(p.do))}</p>`),
    )
    .join('\n\n')

const texts: Record<string, Part[]> = {
  'breaking-en': [
    { do: 'First paragraph: what happened, where and when, in one or two sentences.' },
    { do: 'Second paragraph: who is affected and what happens next.' },
    { h: 'What we know' },
    { do: 'The confirmed facts, each with its source.' },
    { h: 'What we do not know yet' },
    { do: 'Open questions. Say that the story will be updated.' },
  ],
  'breaking-hi': [
    { do: 'पहला पैराग्राफ़: क्या हुआ, कहाँ और कब, एक या दो वाक्यों में।' },
    { do: 'दूसरा पैराग्राफ़: किन लोगों पर असर है और आगे क्या होगा।' },
    { h: 'अब तक क्या पता है' },
    { do: 'पुष्ट तथ्य, हर तथ्य के स्रोत के साथ।' },
    { h: 'अभी क्या पता नहीं है' },
    { do: 'जो सवाल बाकी हैं। बताएँ कि ख़बर अपडेट की जाएगी।' },
  ],
  'breaking-hinglish': [
    { do: 'Pehla paragraph: kya hua, kahan aur kab, ek ya do lines mein.' },
    { h: 'Ab tak kya pata hai' },
    { do: 'Confirmed facts, har fact ke source ke saath.' },
    { h: 'Aage kya' },
    { do: 'Kya abhi pata nahin hai. Batayein ki story update hogi.' },
  ],
  'match-en': [
    { do: 'The result first: who won, the score, and where the match was played.' },
    { h: 'How the match went' },
    { do: 'The key moments in order: goals, wickets, turning points.' },
    { h: 'Players to note' },
    { do: 'The best performers, with their numbers.' },
    { h: 'What they said' },
    { do: 'A quote from a captain, coach or player, with the name.' },
    { h: 'What comes next' },
    { do: 'The next match: date and place.' },
  ],
  'match-hi': [
    { do: 'पहले नतीजा: कौन जीता, स्कोर क्या रहा, मैच कहाँ हुआ।' },
    { h: 'मैच का हाल' },
    { do: 'मुख्य पल क्रम से: गोल, विकेट, मैच का मोड़।' },
    { h: 'ख़ास खिलाड़ी' },
    { do: 'सबसे अच्छा खेलने वाले खिलाड़ी, उनके आँकड़ों के साथ।' },
    { h: 'किसने क्या कहा' },
    { do: 'कप्तान, कोच या खिलाड़ी का बयान, नाम के साथ।' },
    { h: 'आगे क्या' },
    { do: 'अगला मैच: तारीख़ और जगह।' },
  ],
  'obituary-en': [
    { do: 'Full name, age, what they were known for, and when and where they died.' },
    { do: 'The cause of death, only if the family or an official source confirmed it.' },
    { h: 'Life and work' },
    { do: 'Early life, career and main achievements, in order.' },
    { h: 'Tributes' },
    { do: 'Words from family, colleagues or public figures, with their names.' },
    { h: 'Family and funeral' },
    { do: 'Family members, and the time and place of the funeral if it is public.' },
  ],
  'obituary-hi': [
    { do: 'पूरा नाम, उम्र, वे किस लिए जाने जाते थे, और उनका निधन कब और कहाँ हुआ।' },
    { do: 'मृत्यु का कारण, सिर्फ़ तब जब परिवार या किसी आधिकारिक स्रोत ने पुष्टि की हो।' },
    { h: 'जीवन और काम' },
    { do: 'शुरुआती जीवन, करियर और मुख्य उपलब्धियाँ, क्रम से।' },
    { h: 'श्रद्धांजलि' },
    { do: 'परिवार, साथियों या जानी-मानी हस्तियों के शब्द, उनके नाम के साथ।' },
    { h: 'परिवार और अंतिम संस्कार' },
    { do: 'परिवार के सदस्य, और अंतिम संस्कार का समय और जगह, अगर यह सार्वजनिक है।' },
  ],
  'interview-en': [
    { do: 'Introduction: who the person is, and why this interview matters now.' },
    { h: instruction('First question') },
    { do: 'The answer, in the person’s own words.' },
    { h: instruction('Second question') },
    { do: 'The answer.' },
    { do: 'Closing line: where and when the interview took place.' },
  ],
  'interview-hi': [
    { do: 'परिचय: यह व्यक्ति कौन है, और यह बातचीत अभी क्यों अहम है।' },
    { h: instruction('पहला सवाल') },
    { do: 'जवाब, उनके अपने शब्दों में।' },
    { h: instruction('दूसरा सवाल') },
    { do: 'जवाब।' },
    { do: 'आख़िरी पंक्ति: बातचीत कहाँ और कब हुई।' },
  ],
}

export const templates: Template[] = Object.entries(texts).map(([id, parts]) => {
  const [kind, language] = id.split('-') as [TemplateKind, TemplateLanguage]
  return { id, kind, language, content: write(parts) }
})

export const findTemplate = (kind: TemplateKind, language: TemplateLanguage) => templates.find((t) => t.kind === kind && t.language === language)

/** The languages a kind of template comes in. */
export const languagesOf = (kind: TemplateKind) => templates.filter((t) => t.kind === kind).map((t) => t.language)
