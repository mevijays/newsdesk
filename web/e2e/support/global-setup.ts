import { existsSync, statSync } from 'node:fs'
import path from 'node:path'
import { appBinary, BOTH, runTag, sitesReady, webDir } from './env.ts'
import { seededCounts } from './wp.ts'

/** Checks the build and both sites before anything runs, so a missing piece fails once, clearly. */
export default async function globalSetup() {
  if (!sitesReady()) {
    console.log('e2e: test sites are not set up (test/e2e/.state/sites.json missing); every test will be skipped')
    return
  }
  if (!existsSync(appBinary)) throw new Error(`${appBinary} is missing. Run: make e2e-build`)
  const built = statSync(appBinary).mtimeMs
  const dist = path.join(webDir, 'dist', 'index.html')
  if (existsSync(dist) && statSync(dist).mtimeMs > built + 60_000) {
    console.log('e2e: web/dist is newer than the test build; run make e2e-build to test the latest pages')
  }
  for (const site of BOTH) {
    const c = await seededCounts(site).catch((e: Error) => {
      throw new Error(`WordPress ${site.version} at ${site.url} is not reachable through wp-cli: ${e.message}`)
    })
    console.log(`e2e: WordPress ${site.version}: ${c.posts} posts, ${c.images} images before the run`)
  }
  console.log(`e2e: run tag ${runTag()}`)
}
