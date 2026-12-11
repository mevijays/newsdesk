// Suggests a web address in Latin letters. Hindi is written the way Hinglish writers spell it
// ("pradhanmantri", "sarkar"), not in a scholarly transliteration. The writer can always change it.

const consonants: Record<string, string> = {
  क: 'k', ख: 'kh', ग: 'g', घ: 'gh', ङ: 'n',
  च: 'ch', छ: 'chh', ज: 'j', झ: 'jh', ञ: 'n',
  ट: 't', ठ: 'th', ड: 'd', ढ: 'dh', ण: 'n',
  त: 't', थ: 'th', द: 'd', ध: 'dh', न: 'n',
  // News copy rarely types the dot under फ, and film, faisla and giraftar are spelled with f.
  प: 'p', फ: 'f', ब: 'b', भ: 'bh', म: 'm',
  य: 'y', र: 'r', ल: 'l', व: 'v', ळ: 'l',
  श: 'sh', ष: 'sh', स: 's', ह: 'h',
}
/** With a nukta, the dot below. ड़ and ढ़ stay d and dh, as in ladka and padhai. */
const dotted: Record<string, string> = { क: 'q', ख: 'kh', ग: 'g', ज: 'z', झ: 'zh' }

const vowels: Record<string, string> = {
  अ: 'a', आ: 'a', इ: 'i', ई: 'i', उ: 'u', ऊ: 'u', ऋ: 'ri', ए: 'e', ऐ: 'ai', ओ: 'o', औ: 'au', ऍ: 'e', ऑ: 'o', ऎ: 'e', ऒ: 'o', ॲ: 'a',
}
const signs: Record<string, string> = {
  'ा': 'a', 'ि': 'i', 'ी': 'i', 'ु': 'u', 'ू': 'u', 'ृ': 'ri', 'े': 'e', 'ै': 'ai', 'ो': 'o', 'ौ': 'au', 'ॅ': 'e', 'ॉ': 'o', 'ॆ': 'e', 'ॊ': 'o',
}
const NUKTA = '़'
const HALANT = '्'
const NASAL = /[ंँ]/
const LABIAL = /^[पफबभम]/

/** Spellings the rules cannot find, mostly English words that are frequent in Hindi headlines. */
const fixedWords: Record<string, string> = {
  में: 'mein', ॐ: 'om', गाँव: 'gaon', गांव: 'gaon',
  पुलिस: 'police', कोर्ट: 'court', सुप्रीम: 'supreme', हाईकोर्ट: 'highcourt', स्कूल: 'school', बजट: 'budget',
  क्रिकेट: 'cricket', टीम: 'team', मैच: 'match', रेलवे: 'railway', एक्सप्रेस: 'express', एक्सप्रेसवे: 'expressway',
}
/** Second halves of compounds, whose first vowel is always spoken: lok-sabha, nagar-palika. */
const secondHalf = /^(.{2,}?)(सभा|सभाओं|पालिका|परिषद|परिषद्)$/u

/** A consonant with the vowel after it. `schwa` is the unwritten "a", which is often silent. */
interface Letter {
  text: string
  vowel: string
  schwa?: boolean
  /** Follows another consonant without a vowel between, or a nasal. */
  joined?: boolean
  /** A vowel without a consonant before it. */
  bare?: boolean
  source: string
}

function letters(word: string): Letter[] {
  const out: Letter[] = []
  let joined = false
  for (let i = 0; i < word.length; i++) {
    const c = word[i]!
    const prev = out.at(-1)
    if (consonants[c]) {
      let text = consonants[c]
      if (word[i + 1] === NUKTA) {
        text = dotted[c] ?? text
        i++
      }
      if (c === 'व' && joined && prev && !prev.bare && !prev.vowel) text = 'w' // swasthya, vishwa
      const next = word[i + 1] ?? ''
      const letter: Letter = { text, vowel: 'a', schwa: true, joined, source: c }
      joined = false
      if (next === HALANT) {
        Object.assign(letter, { vowel: '', schwa: false })
        joined = true
        i++
      } else if (signs[next]) {
        Object.assign(letter, { vowel: signs[next], schwa: false })
        i++
      }
      out.push(letter)
    } else if (vowels[c]) {
      const vowel = c === 'आ' && !out.length ? 'aa' : vowels[c]
      out.push({ text: '', vowel, bare: true, source: c })
      joined = false
    } else if (NASAL.test(c) && prev) {
      prev.schwa = false // a vowel under a nasal is always spoken
      prev.vowel += LABIAL.test(word.slice(i + 1)) ? 'm' : 'n'
      joined = true
    } else if (c === 'ः' && prev && i === word.length - 1) {
      prev.schwa = false
      prev.vowel += 'h'
    } else if (/[०-९]/.test(c)) {
      out.push({ text: String(c.charCodeAt(0) - 0x966), vowel: '', source: c })
    }
  }
  return out
}

/** Drops the "a" that is written but not spoken: राम is ram, सरकार is sarkar. */
function silence(all: Letter[]) {
  const last = all.at(-1)
  const before = all.at(-2)
  if (last?.schwa && before) {
    const needsVowel =
      (last.joined && !before.vowel && /[यरलव]/.test(last.source)) || // mitra, rajya, vishwa
      (last.source === 'ञ' && before.source === 'ज') || // yagya
      (last.source === 'य' && before.vowel === 'i') // rashtriya
    if (!needsVowel) last.vowel = ''
  }
  for (let i = all.length - 2; i > 0; i--) {
    const [prev, it, next] = [all[i - 1]!, all[i]!, all[i + 1]!]
    if (it.schwa && !it.joined && prev.vowel && !next.bare && next.vowel) it.vowel = ''
  }
}

function hindiWord(word: string): string {
  if (fixedWords[word]) return fixedWords[word]
  const compound = secondHalf.exec(word)
  if (compound) return hindiWord(compound[1]!) + hindiWord(compound[2]!)
  const all = letters(word)
  silence(all)
  // ज्ञ is spoken gy.
  all.forEach((l, i) => {
    const next = all[i + 1]
    if (l.source === 'ज' && !l.vowel && next?.source === 'ञ' && next.joined) {
      l.text = 'g'
      next.text = 'y'
    }
  })
  return all
    .map((l) => l.text + l.vowel)
    .join('')
    .replace('chchh', 'chh') // achha
    .replace('chch', 'cch') // baccha
    .replace(/(?<=.g)adh$/, 'arh') // the place name ending गढ़, as in chandigarh
}

/** Lower-case ASCII words. Letters of other scripts are left out. */
function latin(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[‌‍]/g, '')
    .replace(/[ऀ-ॣ०-ॿ]+/g, hindiWord)
    .toLowerCase()
    .replace(/ß/g, 'ss')
    .replace(/æ/g, 'ae')
    .replace(/ø/g, 'o')
    .replace(/[̀-ͯ'’‘ʼ]/g, '')
    .replace(/(?<=\d)[,٬](?=\d)/g, '') // 10,000
}

export function suggestSlug(headline: string, max = 60): string {
  const words = latin(headline).split(/[^a-z0-9]+/).filter(Boolean)
  let slug = words.shift()?.slice(0, max) ?? ''
  for (const w of words) {
    if (slug.length + 1 + w.length > max) break
    slug += `-${w}`
  }
  return slug
}

/** Turns what the writer typed into something WordPress will keep. Hindi letters are allowed here. */
export const cleanSlug = (typed: string) =>
  typed
    .normalize('NFC')
    .trim()
    .toLowerCase()
    .replace(/['’"“”]/g, '')
    .replace(/[^\p{L}\p{M}\p{N}]+/gu, '-')
    .replace(/^-+|-+$/g, '')
