// Deterministic adapter for the Dots host. No child processes, network or credentials.
'use strict'

const profile = Object.freeze({ mode: 'Ultra', model: 'gpt-6.3-astra', reasoningEffort: 'max' })
const record = value => value !== null && typeof value === 'object' && !Array.isArray(value)
const nonempty = value => typeof value === 'string' && value.trim().length > 0
const key = /^[a-z][a-z0-9-]{0,63}$/
const severityRank = Object.freeze({ low: 0, medium: 1, high: 2 })

function plan(input) {
  if (!record(input) || !nonempty(input.runId) || !nonempty(input.task) || !nonempty(input.revision)) {
    throw new Error('runId, task and exact revision are required')
  }
  for (const field of ['mode', 'model', 'effort', 'reasoningEffort', 'backend']) {
    if (Object.hasOwn(input, field)) throw new Error('The Dots execution profile is fixed')
  }
  const maxRounds = input.maxRounds ?? 3
  if (!Number.isInteger(maxRounds) || maxRounds < 2 || maxRounds > 5) {
    throw new Error('maxRounds must be between 2 and 5')
  }
  if (!Array.isArray(input.lanes) || input.lanes.length < 2 || input.lanes.length > 8) {
    throw new Error('Provide 2 to 8 independent lanes from the authorized scope')
  }
  const lanes = Array.from(input.lanes, lane => {
    if (!record(lane) || typeof lane.id !== 'string' || !key.test(lane.id) || !nonempty(lane.scope)) {
      throw new Error('Each lane needs a stable id and an explicit scope')
    }
    return { id: lane.id, scope: lane.scope }
  })
  if (new Set(lanes.map(lane => lane.id)).size !== lanes.length) throw new Error('Repeated lane id')
  return { runId: input.runId, task: input.task, revision: input.revision, maxRounds, lanes, profile: { ...profile } }
}

// Exact serialization avoids ambiguous separators or hash collisions. Inputs are scope
// descriptions, never source secrets. The caller stores the key alongside its dispatch.
function requestId(state, round, lane) {
  return JSON.stringify([state.runId, state.revision, state.task, state.lanes, state.maxRounds, state.profile, round, lane])
}

function next(input, rounds = []) {
  const state = plan(input)
  if (!Array.isArray(rounds) || rounds.length > state.maxRounds) throw new Error('Invalid round history')
  let prior = []
  const ledger = new Map()
  for (const [index, round] of rounds.entries()) {
    const number = index + 1
    if (!record(round) || round.revision !== state.revision || round.number !== number || !Array.isArray(round.reports)) {
      throw new Error('Report rounds must be consecutive and reference the exact revision')
    }
    const byLane = new Map()
    for (const report of round.reports) {
      if (!record(report) || !state.lanes.some(lane => lane.id === report.lane)
          || byLane.has(report.lane)) throw new Error('Unknown or repeated lane report')
      if (report.requestId !== requestId(state, number, report.lane)) throw new Error('Stale or mismatched request id')
      byLane.set(report.lane, report)
    }
    const missing = state.lanes.filter(lane => !byLane.has(lane.id))
    if (missing.length > 0) {
      if (number !== rounds.length) throw new Error('Reports after a blocked round do not belong to this run')
      return { status: 'blocked', revision: state.revision, round: number, missing: missing.map(lane => lane.id) }
    }
    prior = state.lanes.map(lane => byLane.get(lane.id))
    const failed = prior.filter(report => {
      if (report.status !== 'complete' || typeof report.hasNewFindings !== 'boolean'
          || !nonempty(report.evidence) || !Array.isArray(report.findings)) return true
      const ids = new Set()
      for (const finding of report.findings) {
        if (!record(finding) || typeof finding.id !== 'string' || !key.test(finding.id) || ids.has(finding.id)
            || !['high', 'medium', 'low'].includes(finding.severity) || !['open', 'refuted'].includes(finding.status)
            || !nonempty(finding.evidence)) return true
        ids.add(finding.id)
        if (finding.status === 'refuted' && !ledger.has(`${report.lane}/${finding.id}`)) return true
      }
      return false
    })
    if (failed.length > 0) {
      if (number !== rounds.length) throw new Error('Reports after a blocked round do not belong to this run')
      return { status: 'blocked', revision: state.revision, round: number, failed: failed.map(report => report.lane) }
    }
    let newOpen = false
    for (const report of prior) {
      for (const finding of report.findings) {
        const id = `${report.lane}/${finding.id}`
        const old = ledger.get(id)
        if (old?.status !== 'open' && finding.status === 'open') newOpen = true
        const severity = old && severityRank[old.severity] > severityRank[finding.severity]
          ? old.severity : finding.severity
        ledger.set(id, { ...finding, severity, lane: report.lane })
      }
    }
    if (number >= 2 && !newOpen && prior.every(report => report.hasNewFindings === false)) {
      if (number !== rounds.length) throw new Error('Reports after convergence do not belong to this run')
      const unresolved = [...ledger.values()].filter(f => f.status === 'open' && f.severity !== 'low')
      return { status: unresolved.length ? 'changes-needed' : 'converged', revision: state.revision, round: number,
        unresolved: unresolved.map(f => `${f.lane}/${f.id}`) }
    }
  }
  const number = rounds.length + 1
  if (number > state.maxRounds) return { status: 'exhausted', revision: state.revision, round: state.maxRounds }
  return {
    status: 'dispatch', revision: state.revision, round: number, profile: state.profile,
    requests: state.lanes.map((lane, index) => ({
      lane: lane.id, scope: lane.scope, task: state.task, requestId: requestId(state, number, lane.id),
      phase: number === 1 ? 'independent-review' : 'counter-review',
      // All prior responses, ending with this lane's rationale. No extra scope is inferred.
      standingFindings: [...ledger.values()].filter(f => f.status === 'open'),
      previous: number === 1 ? [] : [
        ...prior.filter((_, other) => other !== index),
        prior[index],
      ],
    })),
  }
}

if (typeof module !== 'undefined') module.exports = { profile, plan, next }

// Optional JSON CLI for transport. Dots can use the same pure functions directly.
if (typeof require !== 'undefined' && require.main === module) {
  if (process.argv.includes('--help')) {
    console.log('forge-dots.js: read {input, rounds?} JSON from stdin; emit the next Dots review step. No agent or command is launched.')
  } else {
    let data = ''
    process.stdin.setEncoding('utf8')
    process.stdin.on('data', chunk => { data += chunk })
    process.stdin.on('end', () => {
      try {
        const { input, rounds } = JSON.parse(data)
        console.log(JSON.stringify(next(input, rounds), null, 2))
      } catch (error) {
        console.error(error.message)
        process.exitCode = 2
      }
    })
  }
}
