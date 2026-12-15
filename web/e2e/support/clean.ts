// npm run e2e:clean: removes what earlier runs left behind (anything whose name starts with e2e-).
import { BOTH } from './env.ts'
import { deleteTagged, seededCounts } from './wp.ts'

for (const site of BOTH) {
  const n = await deleteTagged(site, 'e2e-')
  const c = await seededCounts(site)
  console.log(`WordPress ${site.version}: removed ${n} leftover items; now ${c.posts} posts, ${c.images} images`)
}
