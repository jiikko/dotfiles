'use strict'
const { test } = require('node:test')
const assert = require('node:assert/strict')
const { plan, next } = require('../../bin/llm/forge-dots.js')

const input = { runId: 'run-a', task: 'Review the checked out change', revision: 'exact-tree-id', lanes: [
  { id: 'behavior', scope: 'User-facing behavior' }, { id: 'tests', scope: 'Test regressions' },
] }
const report = (lane, overrides = {}) => ({ lane, status: 'complete', hasNewFindings: false, evidence: 'path:symbol', findings: [], ...overrides })
const round = (number, reports = ['behavior', 'tests'].map(l => report(l)), state = input) => ({
  revision: state.revision, number,
  reports: reports.map(r => ({
    ...r,
    requestId: JSON.stringify([state.runId, state.revision, state.task, state.lanes, state.maxRounds ?? 3, plan(state).profile, number, r.lane]),
  })),
})

test('the fixed Dots profile cannot be overridden', () => {
  assert.deepEqual(plan(input).profile, { mode: 'Ultra', model: 'gpt-6.3-astra', reasoningEffort: 'max' })
  for (const field of ['mode', 'model', 'effort', 'reasoningEffort', 'backend']) {
    assert.throws(() => plan({ ...input, [field]: 'other' }), /fixed/)
  }
})
test('distinct explicitly scoped lanes; no implicit widen or repeated lane', () => {
  assert.throws(() => plan({ ...input, lanes: [input.lanes[0]] }), /independent/)
  const sparse = [input.lanes[0]]; sparse.length = 2
  assert.throws(() => plan({ ...input, lanes: sparse }), /stable id/)
  assert.throws(() => plan({ ...input, lanes: [input.lanes[0], input.lanes[0]] }), /Repeated/)
  assert.deepEqual(next(input).requests.map(({ scope, previous }) => [scope, previous]), [['User-facing behavior', []], ['Test regressions', []]])
})
test('requires a cross-review even with a clean first pass', () => {
  const state = next(input, [round(1)])
  assert.equal(state.round, 2)
  assert.equal(state.requests[0].phase, 'counter-review')
  assert.deepEqual(state.requests[0].previous.map(r => r.lane), ['tests', 'behavior'])
  assert.equal(next(input, [round(1), round(2)]).status, 'converged')
})
test('does not treat missing, failed, or malformed responses as a clean result', () => {
  assert.deepEqual(next(input, [round(1, [report('behavior')])]).missing, ['tests'])
  for (const bad of [{ status: 'failed' }, { evidence: '' }, { findings: [{ id: 'x', severity: 'urgent' }] }]) {
    const state = next(input, [round(1, [report('behavior'), report('tests', bad)])])
    assert.equal(state.status, 'blocked')
    assert.deepEqual(state.failed, ['tests'])
  }
})
test('rejects stale, skipped, duplicate, and post-convergence rounds', () => {
  assert.throws(() => next(input, [{ ...round(1), revision: 'different' }]), /exact revision/)
  assert.throws(() => next(input, [round(2)]), /consecutive/)
  assert.throws(() => next(input, [round(1, [report('behavior'), report('behavior')])]), /repeated/)
  assert.throws(() => next(input, [round(1), round(2), round(3)]), /after convergence/)
})
const finding = (overrides = {}) => ({ id: 'missed-check', severity: 'medium', status: 'open', evidence: 'test missing regression', ...overrides })

test('losing a prior finding does not close it; closing requires a specific refutation', () => {
  const first = round(1, [report('behavior', { findings: [finding()] }), report('tests')])
  assert.deepEqual(next(input, [first, round(2)]).unresolved, ['behavior/missed-check'])
  const refuted = round(2, [report('behavior', { findings: [
    finding({ status: 'refuted', evidence: 'verified the target regression now fails under the existing test' }),
  ] }), report('tests')])
  assert.equal(next(input, [first, refuted]).status, 'converged')
  assert.equal(next(input, [round(1), refuted]).status, 'blocked')
})
test('a newly reported issue prevents convergence even if the new-finding flag is false', () => {
  const added = round(2, [report('behavior', { findings: [finding()] }), report('tests')])
  assert.equal(next(input, [round(1), added]).status, 'dispatch')
  assert.equal(next(input, [round(1), added, round(3)]).status, 'changes-needed')
})
test('a busy final round exhausts', () => {
  const busy = round(2, [report('behavior', { hasNewFindings: true }), report('tests')])
  const short = { ...input, maxRounds: 2 }
  assert.equal(next(short, [round(1, undefined, short), round(2, busy.reports, short)]).status, 'exhausted')
})

test('does not allow replay across rounds, runs, scopes, or a corrected revision', () => {
  const first = round(1)
  assert.throws(() => next(input, [first, { ...first, number: 2 }]), /mismatched request/)
  assert.throws(() => next({ ...input, runId: 'run-b' }, [first]), /mismatched request/)
  const changed = { ...input, revision: 'corrected-tree' }
  assert.throws(() => next(changed, [{ ...first, revision: changed.revision }]), /mismatched request/)
  const scope = { ...input, lanes: [{ ...input.lanes[0], scope: 'different' }, input.lanes[1]] }
  assert.throws(() => next(scope, [first]), /mismatched request/)
})

test('each lane receives all previous reviews and cannot advance past an incomplete round', () => {
  const wide = { ...input, lanes: [...input.lanes, { id: 'docs', scope: 'Docs' }, { id: 'ops', scope: 'Operations' }] }
  const first = round(1, wide.lanes.map(l => report(l.id)), wide)
  const second = next(wide, [first])
  assert.equal(second.requests.length, 4)
  for (const request of second.requests) {
    assert.equal(request.previous.length, 4)
    assert.equal(request.previous.at(-1).lane, request.lane)
  }
  assert.throws(() => next(input, [round(1, [report('behavior')]), round(2)]), /blocked round/)
})

test('an unresolved finding cannot silently lose its blocking severity', () => {
  const initial = round(1, [report('behavior', { findings: [finding({ severity: 'high' })] }), report('tests')])
  const demoted = round(2, [report('behavior', { findings: [finding({ severity: 'low' })] }), report('tests')])
  assert.deepEqual(next(input, [initial, demoted]).unresolved, ['behavior/missed-check'])
})
