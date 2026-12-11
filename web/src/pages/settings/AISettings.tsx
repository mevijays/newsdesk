import { useEffect, useId, useState, type FormEvent } from 'react'
import { aiApi } from '../../ai/api'
import { api, errorText } from '../../api/client'
import type { AITest, AIUsage } from '../../api/types'
import { useApp } from '../../state/app'
import { Button, Card, Field, Icon, Input, IssueCard, useToast } from '../../ui'

const actionNames: Record<string, string> = {
  test: 'connection tests',
  review: 'spelling and grammar checks',
  'rewrite:shorter': 'made shorter',
  'rewrite:longer': 'made longer',
  'rewrite:simpler': 'made simpler',
  'rewrite:formal': 'made formal',
  'rewrite:headlines': 'headline ideas',
  'rewrite:summary': 'summaries',
}

/** The address must be https, except on this computer or a private network, as the service checks too. */
export function addressProblem(raw: string): string {
  const v = raw.trim()
  if (!v) return ''
  let u: URL
  try {
    u = new URL(v)
  } catch {
    return 'Enter the full address, such as https://api.example.com/v1.'
  }
  if (u.protocol !== 'https:' && u.protocol !== 'http:') return 'The address must start with https:// or http://.'
  if (u.username || u.password) return 'The address must not contain a user name or password.'
  if (u.search || u.hash || /[?#]/.test(v)) return 'The address must not contain ? or #.'
  const host = u.hostname.replace(/^\[|\]$/g, '').toLowerCase()
  const local =
    /^(localhost|127\.\d+\.\d+\.\d+|::1|10\.\d+\.\d+\.\d+|192\.168\.\d+\.\d+|172\.(1[6-9]|2\d|3[01])\.\d+\.\d+|f[cd][0-9a-f]{2}:.*)$/.test(host) ||
    /\.(localhost|local|internal|home\.arpa)\.?$/.test(host)
  if (u.protocol === 'http:' && !local) return 'Use https://. Plain http is only allowed for this computer and private network addresses.'
  return ''
}

const seconds = (ms: number) => (ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} seconds`)

export function AISettings() {
  const { settings, changeSettings } = useApp()
  const toast = useToast()
  const ids = useId()
  const [address, setAddress] = useState(settings.aiBaseUrl)
  const [model, setModel] = useState(settings.aiModel)
  const [key, setKey] = useState('')
  const [keySet, setKeySet] = useState(settings.aiKeySet)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [test, setTest] = useState<AITest | null>(null)
  const [models, setModels] = useState<string[]>([])
  const [usage, setUsage] = useState<AIUsage | null>(null)
  const [shown, setShown] = useState(false)

  useEffect(() => {
    const ctl = new AbortController()
    aiApi.usage(30, ctl.signal).then(setUsage, () => setUsage(null))
    return () => ctl.abort()
  }, [test, settings.aiBaseUrl])

  const problem = shown ? addressProblem(address) : ''
  const changed = address.trim().replace(/\/+$/, '') !== settings.aiBaseUrl || model.trim() !== settings.aiModel || key.trim() !== ''

  const save = async (e?: FormEvent) => {
    e?.preventDefault()
    setShown(true)
    if (addressProblem(address)) return
    setSaving(true)
    try {
      const patch = { aiBaseUrl: address.trim(), aiModel: model.trim() }
      const saved = await api.updateSettings(patch) // first on its own, so that a refused address stops the key
      await changeSettings({ aiBaseUrl: saved.aiBaseUrl, aiModel: saved.aiModel })
      setAddress(saved.aiBaseUrl)
      if (key.trim() && saved.aiBaseUrl) {
        await aiApi.setKey(key.trim())
        setKey('')
        setKeySet(true)
      }
      toast({
        title: saved.aiBaseUrl ? 'AI settings saved' : 'AI is turned off',
        detail: saved.aiBaseUrl ? undefined : 'AI buttons are hidden until an address is saved.',
      })
    } catch (err) {
      toast({
        tone: 'danger',
        title: 'The AI settings were not saved',
        detail: errorText(err),
      })
    } finally {
      setSaving(false)
    }
  }

  const removeKey = async () => {
    try {
      await aiApi.removeKey()
      setKeySet(false)
      toast({ title: 'The key is removed from this computer' })
    } catch (err) {
      toast({
        tone: 'danger',
        title: 'The key was not removed',
        detail: errorText(err),
      })
    }
  }

  const runTest = async () => {
    setShown(true)
    if (!address.trim() || addressProblem(address)) return
    setTesting(true)
    setTest(null)
    try {
      const t = await aiApi.test({
        baseUrl: address.trim(),
        model: model.trim(),
        key: key.trim() || undefined,
      })
      setTest(t)
      if (t.models?.length) setModels(t.models)
      if (t.ok && !model.trim()) setModel(t.model)
    } catch (err) {
      setTest({
        ok: false,
        model: '',
        reply: '',
        millis: 0,
        models: [],
        issue: { code: 'internal', severity: 'error', title: 'The test did not run', detail: errorText(err), fix: '' },
      })
    } finally {
      setTesting(false)
    }
  }

  return (
    <Card title="AI helper">
      <div className="mb-5 space-y-2 text-soft">
        <p>
          AI can check spelling and grammar and suggest rewrites and headlines. It is optional. Use any service that offers an OpenAI-compatible address, from a
          provider you pay or a model on your own computer.
        </p>
        <p>
          <Icon name="lock" /> Story text is sent to this address only when you press an AI button in a story. Nothing is changed without you accepting it.
        </p>
      </div>
      <form onSubmit={save} className="space-y-5" noValidate>
        <Field
          label="Address"
          hint="Usually ends in /v1. For Ollama on this computer: http://localhost:11434/v1. Leave empty to turn AI off."
          error={problem || undefined}
        >
          <Input
            type="url"
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            placeholder="https://api.example.com/v1"
            value={address}
            onChange={(e) => setAddress(e.target.value)}
            onBlur={() => setShown(true)}
          />
        </Field>
        <Field
          label="Model"
          hint={
            models.length
              ? 'Pick one the service offers, or type a name.'
              : 'The name the service gives the model, such as llama3.2. Test connection lists them when the service offers a list.'
          }
        >
          <Input
            list={`${ids}-models`}
            autoComplete="off"
            spellCheck={false}
            value={model}
            onChange={(e) => setModel(e.target.value)}
            placeholder="Model name"
          />
        </Field>
        <datalist id={`${ids}-models`}>
          {models.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
        <Field
          label="Key"
          hint={
            <>
              {keySet ? 'A key is stored on this computer. It is never shown again. Type a new one to replace it.' : 'No key is stored.'} Local models such as
              Ollama need no key. The key is only sent to the address it was saved with.
            </>
          }
        >
          <Input
            type="password"
            autoComplete="off"
            spellCheck={false}
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={keySet ? '••••••••  (stored)' : 'Paste the key from your AI provider'}
          />
        </Field>
        <div className="flex flex-wrap gap-3">
          <Button type="submit" variant="primary" busy={saving} disabled={!changed && !saving}>
            Save
          </Button>
          <Button icon="plug" busy={testing} onClick={runTest} disabled={!address.trim()}>
            Test connection
          </Button>
          {keySet && (
            <Button variant="ghost" icon="trash" onClick={removeKey}>
              Remove key
            </Button>
          )}
        </div>
      </form>

      <div aria-live="polite" className="mt-5">
        {testing && <p className="text-soft">Asking the AI service for a short answer…</p>}
        {test?.ok && (
          <p className="rounded-md bg-ok-wash p-3">
            <Icon name="check-circle" className="text-ok" /> <strong>It works.</strong> The model {test.model} answered “<span dir="auto">{test.reply}</span>”
            in {seconds(test.millis)}.{changed && ' Press Save to keep these settings.'}
          </p>
        )}
        {test && !test.ok && test.issue && <IssueCard issue={test.issue} />}
      </div>

      {usage && (
        <div className="mt-6 border-t border-line pt-5">
          <h3 className="font-semibold">Use in the last 30 days</h3>
          {usage.runs === 0 ? (
            <p className="text-soft">Not used yet.</p>
          ) : (
            <>
              <p className="text-soft">
                {usage.runs.toLocaleString()} {usage.runs === 1 ? 'request' : 'requests'}
                {usage.failed > 0 && `, ${usage.failed.toLocaleString()} of them failed`}.{' '}
                {usage.inputTokens + usage.outputTokens > 0 &&
                  `${usage.inputTokens.toLocaleString()} tokens sent and ${usage.outputTokens.toLocaleString()} received, as the service counted them.`}
              </p>
              <ul className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-sm text-soft">
                {Object.entries(usage.byAction ?? {}).map(([action, n]) => (
                  <li key={action}>
                    {n.toLocaleString()} {actionNames[action] ?? action}
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
    </Card>
  )
}
