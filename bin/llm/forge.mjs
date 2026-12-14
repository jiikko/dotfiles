import { mkdtempSync, readFileSync, realpathSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, sep } from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { createCodex } from './forge-codex.mjs'
import { collectSources, resemblesSecret, ScopeError } from './forge-context.mjs'

const dotfiles = fileURLToPath(new URL('../../', import.meta.url))
const DOT_PROFILE = { kind: 'ultra', mode: 'Ultra', model: 'gpt-6.3-astra', effort: 'max' }
const USAGE = `Usage: bin/llm/forge --path <repo-relative path> [--path <related path> ...]
  --caller codex|dot                 default: codex; dot fixes Ultra, gpt-6.3-astra, max
  --kind review|investigate|ultra    default: review (Ultra mode defaults to ultra)
  --mode Minimum|Minimum+|Standard|Maximum|Ultra    Codex default: Standard
  --model <model-id>                Codex only; omit to use the isolated CLI default
  --effort <reasoning-effort>         Codex only; omit to use the isolated CLI default
  --language swift|electron|node|go|rails|css|generic    default: swift
  --task <description>              required for investigate
  --extra-agent <name>              optional role lens, repeatable
  --jobs <1..8>                      default: 3
  --max-rounds <1..5>                ultra only, default: 3 (Dot: 2..5)
  -h, --help

静的・防御目的の調査とレビュー。出力は JSON。専門家が一部失敗した場合も exit 1。
`

function integer(value, flag, max, fallback) {
  if (value === undefined) return fallback
  if (!/^[1-9][0-9]?$/.test(value) || Number(value) > max) throw new ScopeError(`--${flag} は 1〜${max} を指定してください`)
  return Number(value)
}

function argumentsFrom(argv) {
  let values
  try {
    ;({ values } = parseArgs({
      args: argv, strict: true, options: {
        caller: { type: 'string' }, model: { type: 'string' }, effort: { type: 'string' },
        path: { type: 'string', multiple: true }, kind: { type: 'string' }, mode: { type: 'string' },
        language: { type: 'string' }, task: { type: 'string' }, 'extra-agent': { type: 'string', multiple: true },
        jobs: { type: 'string' }, 'max-rounds': { type: 'string' }, help: { type: 'boolean', short: 'h' },
      },
    }))
  } catch {
    throw new ScopeError('無効な引数です。bin/llm/forge --help を参照してください')
  }
  if (values.help) return null
  const caller = values.caller ?? 'codex'
  if (!['codex', 'dot'].includes(caller)) throw new ScopeError('--caller は codex または dot を指定してください')
  const dot = caller === 'dot'
  if (dot && ((values.kind !== undefined && values.kind !== DOT_PROFILE.kind)
    || (values.mode !== undefined && values.mode !== DOT_PROFILE.mode)
    || values.model !== undefined || values.effort !== undefined)) {
    throw new ScopeError('--caller dot は Ultra / gpt-6.3-astra / max 固定です。調査目的は --task に指定してください')
  }
  const mode = dot ? DOT_PROFILE.mode : values.mode ?? (values.kind === 'ultra' ? 'Ultra' : undefined)
  const kind = dot ? DOT_PROFILE.kind : values.kind ?? (mode === 'Ultra' ? 'ultra' : 'review')
  const model = dot ? DOT_PROFILE.model : values.model
  const effort = dot ? DOT_PROFILE.effort : values.effort
  // Model availability and its supported effort levels belong to Codex, not Forge.
  if (model !== undefined && (!/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/.test(model) || resemblesSecret(model))) {
    throw new ScopeError('--model が無効です')
  }
  if (effort !== undefined && (!/^[a-z][a-z0-9_-]{0,31}$/.test(effort) || resemblesSecret(effort))) {
    throw new ScopeError('--effort が無効です')
  }
  const language = values.language ?? 'swift'
  if (!['review', 'investigate', 'ultra'].includes(kind)) throw new ScopeError('--kind が無効です')
  if (mode !== undefined && !['Minimum', 'Minimum+', 'Standard', 'Maximum', 'Ultra'].includes(mode)) throw new ScopeError('--mode が無効です')
  if ((kind === 'ultra') !== (mode === 'Ultra')) {
    throw new ScopeError('Ultra は --kind ultra で実行し、事前調査などの目的には --task を使ってください')
  }
  if (!['swift', 'electron', 'node', 'go', 'rails', 'css', 'generic'].includes(language)) {
    throw new ScopeError('--language が無効です')
  }
  const paths = values.path ?? []
  if (paths.length < 1 || paths.length > 24) throw new ScopeError('--path は1〜24個指定してください')
  const task = values.task?.trim()
  if (kind === 'investigate' && !task) throw new ScopeError('--kind investigate には --task が必要です')
  if (task && (Buffer.byteLength(task) > 4096 || resemblesSecret(task))) throw new ScopeError('--task の長さまたは内容を見直してください')
  const extraAgents = values['extra-agent'] ?? []
  if (extraAgents.length > 8 || extraAgents.some(name => !/^[A-Za-z][A-Za-z0-9-]{0,63}$/.test(name) || resemblesSecret(name))) {
    throw new ScopeError('--extra-agent は英字から始まる名前で最大8個です')
  }
  if (kind !== 'ultra' && values['max-rounds'] !== undefined) throw new ScopeError('--max-rounds は ultra 専用です')
  const maxRounds = integer(values['max-rounds'], 'max-rounds', 5, 3)
  if (dot && maxRounds < 2) throw new ScopeError('--caller dot の --max-rounds は 2〜5 を指定してください')
  return {
    caller, kind, mode, model, effort, language, paths, task, extraAgents,
    jobs: integer(values.jobs, 'jobs', 8, 3),
    maxRounds,
  }
}

async function orderedPool(items, limit, run) {
  const result = new Array(items.length)
  let cursor = 0
  async function lane() {
    while (cursor < items.length) {
      const index = cursor++
      result[index] = await run(items[index])
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, lane))
  return result
}

function workflow() {
  // 対象 repo の JavaScript は評価しない。dotfiles 同梱の Workflow だけを、注入引数付きでパースする。
  const source = readFileSync(join(dotfiles, '_claude/workflows/forge.js'), 'utf8')
  const body = source.replace(/^export const meta = /m, 'const meta = ')
  const AsyncFunction = Object.getPrototypeOf(async () => {}).constructor
  return new AsyncFunction('args', 'agent', 'log', 'phase', 'pipeline', 'parallel', body)
}

async function main() {
  const options = argumentsFrom(process.argv.slice(2))
  if (!options) { process.stdout.write(USAGE); return }

  const context = collectSources(options.paths)
  const tmp = realpathSync(tmpdir())
  if (tmp === context.repo || tmp.startsWith(context.repo + sep)) {
    throw new ScopeError('TMPDIR は分析対象リポジトリの外に設定してください')
  }
  const work = mkdtempSync(join(tmp, 'dotfiles-forge-'))
  const children = new Set()
  let interrupted
  function interrupt(signal) {
    interrupted = signal
    for (const child of children) child.kill('SIGTERM')
  }
  const sigint = () => interrupt('SIGINT')
  const sigterm = () => interrupt('SIGTERM')
  process.once('SIGINT', sigint)
  process.once('SIGTERM', sigterm)
  try {
    const execute = createCodex({ dotfiles, work, context, children, model: options.model, effort: options.effort })
    const run = workflow()
    const failures = []
    let successes = 0
    let attempted = 0
    const agent = async (prompt, details) => {
      if (interrupted) return null
      if (successes === 0 && ['integrate', 'ultra-integrate'].includes(details.label)) {
        failures.push({ label: details.label, reason: 'no-prior-results' })
        return null
      }
      attempted++
      const { value, failure } = await execute(prompt, details.schema, details.agentType)
      if (failure) {
        failures.push({ label: details.label, reason: failure })
        process.stderr.write(`forge: ${details.label}: ${failure}\n`)
        return null
      }
      successes++
      return value
    }
    const args = {
      kind: options.kind, mode: options.mode, language: options.language,
      target: [options.task, `指定パス: ${context.paths.join(', ')}`].filter(Boolean).join('\n'),
      extraAgents: options.extraAgents, maxRounds: options.maxRounds,
    }
    const result = await run(
      args,
      agent,
      message => process.stderr.write(`forge: ${message}\n`),
      name => process.stderr.write(`forge: ${name}\n`),
      // 各レーンで一次結果の直後に相互レビューに進み、揃った結果はロスター順で返す。
      (items, first, next) => orderedPool(items, options.jobs, async item => next(await first(item), item)),
      tasks => orderedPool(tasks, options.jobs, task => task()),
    )
    const complete = !interrupted && !failures.length && successes > 0 && result && !result.error
    process.stdout.write(JSON.stringify({
      ...result,
      cli: {
        status: complete ? 'complete' : 'incomplete', caller: options.caller,
        model: options.model ?? null, effort: options.effort ?? null,
        files: context.files.length, excluded: context.excluded, bytes: context.bytes,
        attempted, successes, failures,
      },
    }, null, 2) + '\n')
    if (!complete) process.exitCode = interrupted === 'SIGINT' ? 130 : interrupted === 'SIGTERM' ? 143 : 1
  } finally {
    process.removeListener('SIGINT', sigint)
    process.removeListener('SIGTERM', sigterm)
    rmSync(work, { recursive: true, force: true })
  }
}

main().catch(error => {
  const safe = error instanceof ScopeError
  process.stderr.write(`forge: ${safe ? error.message : 'Workflow またはローカルの準備に失敗しました'}\n`)
  process.exitCode = safe ? 2 : 1
})
