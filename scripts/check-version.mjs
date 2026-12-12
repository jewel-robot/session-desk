import { readFileSync } from 'node:fs'
import pkg from '../frontend/package.json' with { type: 'json' }
import lock from '../frontend/package-lock.json' with { type: 'json' }

const version = readFileSync(new URL('../VERSION', import.meta.url), 'utf8').trim()
if ([pkg.version, lock.version, lock.packages[''].version].some(value => value !== version)) {
  throw new Error(`frontend/package.json 和 package-lock.json 的版本必须与 VERSION (${version}) 一致`)
}
