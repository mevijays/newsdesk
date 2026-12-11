import { createContext, use } from 'react'

/** Focus mode hides the navigation and top bar, so only the story is left. */
export const FocusContext = createContext<{ focus: boolean; setFocus: (on: boolean) => void }>({ focus: false, setFocus: () => {} })
export const useFocusMode = () => use(FocusContext)
