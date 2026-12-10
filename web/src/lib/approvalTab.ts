import { isWebUrl } from './text'

export interface ApprovalTab {
  /** False when the browser refused to open a tab. */
  opened: boolean
  go: (url: string) => void
  close: () => void
}

/**
 * Opens an empty tab at once, inside the click, because pop-up blockers refuse tabs opened
 * after a network call. The approval address is filled in when the service returns it.
 */
export function openApprovalTab(): ApprovalTab {
  const tab = window.open('about:blank', '_blank')
  if (!tab) return { opened: false, go: () => {}, close: () => {} }
  tab.opener = null // the site must not be able to steer this page
  return {
    opened: true,
    go: (url) => {
      if (isWebUrl(url)) tab.location.href = url
      else tab.close()
    },
    close: () => tab.close(),
  }
}
