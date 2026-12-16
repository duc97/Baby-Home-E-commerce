// Fails on a breaking change to the gateway's GraphQL schema versus a git revision (default
// HEAD; SCHEMA_BASE=origin/main in CI): a released mobile app keeps running the old schema for
// months, so removing or retyping a field must be a deliberate @deprecated-then-remove.
// A deliberate break passes only when the same change adds an entry to docs/api-changelog.html
// naming at least one of the broken types or fields, so the decision stays in git history.
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { basename, join } from 'node:path'

const root = execFileSync('git', ['rev-parse', '--show-toplevel'], {
  encoding: 'utf8',
}).trim()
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
  const diff = spawnSync(
    'pnpm',
    ['exec', 'graphql-inspector', 'diff', `${old}/*.graphqls`, `${root}/${dir}/*.graphqls`],
    { encoding: 'utf8' },
  )
  const out = diff.stdout + diff.stderr
  process.stdout.write(out)
  if (diff.status !== 0) {
    const broken = out.split('\n').filter((l) => l.includes('✖'))
    if (broken.length === 0) throw new Error('graphql-inspector failed without listing a breaking change')
    // Type.field on most lines; a removed type has only its bare name.
    const names = new Set(
      broken.flatMap((l) => l.match(/\b[A-Z]\w*\.\w+\b/g) ?? l.match(/\b[A-Z]\w+\b/g)?.slice(1) ?? []),
    )
    // What this commit stages; in CI (SCHEMA_BASE set), everything since the base.
    const added = git(
      'diff',
      '-U0',
      ...(base === 'HEAD' ? ['--cached'] : [base]),
      '--',
      'docs/api-changelog.html',
    )
      .split('\n')
      .filter((l) => l.startsWith('+') && !l.startsWith('+++'))
      .join('\n')
    const named = [...names].filter((n) => added.includes(n))
    if (named.length === 0) {
      console.error(
        `\nBreaking schema change. If deliberate, add an entry to docs/api-changelog.html in the same change\n` +
          `naming what broke (e.g. ${[...names].slice(0, 3).join(', ')}), why, and what clients must do.`,
      )
      process.exitCode = 1
    } else {
      console.log(`\nbreaking change accepted: docs/api-changelog.html names ${named.slice(0, 3).join(', ')}`)
    }
  }
} finally {
  rmSync(old, { recursive: true, force: true })
}
