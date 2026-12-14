import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { test } from 'node:test'

const root = fileURLToPath(new URL('../../', import.meta.url))
function put(path, data, mode = 0o644) {
  mkdirSync(dirname(path), { recursive: true })
  writeFileSync(path, data, { mode })
}

function fixture(t) {
  const box = mkdtempSync(join(tmpdir(), 'forge-test-'))
  t.after(() => rmSync(box, { recursive: true, force: true }))
  const tool = join(box, 'dotfiles')
  const repo = join(box, 'repo')
  const mock = join(box, 'mocks')
  const auth = join(box, 'auth')
  const fakeHome = join(box, 'normal home')
  mkdirSync(auth, { recursive: true })
  put(join(fakeHome, '.codex', 'AGENTS.md'), 'PRIVATE_GLOBAL_INSTRUCTIONS')
  put(join(fakeHome, '.codex', 'history.jsonl'), 'PRIVATE_HISTORY')
  const env = {
    PATH: `${mock}:${process.env.PATH}`, HOME: fakeHome, TMPDIR: box,
    FORGE_CODEX_HOME: auth, FORGE_TEST_PRIVATE: 'PRIVATE_UNRELATED_ENV',
  }
  for (const name of [
    'bin/llm/forge', 'bin/llm/forge.mjs', 'bin/llm/forge-context.mjs', 'bin/llm/forge-codex.mjs',
    'bin/lib/git_location_env.sh', '_claude/workflows/forge.js',
  ]) {
    const dest = join(tool, name)
    mkdirSync(dirname(dest), { recursive: true })
    copyFileSync(join(root, name), dest)
  }
  put(join(tool, 'src/runtimeout/runtimeout'), '#!/usr/bin/env bash\n[ "$1" = 1200 ] || exit 3\nshift\nexec "$@"\n', 0o755)
  mkdirSync(mock, { recursive: true })
  put(join(mock, 'codex'), readFileSync(new URL('fake-codex.mjs', import.meta.url)), 0o755)
  put(join(mock, 'settings.json'), '{}')

  put(join(repo, 'src/sample.go'), 'package sample\nfunc add(a,b int) int { return a+b }\n')
  put(join(repo, 'src/independent.md'), 'The example returns the sum.\n')
  put(join(repo, 'src/.env.local'), 'PRIVATE_ENV_FILE')
  put(join(repo, 'src/credentials.json'), 'PRIVATE_CREDENTIALS_FILE')
  put(join(repo, 'src/binary.txt'), Buffer.from([0, 0xff]))
  put(join(box, 'outside.txt'), 'PRIVATE_OUTSIDE_WORKTREE')
  symlinkSync(join(box, 'outside.txt'), join(repo, 'src/outside.txt'))
  const git = (...args) => {
    const child = spawnSync('git', args, { cwd: repo, env, encoding: 'utf8' })
    assert.equal(child.status, 0, child.stderr)
  }
  git('init', '-q')
  git('add', 'src')
  git('-c', 'user.name=test', '-c', 'user.email=test@example.invalid', 'commit', '-qm', 'PRIVATE_COMMIT_MESSAGE')
  put(join(repo, 'src/untracked.txt'), 'PRIVATE_UNTRACKED_FILE')
  const path = join(box, 'forge-link')
  symlinkSync(join(tool, 'bin/llm/forge'), path)
  const defaultArgs = ['--path', 'src', '--language', 'go', '--jobs', '1']
  return {
    box, repo, auth, git, tool,
    run: (args = [], selected = defaultArgs, extraEnv = {}) => spawnSync(path, [...selected, ...args], {
      cwd: repo, env: { ...env, ...extraEnv }, encoding: 'utf8',
    }),
    record: () => {
      const log = join(mock, 'requests.jsonl')
      return existsSync(log) ? readFileSync(log, 'utf8').trim().split('\n').map(line => JSON.parse(line)) : []
    },
    behavior: settings => put(join(mock, 'settings.json'), JSON.stringify(settings)),
  }
}

function assertIsolatedRequests(requests, model, effort) {
  for (const { options, prompt, cleanCwd, ignoredEnv, homeHasInstructions, isolatedAuth, schema } of requests) {
    for (const flag of ['--no-daemon', '--ignore-user-config', '--ignore-rules', '--strict-config', '--ephemeral', '--json', '--output-schema']) {
      assert.ok(options.includes(flag), flag)
    }
    for (const feature of ['shell_tool', 'unified_exec', 'hooks', 'apps', 'plugins', 'multi_agent', 'memories']) {
      assert.ok(options.some((str, index) => str === '--disable' && options[index + 1] === feature), feature)
    }
    for (const config of ['web_search="disabled"', 'mcp_servers={}', 'project_doc_max_bytes=0', 'history.persistence="none"']) {
      assert.ok(options.some((str, index) => str === '-c' && options[index + 1] === config), config)
    }
    assert.equal(options[options.indexOf('--ask-for-approval') + 1], 'never')
    assert.equal(options[options.indexOf('--sandbox') + 1], 'read-only')
    assert.deepEqual(options.flatMap((arg, i) => arg === '--model' ? [options[i + 1]] : []), model ? [model] : [])
    assert.deepEqual(options.filter(arg => arg.startsWith('model_reasoning_effort=')),
      effort ? [`model_reasoning_effort=${JSON.stringify(effort)}`] : [])
    assert.equal(options.at(-1), '-')
    assert.ok(cleanCwd && ignoredEnv && isolatedAuth)
    assert.equal(homeHasInstructions, false)
    assert.match(prompt, /func add/)
    assert.match(prompt, /defensive code/)
    assert.doesNotMatch(prompt, /PRIVATE_|credentials\.json|\.env\.local|untracked\.txt/)
    assert.deepEqual(schema.required, Object.keys(schema.properties))
  }
}

const roleOf = request => request.prompt.match(/^FORGE ROLE: (.+)$/m)?.[1]

test('通常の実行で未指定なら Forge の Standard と隔離された Codex の既定値を使う', t => {
  const f = fixture(t)
  const result = f.run()
  assert.equal(result.status, 0, result.stderr)
  const output = JSON.parse(result.stdout)
  assert.equal(output.mode, 'Standard')
  assert.equal(output.kind, 'review')
  assert.equal(output.cli.caller, 'codex')
  assert.equal(output.cli.model, null)
  assert.equal(output.cli.effort, null)
  const requests = f.record()
  assert.ok(requests.length > 0)
  assertIsolatedRequests(requests)
})

test('通常の実行で Maximum、モデル、effort を指定でき、設定したロスターがクロスレビューして統合する', t => {
  const f = fixture(t)
  const r = f.run(['--mode', 'Maximum', '--model', 'fixture-review', '--effort', 'high'], undefined,
    { GIT_DIR: '/not-this-repository', GIT_WORK_TREE: '/not-this-worktree' })
  assert.equal(r.status, 0, r.stderr)
  const output = JSON.parse(r.stdout)
  assert.equal(output.mode, 'Maximum')
  assert.equal(output.kind, 'review')
  assert.equal(output.cli.caller, 'codex')
  assert.equal(output.cli.model, 'fixture-review')
  assert.equal(output.cli.effort, 'high')
  assert.equal(output.reviewed.length, 6)
  assert.deepEqual(output.agents, ['go-architecture-designer', 'architecture-reviewer', 'security-auditor', 'test-coverage-advisor', 'Explore', 'dependency-analyzer'])
  assert.equal(output.integrated.high.length, 0)
  const requests = f.record()
  assert.equal(requests.length, 13)
  assert.deepEqual(requests.slice(0, 4).map(r => r.phase), ['findings', 'cross', 'findings', 'cross'])
  assert.deepEqual(requests.slice(0, -1).map(roleOf), output.reviewed.flatMap(r => [r.agent, r.reviewer]))
  assert.equal(roleOf(requests[0]), 'go-architecture-designer')
  assert.equal(roleOf(requests[1]), 'security-auditor')
  assert.match(requests[1].prompt, /go-architecture-designer のコードレビュー結果/)
  assert.equal(requests.at(-1).phase, 'integrate')
  assert.equal(roleOf(requests.at(-1)), 'integrator (cross-domain synthesis)')
  assert.equal(output.cli.files, 2)
  assert.equal(output.cli.excluded, 4)
  assertIsolatedRequests(requests, 'fixture-review', 'high')
})

test('investigate + Minimum は一次調査だけを返す。調査テーマと実コードの範囲は別', t => {
  const f = fixture(t)
  const result = f.run(['--kind', 'investigate', '--mode', 'Minimum', '--task', '加算APIの境界を調べる'])
  assert.equal(result.status, 0, result.stderr)
  const output = JSON.parse(result.stdout)
  assert.equal(output.kind, 'investigate')
  assert.equal(output.integrated, null)
  assert.equal(output.raw.length, 3)
  assert.ok(f.record().every(r => r.phase === 'findings' && r.prompt.includes('加算APIの境界を調べる')))
})

test('Ultra は全員の新規発見がなくなれば上限より手前で収束する', t => {
  const f = fixture(t)
  const result = f.run(['--mode', 'Ultra', '--max-rounds', '4', '--task', '加算APIの境界を調べる'])
  assert.equal(result.status, 0, result.stderr)
  const output = JSON.parse(result.stdout)
  assert.equal(output.kind, 'ultra')
  assert.equal(output.mode, 'Ultra')
  assert.equal(output.roundsRun, 2)
  assert.equal(output.rounds[0].length, 6)
  assert.equal(f.record().length, 13)
  assert.equal(f.record().at(-1).phase, 'ultra-integrate')
})

test('Ultra と通常の kind の混在や Dot の単独ラウンドは起動前に拒否する', t => {
  const f = fixture(t)
  for (const kind of ['investigate', 'review']) {
    const result = f.run(['--mode', 'Ultra', '--kind', kind, '--task', '加算APIの境界を調べる'])
    assert.equal(result.status, 2, result.stderr)
    assert.match(result.stderr, /--kind ultra.*--task/)
  }
  const dot = f.run(['--caller', 'dot', '--max-rounds', '1'])
  assert.equal(dot.status, 2, dot.stderr)
  assert.match(dot.stderr, /--max-rounds は 2〜5/)
  assert.deepEqual(f.record(), [])
})

test('Dot の既定は実際に Ultra 周回と統合を実行し、全呼び出しが Astra / max', t => {
  const f = fixture(t)
  const result = f.run(['--caller', 'dot', '--task', '加算APIの境界を調べる'])
  assert.equal(result.status, 0, result.stderr)
  const output = JSON.parse(result.stdout)
  assert.equal(output.kind, 'ultra')
  assert.equal(output.mode, 'Ultra')
  assert.equal(output.roundsRun, 2)
  assert.deepEqual(output.rounds.map(round => round.length), [6, 6])
  assert.equal(output.cli.caller, 'dot')
  assert.equal(output.cli.model, 'gpt-6.3-astra')
  assert.equal(output.cli.effort, 'max')
  const requests = f.record()
  assert.deepEqual(requests.map(r => r.phase), [...Array(12).fill('ultra-round'), 'ultra-integrate'])
  assert.deepEqual(requests.slice(0, 6).map(roleOf), requests.slice(6, 12).map(roleOf))
  assert.equal(new Set(requests.slice(0, 6).map(roleOf)).size, 6)
  assert.equal(roleOf(requests.at(-1)), 'integrator (cross-domain synthesis)')
  assert.ok(requests.every(r => r.prompt.includes('加算APIの境界を調べる')))
  assertIsolatedRequests(requests, 'gpt-6.3-astra', 'max')
})

test('Dot でモデル呼び出しが失敗しても、別モデルで再試行せず未完了として返す', t => {
  const f = fixture(t)
  f.behavior({ 1: 'stderr-and-exit' })
  const result = f.run(['--caller', 'dot', '--kind', 'ultra', '--mode', 'Ultra'])
  assert.equal(result.status, 1)
  const output = JSON.parse(result.stdout)
  assert.equal(output.cli.status, 'incomplete')
  assert.deepEqual(output.cli.failures, [{ label: 'ultra-r1:go-architecture-designer', reason: 'codex-exit-7' }])
  const requests = f.record()
  assert.equal(requests.length, 13)
  assertIsolatedRequests(requests, 'gpt-6.3-astra', 'max')
})

test('Maximum で一件だけ失敗したとき、他の結果を残しても完全な成功にはしない', t => {
  const f = fixture(t)
  f.behavior({ 1: 'stderr-and-exit' })
  const result = f.run(['--mode', 'Maximum'])
  assert.equal(result.status, 1)
  const output = JSON.parse(result.stdout)
  assert.equal(output.cli.status, 'incomplete')
  assert.equal(output.mode, 'Maximum')
  assert.equal(output.reviewed.length, 5)
  assert.equal(output.cli.attempted, 12)
  assert.deepEqual(output.cli.failures, [{ label: 'rev:go-architecture-designer', reason: 'codex-exit-7' }])
  assert.doesNotMatch(result.stderr, /private fixture diagnostic/)
})

for (const [scenario, reason] of Object.entries({
  'no-output': 'missing-output', empty: 'empty-output', 'wrong-schema': 'invalid-structured-output',
  'nested-wrong-schema': 'invalid-structured-output', 'no-turn': 'incomplete-turn', timeout: 'timeout',
  'failed-with-output': 'failed-turn', tool: 'unexpected-tool',
})) {
  test(`成功に見える不完全な実行は拒否する: ${reason}`, t => {
    const f = fixture(t)
    f.behavior({ 1: scenario })
    const result = f.run(['--mode', 'Minimum'])
    assert.equal(result.status, 1)
    const output = JSON.parse(result.stdout)
    assert.deepEqual(output.cli.failures, [{ label: 'rev:go-architecture-designer', reason }])
    assert.equal(output.raw.length, 2)
  })
}

test('全専門家失敗では空の統合を開始しない', t => {
  const f = fixture(t)
  f.behavior(Object.fromEntries(Array.from({ length: 6 }, (_, index) => [index + 1, 'no-output'])))
  const result = f.run(['--mode', 'Maximum'])
  assert.equal(result.status, 1)
  const output = JSON.parse(result.stdout)
  assert.equal(output.integrated, null)
  assert.equal(output.cli.failures.at(-1).reason, 'no-prior-results')
  assert.equal(f.record().length, 6)
})

test('不正な引数・追跡外・秘匿パス・他 checkout・資格情報をモデル起動前に止める', t => {
  const f = fixture(t)
  const invalid = [
    [], ['--path', 'src', '--jobs', '0'], ['--path', 'src', '--mode', 'wrong'],
    ['--path', 'src', '--kind', 'investigate'], ['--path', 'src', '--kind', 'ultra', '--mode', 'Minimum'],
    ['--path', 'src', '--max-rounds', '2'], ['--path', 'src/.env.local'], ['--path', 'src/outside.txt'],
    ['--path', 'src/untracked.txt'], ['--path', '../outside.txt'], ['--path', f.box],
    ...[
      ['--caller', 'unknown'], ['--model='], ['--effort', 'high"'],
      ['--model', 'sk-test-not-a-real-key-000000000000000'],
      ['--extra-agent', 'sk-test-not-a-real-key-000000000000000'],
      ['--caller', 'dot', '--kind', 'review'], ['--caller', 'dot', '--kind', 'investigate'],
      ['--caller', 'dot', '--mode', 'Maximum'], ['--caller', 'dot', '--model', 'another-model'],
      ['--caller', 'dot', '--effort', 'high'],
    ].map(args => ['--path', 'src', ...args]),
  ]
  for (const args of invalid) assert.equal(f.run([], args).status, 2, args.join(' '))
  put(join(f.repo, 'src/note.md'), '-----BEGIN PRIVATE KEY-----\nFAKE_TEST_MARKER\n')
  f.git('add', 'src/note.md')
  assert.equal(f.run().status, 2)
  assert.equal(f.record().length, 0)
})

test('グローバル指示を持つ認証ディレクトリでは起動しない', t => {
  const f = fixture(t)
  put(join(f.auth, 'AGENTS.md'), 'PRIVATE_INSTRUCTIONS')
  assert.equal(f.run().status, 2)
  assert.equal(f.record().length, 0)
})
