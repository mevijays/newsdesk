import { Component, type ReactNode } from 'react'
import { Button, Icon } from '../../ui'

/** Keeps the story screen, its saving and its buttons working if the text area fails to draw. */
export class EditorGuard extends Component<{ children: ReactNode; onRetry: () => void }> {
  override state = { broken: false }
  static getDerivedStateFromError = () => ({ broken: true })

  override render() {
    if (!this.state.broken) return this.props.children
    return (
      <div role="alert" className="rounded-lg border border-line bg-surface p-6">
        <p className="font-semibold">
          <Icon name="exclamation-triangle" className="me-1 text-warn" /> The text area stopped working.
        </p>
        <p className="mt-1 text-soft">Everything NewsDesk had read from it is kept and saved. Open it again to carry on writing.</p>
        <Button
          className="mt-4"
          onClick={() => {
            this.setState({ broken: false })
            this.props.onRetry()
          }}
        >
          Open the text again
        </Button>
      </div>
    )
  }
}
