import type { AIReviewRequest, AIRewrite, AIRewriteRequest, AISuggestion, AITest, Issue } from '../types'
import type { MockContext, MockRoute } from './m3'
import { Refused } from './newsroom'

// A pretend AI service. Words in the address choose what it does: "offline" cannot be reached, "badkey" refuses
// the key, "slow" takes a long time. Review finds the mistakes listed below, in English, Hindi and Hinglish.

const issue = (code: string, title: string, detail: string, fix: string): Issue => ({ code, severity: 'error', title, detail, fix })

const off = issue(
  'ai_off',
  'AI is not set up',
  'No AI service address is saved in Settings.',
  'Open Settings, enter the address of your AI service and press Test connection.',
)

/** Known mistakes: [wrong, right, kind, reason]. */
const MISTAKES: [string, string, AISuggestion['kind'], string][] = [
  ['recieved', 'received', 'spelling', 'Spelt “ei” after c.'],
  ['Goverment', 'Government', 'spelling', 'A letter is missing.'],
  ['goverment', 'government', 'spelling', 'A letter is missing.'],
  ['occured', 'occurred', 'spelling', 'Double r.'],
  ['seperate', 'separate', 'spelling', 'Common misspelling.'],
  ['dout', 'doubt', 'spelling', 'A letter is missing.'],
  ['Teh', 'The', 'spelling', 'Letters swapped.'],
  ['Their is', 'There is', 'grammar', '“Their” means belonging to them.'],
  ['in order to', 'to', 'clarity', 'Shorter says the same.'],
  ['at this point in time', 'now', 'clarity', 'Shorter says the same.'],
  ['घोशणा', 'घोषणा', 'spelling', 'घोषणा is written with ष.'],
  ['अधिकारीयों', 'अधिकारियों', 'spelling', 'The plural is written with ि.'],
  ['प्रशाषन', 'प्रशासन', 'spelling', 'प्रशासन is written with स.'],
  ['कार्यवाई', 'कार्रवाई', 'spelling', 'Common misspelling.'],
  ['आशिर्वाद', 'आशीर्वाद', 'spelling', 'Long ई.'],
]

function review(body: AIReviewRequest): { suggestions: AISuggestion[]; dropped: number; model: string } {
  const out: AISuggestion[] = []
  const blocks = [{ key: 'title', text: body.title }, ...body.paragraphs]
  for (const { key, text } of blocks) {
    const taken: [number, number][] = []
    const add = (start: number, find: string, replace: string, kind: AISuggestion['kind'], reason: string) => {
      const end = start + find.length
      if (taken.some(([a, b]) => start < b && end > a)) return
      taken.push([start, end])
      out.push({ id: `s${out.length + 1}`, key, start, end, find, replace, kind, reason })
    }
    for (const [wrong, right, kind, reason] of MISTAKES) {
      for (let i = text.indexOf(wrong); i >= 0; i = text.indexOf(wrong, i + wrong.length)) add(i, wrong, right, kind, reason)
    }
    for (const m of text.matchAll(/(?<![\p{L}\p{M}])([\p{L}\p{M}]+) \1(?![\p{L}\p{M}])/gu)) add(m.index, m[0], m[1]!, 'grammar', 'The word is written twice.')
    for (const m of text.matchAll(/ {2,}/g)) add(m.index, m[0], ' ', 'style', 'One space is enough.')
  }
  const order = new Map(blocks.map((b, i) => [b.key, i]))
  out.sort((a, b) => order.get(a.key)! - order.get(b.key)! || a.start - b.start)
  return { suggestions: out, dropped: out.length ? 1 : 0, model: 'mock-model' }
}

function rewriteText(r: AIRewriteRequest): AIRewrite {
  const paras = r.text
    .split(/\n\s*\n/)
    .map((p) => p.trim())
    .filter(Boolean)
  const sentences = (p: string) => p.match(/[^.!?।]+[.!?।]?/g)?.map((s) => s.trim()) ?? [p]
  const hindi = /[ऀ-ॿ]/.test(r.text)
  let text = ''
  let options: string[] = []
  switch (r.mode) {
    case 'shorter': {
      const cut = (p: string) => {
        const all = sentences(p)
        if (all.length > 1) return all.slice(0, Math.ceil(all.length / 2)).join(' ')
        const words = p.split(/\s+/)
        return words.length > 6
          ? `${words
              .slice(0, Math.ceil(words.length * 0.6))
              .join(' ')
              .replace(/[,;:]$/, '')}${hindi ? '।' : '.'}`
          : p
      }
      text = paras.map(cut).join('\n\n')
      break
    }
    case 'longer':
      text = paras.map((p) => `${p} ${hindi ? 'इस बारे में और जानकारी आगे दी गई है।' : 'More details on this follow below.'}`).join('\n\n')
      break
    case 'simpler':
      text = paras.map((p) => p.replace(/, /g, '. ').replace(/\bhowever\b/gi, 'but')).join('\n\n')
      break
    case 'formal':
      text = paras.map((p) => p.replace(/\bgot\b/g, 'received').replace(/\bkids\b/g, 'children')).join('\n\n')
      break
    case 'summary':
      text = paras
        .map((p) => sentences(p)[0])
        .slice(0, 3)
        .join(' ')
      break
    case 'headlines': {
      const first = sentences(paras[0] ?? '')[0]?.replace(/[.!?।]$/, '') ?? ''
      const words = first.split(/\s+/)
      options = hindi
        ? [
            first,
            `${words.slice(0, 5).join(' ')}: पूरी खबर`,
            `बड़ी खबर: ${words.slice(0, 6).join(' ')}`,
            `${words.slice(0, 4).join(' ')} पर फैसला`,
            `जानिए: ${words.slice(0, 5).join(' ')}`,
          ]
        : [
            first,
            `${words.slice(0, 5).join(' ')}: what we know`,
            `Breaking: ${words.slice(0, 6).join(' ')}`,
            `${words.slice(0, 4).join(' ')}, explained`,
            `Why ${words.slice(0, 5).join(' ')} matters`,
          ]
      break
    }
  }
  const warnings: Issue[] =
    r.mode === 'longer'
      ? [
          {
            code: 'ai_names',
            severity: 'warning',
            title: 'Check the added sentences',
            detail: 'The pretend service adds a sentence to each paragraph.',
            fix: 'Compare with the original before you accept.',
          },
        ]
      : []
  return { text, options, warnings, model: 'mock-model' }
}

/** The rewrite as newline-delimited JSON, a few words at a time. */
function stream(result: AIRewrite, slow: boolean): Response {
  const shown = result.text || result.options!.join('\n')
  const pieces = shown.match(/\S+\s*/g) ?? []
  const enc = new TextEncoder()
  const body = new ReadableStream<Uint8Array>({
    async start(c) {
      for (let i = 0; i < pieces.length; i += 2) {
        await new Promise((r) => setTimeout(r, slow ? 400 : 60))
        c.enqueue(enc.encode(JSON.stringify({ chunk: pieces.slice(i, i + 2).join('') }) + '\n'))
      }
      c.enqueue(enc.encode(JSON.stringify({ done: result }) + '\n'))
      c.close()
    },
  })
  return new Response(body, { headers: { 'Content-Type': 'application/x-ndjson' } })
}

/** Mock routes of package H. */
export function aiRoutes(ctx: MockContext): MockRoute[] {
  const usage = {
    runs: 0,
    failed: 0,
    inputTokens: 0,
    outputTokens: 0,
    byAction: {} as Record<string, number>,
  }
  const count = (action: string, text: string, failed = false) => {
    usage.runs++
    if (failed) usage.failed++
    usage.byAction[action] = (usage.byAction[action] ?? 0) + 1
    usage.inputTokens += Math.ceil(text.length / 3) + 120
    usage.outputTokens += Math.ceil(text.length / 6)
  }
  const configured = () => {
    const s = ctx.settings()
    if (!s.aiBaseUrl) throw new Refused(409, off.code, off.title, off)
    if (s.aiBaseUrl.includes('offline')) {
      const i = issue(
        'ai_unreachable',
        'The AI service cannot be reached',
        'NewsDesk could not connect to it.',
        'Check the address in Settings and the internet connection.',
      )
      throw new Refused(422, i.code, i.title, i)
    }
    return s
  }
  const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

  return [
    [
      'PUT',
      /^settings\/ai-key$/,
      (_, b: { key?: string }) => {
        if (!b.key?.trim()) throw new Refused(400, 'invalid', 'Enter the key. To remove the stored key, use Remove.')
        if (!ctx.settings().aiBaseUrl) throw new Refused(400, 'invalid', 'Save the AI address first, then the key.')
        ctx.settings().aiKeySet = true
      },
    ],
    ['DELETE', /^settings\/ai-key$/, () => void (ctx.settings().aiKeySet = false)],
    [
      'POST',
      /^ai\/test$/,
      async (_, b: { baseUrl: string; model: string; key?: string }): Promise<AITest> => {
        await wait(b.baseUrl.includes('slow') ? 4000 : 700)
        const models = ['llama3.2:3b', 'mistral-nemo', 'qwen2.5:7b']
        count('test', '')
        if (!b.baseUrl) throw new Refused(400, 'invalid', 'Enter the AI address.')
        if (b.baseUrl.includes('offline'))
          return {
            ok: false,
            model: '',
            reply: '',
            millis: 0,
            models: [],
            issue: issue(
              'ai_unreachable',
              'The AI service cannot be reached',
              `NewsDesk could not connect to ${new URL(b.baseUrl).host}.`,
              'Check the address in Settings and the internet connection. For a service on this computer, such as Ollama, check that it is running.',
            ),
          }
        if (b.baseUrl.includes('badkey'))
          return {
            ok: false,
            model: '',
            reply: '',
            millis: 0,
            models: [],
            issue: issue(
              'ai_bad_key',
              'The AI service did not accept the key',
              'It refused the key, or the key may not use this model.',
              'Check the key in Settings, or make a new one with your AI provider.',
            ),
          }
        if (b.model && !models.includes(b.model))
          return {
            ok: false,
            model: '',
            reply: '',
            millis: 0,
            models,
            issue: issue(
              'ai_model_missing',
              `The model "${b.model}" is not available`,
              'The AI service does not have a model with this name.',
              'Choose another model in Settings.',
            ),
          }
        return { ok: true, model: b.model || models[0]!, reply: 'OK', millis: 640, models, issue: null }
      },
    ],
    ['GET', /^ai\/usage$/, (_, __, q) => ({ since: new Date(Date.now() - Number(q.get('days') ?? 30) * 86_400_000).toISOString(), ...usage })],
    [
      'POST',
      /^ai\/review$/,
      async (_, b: AIReviewRequest) => {
        const s = configured()
        await wait(s.aiBaseUrl.includes('slow') ? 6000 : 1200)
        count('review', b.title + b.paragraphs.map((p) => p.text).join(' '))
        return review(b)
      },
    ],
    [
      'POST',
      /^ai\/rewrite$/,
      (_, b: AIRewriteRequest) => {
        const s = configured()
        count(`rewrite:${b.mode}`, b.text)
        return stream(rewriteText(b), s.aiBaseUrl.includes('slow'))
      },
    ],
  ]
}

export { review as mockReview, rewriteText as mockRewrite }
