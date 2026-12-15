import { BOTH, runTag, sitesReady } from './env.ts'
import { deleteTagged, itemsTagged, seededCounts } from './wp.ts'

export const SEEDED = { posts: 169, images: 10 }

/** Deletes everything this run created on both sites and checks the seeded content is all that is left. */
export default async function globalTeardown() {
  if (!sitesReady()) return
  if (process.env.E2E_KEEP) {
    console.log(`e2e: E2E_KEEP is set; items tagged ${runTag()} stay on the sites. Remove them with npm run e2e:clean`)
    return
  }
  const tag = runTag()
  const problems: string[] = []
  for (const site of BOTH) {
    // Every story this run made has a unique title, so two posts with one title mean a duplicate.
    const posts = (await itemsTagged(site, tag, 'post')).filter((p) => p.post_status !== 'trash')
    const seen = new Map<string, number>()
    for (const p of posts) seen.set(p.post_title, (seen.get(p.post_title) ?? 0) + 1)
    const dupes = [...seen].filter(([, n]) => n > 1)
    console.log(`e2e: WordPress ${site.version}: ${posts.length} posts from this run, ${dupes.length} duplicated`)
    for (const [title, n] of dupes) problems.push(`${site.version}: "${title}" is on the site ${n} times`)
    const removed = await deleteTagged(site, tag)
    const left = await itemsTagged(site, tag)
    const c = await seededCounts(site)
    console.log(`e2e: WordPress ${site.version}: removed ${removed} items tagged ${tag}; now ${c.posts} posts, ${c.images} images`)
    if (left.length) problems.push(`${site.version}: ${left.length} items tagged ${tag} are still there`)
    // Other test suites may be running on the same sites, so a higher count is a warning only.
    if (c.posts !== SEEDED.posts || c.images !== SEEDED.images) {
      console.log(`e2e: WARNING WordPress ${site.version} has ${c.posts} posts and ${c.images} images, expected ${SEEDED.posts} and ${SEEDED.images}`)
      if (c.posts < SEEDED.posts || c.images < SEEDED.images) problems.push(`${site.version}: seeded content is missing`)
    }
  }
  if (problems.length) throw new Error(`cleanup failed: ${problems.join('; ')}`)
}
