import { Component, type ReactNode } from 'react'
import { Button } from '../ui'
import { FullScreen } from './FullScreen'

/** Shows a way back instead of a blank page when a screen fails to draw. */
export class CrashScreen extends Component<{ children: ReactNode }> {
  override state = { crashed: false }
  static getDerivedStateFromError = () => ({ crashed: true })

  override render() {
    if (!this.state.crashed) return this.props.children
    return (
      <FullScreen
        icon="exclamation-triangle"
        title="This page stopped working"
        action={<Button onClick={() => location.assign('/')}>Go to profiles</Button>}
      >
        <p>NewsDesk itself is still running. Go back to your profiles and try again.</p>
      </FullScreen>
    )
  }
}
