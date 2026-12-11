#!/usr/bin/env node
// Release helper: bump the two version sources, regenerate Wails build assets,
// commit, and create the annotated tag that starts the GitHub release workflow.
// Pushing is opt-in; running the script never publishes by itself.

import { execFileSync, spawnSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const CONFIG_PATH = join(ROOT, 'build', 'config.yml')
const ABOUT_PATH = join(ROOT, 'frontend', 'src', 'views', 'settings', 'About.vue')
const VERSION_RE = /^\d+\.\d+\.\d+(?:[-.][0-9A-Za-z.-]+)?$/

const args = process.argv.slice(2)
const flags = new Set(args.filter((arg) => arg.startsWith('-')))
const positional = args.filter((arg) => !arg.startsWith('-'))
const knownFlags = new Set(['--dry-run', '--push', '--skip-assets', '--help', '-h'])

if (flags.has('--help') || flags.has('-h')) usage(0)
for (const flag of flags) {
  if (!knownFlags.has(flag)) fail(`unknown option ${flag}`)
}
if (positional.length !== 1) usage(1)

const dryRun = flags.has('--dry-run')
const push = flags.has('--push')
const skipAssets = flags.has('--skip-assets')
const version = positional[0].replace(/^v/, '')
const tag = `v${version}`

if (!VERSION_RE.test(version)) {
  fail(`"${positional[0]}" is not a version like 0.0.3 or 0.0.3-beta.1`)
}

function usage(code) {
  console.log(`Usage: node scripts/release.mjs <version> [options]

Bumps build/config.yml and the About page, regenerates the Wails build assets,
commits the result, and creates an annotated v<version> tag.

Options:
  --dry-run       show what would change; write/commit/tag nothing
  --push          push the current branch and the new tag to origin
  --skip-assets   do not run wails3 task common:update:build-assets
  -h, --help      show this help

Examples:
  node scripts/release.mjs 0.0.3 --dry-run
  node scripts/release.mjs 0.0.3
  node scripts/release.mjs 0.0.3 --push
`)
  process.exit(code)
}

function fail(message) {
  console.error(`\nrelease: ${message}`)
  process.exit(1)
}

function run(command, commandArgs, { capture = false } = {}) {
  const result = spawnSync(command, commandArgs, {
    cwd: ROOT,
    encoding: 'utf8',
    stdio: capture ? 'pipe' : 'inherit',
  })
  if (result.error) {
    fail(`could not start ${command}: ${result.error.message}`)
  }
  if (result.status !== 0) {
    const detail = capture ? `\n${(result.stderr || '').trim()}` : ''
    fail(`${command} ${commandArgs.join(' ')} failed${detail}`)
  }
  return capture ? (result.stdout || '').trim() : ''
}

const repoRoot = run('git', ['rev-parse', '--show-toplevel'], { capture: true })
if (resolve(repoRoot) !== ROOT) {
  fail(`run this from the repository root (${ROOT}), not ${repoRoot}`)
}

const dirty = run('git', ['status', '--porcelain'], { capture: true })
if (dirty) {
  fail(`the working tree is not clean:\n${dirty}`)
}

const existingTag = spawnSync('git', ['rev-parse', '--verify', '--quiet', `refs/tags/${tag}`], {
  cwd: ROOT,
  stdio: 'ignore',
})
if (existingTag.status === 0) {
  fail(`tag ${tag} already exists`)
}

const branch = run('git', ['rev-parse', '--abbrev-ref', 'HEAD'], { capture: true })
if (branch !== 'main' && branch !== 'master') {
  console.warn(`release: warning: releasing from branch "${branch}", not main`)
}

const configBefore = readFileSync(CONFIG_PATH, 'utf8')
const aboutBefore = readFileSync(ABOUT_PATH, 'utf8')
const oldConfigVersion = configVersion(configBefore)
const oldAboutVersion = aboutVersion(aboutBefore)
const configAfter = bumpConfig(configBefore, version)
const aboutAfter = bumpAbout(aboutBefore, version)

if (oldConfigVersion === version && oldAboutVersion === version) {
  fail(`version is already ${version}; pass a new version`)
}

console.log(`release: ${tag}`)
console.log(`  build/config.yml: ${oldConfigVersion ?? '?'} -> ${version}`)
console.log(`  About.vue:        ${oldAboutVersion ?? '?'} -> ${version}`)
if (skipAssets) {
  console.log('  assets:           skipped (--skip-assets)')
} else {
  console.log('  assets:           wails3 task common:update:build-assets')
}
console.log(`  commit:           release ${tag}`)
console.log(`  tag:              ${tag}`)
console.log(`  push:             ${push ? 'current branch + tag' : 'not requested (--push to publish)'}`)

if (dryRun) {
  console.log('\nrelease: dry run; nothing was written')
  process.exit(0)
}

writeFileSync(CONFIG_PATH, configAfter)
writeFileSync(ABOUT_PATH, aboutAfter)

if (!skipAssets) {
  run('wails3', ['task', 'common:update:build-assets'])
}

run('git', ['diff', '--check'])
const changed = run('git', ['status', '--porcelain'], { capture: true })
if (!changed) {
  fail('no files changed; refusing to create an empty release commit')
}
run('git', ['diff', '--stat'])
run('git', ['add', '-A'])
run('git', ['commit', '-m', `release ${tag}`])
run('git', ['tag', '-a', tag, '-m', `Release ${tag}`])

if (push) {
  run('git', ['push', 'origin', 'HEAD'])
  run('git', ['push', 'origin', tag])
  console.log(`\nrelease: pushed ${tag}; the GitHub release workflow should start shortly`)
} else {
  console.log(`\nrelease: committed and tagged ${tag}`)
  console.log(`release: publish with: git push origin HEAD && git push origin ${tag}`)
}

function configVersion(text) {
  return findInfoVersion(text)?.value ?? null
}

function aboutVersion(text) {
  return text.match(/const version = '([^']*)'/)?.[1] ?? null
}

function findInfoVersion(text) {
  const lines = text.split('\n')
  let inInfo = false
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    if (!inInfo) {
      if (/^info:\s*$/.test(line)) inInfo = true
      continue
    }
    if (/^[^\s#]/.test(line)) break
    const match = line.match(/^(\s*)version:\s*["']([^"']*)["'](.*)$/)
    if (match) return { index, indent: match[1], value: match[2], tail: match[3] }
  }
  return null
}

function bumpConfig(text, nextVersion) {
  const found = findInfoVersion(text)
  if (!found) fail('could not find info.version in build/config.yml')
  const lines = text.split('\n')
  lines[found.index] = `${found.indent}version: "${nextVersion}"${found.tail}`
  return lines.join('\n')
}

function bumpAbout(text, nextVersion) {
  if (!/const version = '[^']*'/.test(text)) {
    fail('could not find the hard-coded version in About.vue')
  }
  return text.replace(/const version = '[^']*'/, `const version = '${nextVersion}'`)
}
