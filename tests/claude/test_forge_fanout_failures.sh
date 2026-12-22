#!/usr/bin/env bash
# _claude/workflows/forge.js: 落ちたエージェント・落ちたクロスレビュー・収束しなかった ultra が、返り値と統合の指示に出ること。
# 出ないと「誰も見ていない領域」が「指摘なし」と読まれる。Workflow の agent / parallel / pipeline はスタブに差し替え、モデルは呼ばない。
set -euo pipefail
unset CDPATH
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
command -v node >/dev/null 2>&1 || { echo "✗ node が無い。検査できないので緑にしない" >&2; exit 1; }

node - "$ROOT_DIR/_claude/workflows/forge.js" <<'JS'
const assert = require('assert')
process.exitCode = 1 // 決まらない待ちが残ると node は途中で rc=0 で終わる。最後まで走ったときだけ 0 にする
const src = require('fs').readFileSync(process.argv[2], 'utf8').replace(/^export\s+/gm, '')
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor
const body = new AsyncFunction('args', 'agent', 'parallel', 'pipeline', 'phase', 'log', src)

// 本物と同じく、例外を投げた項目は null になる
const parallel = (fns) => Promise.all(fns.map((f) => Promise.resolve().then(f).catch(() => null)))
const pipeline = (items, ...stages) =>
  Promise.all(items.map(async (item, i) => {
    let v = item
    try { for (const s of stages) v = await s(v, item, i) } catch { return null }
    return v
  }))

async function run(args, reply) {
  const prompts = {}
  const agent = async (prompt, opts) => {
    prompts[opts.label] = prompt
    return reply(opts.label, opts)
  }
  const out = await body({ language: 'go', ...args }, agent, parallel, pipeline, () => {}, () => {})
  return { out, prompts }
}
const ok = (label) =>
  label.startsWith('xrev:') ? { reviewer: 'r', verdict: 'agree' }
    : label.includes('integrate') ? { high: [], medium: [], low: [], rootCause: 'x' }
      : label.startsWith('ultra-') ? { agent: label, hasNewFindings: false }
        : { agent: label.split(':')[1], summary: 's', issues: [] }
const review = { kind: 'review', mode: 'Standard' }

const cases = {
  '全員が答えたら欠けは空で、統合の指示にも欠けの節が無い': async () => {
    const { out, prompts } = await run(review, ok)
    assert.deepStrictEqual(out.failures, { agents: [], crossReviews: [], integrate: false })
    assert(!prompts.integrate.includes('欠けている結果'))
  },
  '落ちた専門家の名前が返り値と統合の指示に出る': async () => {
    const { out, prompts } = await run(review, (l) => (l === 'rev:security-auditor' ? null : ok(l)))
    assert.deepStrictEqual(out.failures.agents, ['security-auditor'])
    assert.match(prompts.integrate, /結果を返さなかった専門家: security-auditor/)
  },
  'クロスレビューが null でも例外でも、専門家の指摘は残り未検証と分かる': async () => {
    const { out, prompts } = await run(review, (l) => {
      if (l.startsWith('xrev:Explore')) throw new Error('落ちた')
      return l.startsWith('xrev:security-auditor') ? null : ok(l)
    })
    assert.deepStrictEqual([...out.failures.crossReviews].sort(), ['Explore', 'security-auditor'])
    assert.deepStrictEqual(out.failures.agents, [])
    assert.strictEqual(out.reviewed.length, out.agents.length)
    assert.match(prompts.integrate, /クロスレビューが落ちた専門家: /)
  },
  '統合が落ちたことが分かる': async () => {
    const thrown = (l) => { if (l.includes('integrate')) throw new Error('予算切れ'); return ok(l) }
    for (const reply of [(l) => (l === 'integrate' ? null : ok(l)), thrown]) {
      const { out } = await run(review, reply)
      assert.strictEqual(out.failures.integrate, true)
      assert(out.reviewed.length > 0)
    }
    const { out } = await run({ kind: 'ultra', mode: 'Ultra' }, thrown)
    assert.strictEqual(out.failures.integrate, true)
    assert(out.rounds.length > 0)
  },
  '全員が落ちたら統合せず error を返す': async () => {
    for (const args of [review, { kind: 'review', mode: 'Minimum' }, { kind: 'ultra', mode: 'Ultra' }]) {
      const { out, prompts } = await run(args, () => null)
      assert.match(out.error, /全エージェント/)
      assert(!Object.keys(prompts).some((l) => l.includes('integrate')))
      const budget = await run(args, () => { throw new Error('予算切れ') })
      assert.match(budget.out.error, /予算切れ/)
    }
  },
  '落ちた専門家は名前だけで起動し直せる (担当と観点は標準のペアリングで埋まり、渡した値が勝つ)': async () => {
    const { prompts } = await run({ ...review, agents: ['security-auditor', { name: 'Explore', lens: '独自の観点' }] }, ok)
    assert(prompts['xrev:security-auditor→go-architecture-designer'], Object.keys(prompts).join())
    assert(!Object.values(prompts).join().includes('undefined'))
    assert(Object.values(prompts).some((p) => p.includes('独自の観点')))
  },
  'Minimum でも落ちた専門家が出る': async () => {
    const { out } = await run({ kind: 'investigate', mode: 'Minimum' }, (l) => (l === 'inv:architecture-reviewer' ? null : ok(l)))
    assert.deepStrictEqual(out.failures.agents, ['architecture-reviewer'])
    assert.strictEqual(out.raw.length, 2)
  },
  'ultra は収束したかと、落ちたラウンドが分かる': async () => {
    const good = await run({ kind: 'ultra', mode: 'Ultra' }, ok)
    assert.strictEqual(good.out.converged, true)
    assert(!good.prompts['ultra-integrate'].includes('この分析の限界'))
    const bad = await run({ kind: 'ultra', mode: 'Ultra' }, (l) =>
      l === 'ultra-r2:Explore' ? null : l.startsWith('ultra-r') ? { agent: l, hasNewFindings: true } : ok(l))
    assert.strictEqual(bad.out.converged, false)
    assert.strictEqual(bad.out.roundsRun, 3)
    assert.deepStrictEqual(bad.out.failures.agents, [{ round: 2, agents: ['Explore'] }])
    assert.match(bad.prompts['ultra-integrate'], /答えないまま止まった/)
    const partial = await run({ kind: 'ultra', mode: 'Ultra' }, (l) => (l.startsWith('ultra-r2:') && !l.endsWith('Explore') ? null : ok(l)))
    assert.strictEqual(partial.out.roundsRun, 2)
    assert.strictEqual(partial.out.converged, false)
    assert.match(bad.prompts['ultra-integrate'], /Round 2 で結果を返さなかった専門家: Explore/)
  },
}
;(async () => {
  let fail = 0
  for (const [name, f] of Object.entries(cases)) {
    try { await f(); console.log(`✓ ${name}`) } catch (e) { fail++; console.log(`✗ ${name}\n${e.message}`) }
  }
  console.log(`検査 ${Object.keys(cases).length} 件: fail=${fail}`)
  process.exit(fail ? 1 : 0)
})()
JS
