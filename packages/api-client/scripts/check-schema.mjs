// Fails on a breaking change to the gateway's GraphQL schema versus a git revision (default
// HEAD; SCHEMA_BASE=origin/main in CI): a released mobile app keeps running the old schema for
// months, so removing or retyping a field must be a deliberate @deprecated-then-remove.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, join } from 'node:path'

const root = execFileSync('git', ['rev-parse', '--show-toplevel'], { encoding: 'utf8' }).trim()
const git = (...args) => execFileSync('git', ['-C', root, ...args], { encoding: 'utf8' }).trim()
const dir = 'backend/services/gateway/graph/schema'
const base = process.env.SCHEMA_BASE ?? 'HEAD'

const files = git('ls-tree', '--name-only', base, `${dir}/`).split('\n').filter(Boolean)
if (files.length === 0) {
  console.log(`no schema at ${base}: nothing to compare`)
  process.exit(0)
}

const old = mkdtempSync(join(tmpdir(), 'schema-base-'))
try {
  for (const f of files) {
    writeFileSync(join(old, basename(f)), execFileSync('git', ['-C', root, 'show', `${base}:${f}`]))
  }
  execFileSync(
    'pnpm',
    ['exec', 'graphql-inspector', 'diff', `${old}/*.graphqls`, `${root}/${dir}/*.graphqls`],
    { stdio: 'inherit' },
  )
} finally {
  rmSync(old, { recursive: true, force: true })
}
