import { useApp } from '../../state/app'
import { Button, Card, RadioGroup, Switch, type Choice } from '../../ui'
import type { Settings } from '../../api/types'
import { AISettings } from './AISettings'
import { UpdateSettings } from './UpdateSettings'

const themes: Choice<Settings['theme']>[] = [
  { value: 'system', label: 'Same as this computer' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

const missed: Choice<Settings['missedSchedule']>[] = [
  { value: 'ask', label: 'Ask me first', hint: 'The story waits until you decide.' },
  { value: 'publish', label: 'Publish it as soon as I am online', hint: 'The story goes out late, without asking.' },
]

export function AppSettings() {
  const { settings, changeSettings, askToQuit, version } = useApp()
  return (
    <>
      <Card title="Appearance">
        <RadioGroup inline legend="Theme" options={themes} value={settings.theme} onChange={(theme) => changeSettings({ theme })} />
      </Card>
      <Card title="Publishing">
        <RadioGroup
          legend="When a story’s publishing time passes while you are offline"
          options={missed}
          value={settings.missedSchedule}
          onChange={(missedSchedule) => changeSettings({ missedSchedule })}
        />
      </Card>
      <AISettings />
      <Card title="This computer">
        <div className="space-y-6">
          <Switch
            label="Check wordpress.org for updates"
            hint="Finds newer versions of your site’s plugins and themes. To do this, NewsDesk sends their names from this computer to wordpress.org."
            checked={settings.checkWordPressOrg}
            onChange={(checkWordPressOrg) => changeSettings({ checkWordPressOrg })}
          />
          <Switch
            label="Start NewsDesk when I log in"
            hint="NewsDesk runs in the background from the moment you log in to this computer."
            checked={settings.startAtLogin}
            onChange={(startAtLogin) => changeSettings({ startAtLogin })}
          />
          <UpdateSettings />
        </div>
        <div className="mt-6 flex flex-wrap items-center justify-between gap-4 border-t border-line pt-5">
          <p className="text-sm text-faint">NewsDesk version {version}</p>
          <Button icon="power-off" onClick={askToQuit}>
            Quit NewsDesk
          </Button>
        </div>
      </Card>
    </>
  )
}
