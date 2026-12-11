import { describe, expect, it } from 'vitest'
import { cleanSlug, suggestSlug } from './slug'

const all = (pairs: string) =>
  pairs
    .trim()
    .split(/\s*\n\s*/)
    .map((l) => l.split(/\s+/) as [string, string])

describe('Hindi words in Latin letters', () => {
  it.each(all(`
    राम ram
    भारत bharat
    न na
    दिल्ली dilli
    कमल kamal
    मुंबई mumbai
    हैं hain
    नहीं nahin
    में mein
    हुआ hua
    आज aaj
    गाँव gaon
    छाँव chhanv
  `))('%s: silent vowel at the end, %s', (hindi, latin) => expect(suggestSlug(hindi)).toBe(latin))

  it.each(all(`
    सरकार sarkar
    जनता janta
    जनपद janpad
    राजनीति rajniti
    समाचार samachar
    प्रधानमंत्री pradhanmantri
    मुख्यमंत्री mukhyamantri
    लोकसभा loksabha
    विधानसभा vidhansabha
    राज्यसभा rajyasabha
    नगरपालिका nagarpalika
    समझौता samjhauta
    मंगलवार mangalvar
    उत्तराखंड uttarakhand
  `))('%s: silent vowel inside, %s', (hindi, latin) => expect(suggestSlug(hindi)).toBe(latin))

  it.each(all(`
    राष्ट्र rashtra
    मित्र mitra
    राज्य rajya
    विश्व vishwa
    स्वास्थ्य swasthya
    राष्ट्रीय rashtriya
    मार्ग marg
    युद्ध yuddh
    विज्ञान vigyan
    यज्ञ yagya
    क्षेत्र kshetra
    परीक्षा pariksha
    श्री shri
    अच्छा achha
    बच्चा baccha
    द्वारा dwara
    कृषि krishi
  `))('%s: joined letters, %s', (hindi, latin) => expect(suggestSlug(hindi)).toBe(latin))

  it.each(all(`
    ज़मीन zamin
    ख़बर khabar
    फ़िल्म film
    फिल्म film
    क़तर qatar
    लड़का ladka
    पढ़ाई padhai
    चंडीगढ़ chandigarh
    ऑफ़िस ofis
  `))('%s: dotted letters, %s', (hindi, latin) => {
    expect(suggestSlug(hindi.normalize('NFC'))).toBe(latin)
    expect(suggestSlug(hindi.normalize('NFD'))).toBe(latin)
  })

  it('accepts the single-character form of dotted letters', () => {
    expect(suggestSlug('ज़मीन')).toBe('zamin')
  })
})

describe('headlines', () => {
  it.each([
    ['प्रधानमंत्री ने २०२६ में 5 योजनाओं का किया ऐलान', 'pradhanmantri-ne-2026-mein-5-yojnaon-ka-kiya-ailan'],
    ['Budget 2026: क्या सस्ता, क्या महंगा?', 'budget-2026-kya-sasta-kya-mahanga'],
    ['Delhi mein aaj bhaari baarish, school band', 'delhi-mein-aaj-bhaari-baarish-school-band'],
    ['Council won’t raise the ₹10,000 fee', 'council-wont-raise-the-10000-fee'],
    ['Café São José', 'cafe-sao-jose'],
    ['दिल्ली-मुंबई एक्सप्रेसवे', 'dilli-mumbai-expressway'],
    ['  … ', ''],
    ['சென்னை', ''],
  ])('%s', (headline, slug) => expect(suggestSlug(headline)).toBe(slug))

  it('cuts long ones between words', () => {
    const slug = suggestSlug('उत्तर प्रदेश के कई ज़िलों में भारी बारिश की चेतावनी जारी, प्रशासन ने स्कूल बंद रखने के आदेश दिए')
    expect(slug.length).toBeLessThanOrEqual(60)
    expect(slug).toMatch(/^uttar-pradesh-ke-kai-zilon-mein-bhari-barish-ki-chetavni/)
    expect(slug).not.toMatch(/-$/)
    expect(suggestSlug('x'.repeat(90))).toHaveLength(60)
  })
})

it('cleans a typed address without removing Hindi', () => {
  expect(cleanSlug('  My Story! Part 2 ')).toBe('my-story-part-2')
  expect(cleanSlug('दिल्ली की ख़बर')).toBe('दिल्ली-की-ख़बर'.normalize('NFC'))
  expect(cleanSlug('--')).toBe('')
})
