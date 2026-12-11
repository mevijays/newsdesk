import type { PlainText, RenderStory, StoryStatsOf } from './contract'
import { renderStory as render } from './render'
import { plainText as plain, storyStats as stats } from './text'

export { StoryEditor } from './StoryEditor'
export const renderStory: RenderStory = render
export const plainText: PlainText = plain
export const storyStats: StoryStatsOf = stats
export type * from './contract'
