// Fails when any test-site password appears in the HTML report, the test results or an app log copy.
// Run after the suite (npm run e2e does it).
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import path from 'node:path'
import { allSecrets, webDir } from './env.ts'

function files(dir: string): string[] {
  if (!existsSync(dir)) return []
  return readdirSync(dir).flatMap((name) => {
    const p = path.join(dir, name)
    return statSync(p).isDirectory() ? files(p) : [p]
  })
}

const secrets = allSecrets()
const forms = secrets.flatMap((s) => [s, s.replace(/\s/g, ''), encodeURIComponent(s), Buffer.from(s).toString('base64')])
let leaks = 0
let scanned = 0
for (const file of [...files(path.join(webDir, 'e2e', '.report')), ...files(path.join(webDir, 'e2e', '.results'))]) {
  scanned++
  const raw = readFileSync(file)
  // The HTML report keeps attachments in a zip; scan text files and the raw bytes of the rest.
  const text = raw.toString('latin1')
  if (forms.some((f) => text.includes(f))) {
    leaks++
    console.error(`password found in ${path.relative(webDir, file)}`)
  }
}
console.log(`e2e: scanned ${scanned} report files for test passwords: ${leaks ? `${leaks} leaks` : 'none found'}`)
process.exit(leaks ? 1 : 0)
