#!/usr/bin/env node
import { appendFileSync, existsSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const dir = dirname(fileURLToPath(import.meta.url))
const options = process.argv.slice(2)
const byFlag = flag => options[options.indexOf(flag) + 1]
const schema = JSON.parse(readFileSync(byFlag('--output-schema'), 'utf8'))
const prompt = readFileSync(0, 'utf8')
const call = Number(/call-(\d+)/.exec(byFlag('--output-last-message'))[1])
const settings = JSON.parse(readFileSync(join(dir, 'settings.json'), 'utf8'))
const scenario = settings[call] ?? 'ok'
const phase = schema.properties.verdict ? 'cross'
  : schema.properties.rootCause ? 'ultra-integrate'
    : schema.properties.hasNewFindings ? 'ultra-round'
      : schema.properties.high ? 'integrate' : 'findings'

appendFileSync(join(dir, 'requests.jsonl'), JSON.stringify({
  options, prompt, phase, schema, call,
  cleanCwd: !existsSync('.git') && !existsSync('src'),
  ignoredEnv: !process.env.FORGE_TEST_PRIVATE,
  homeHasInstructions: existsSync(join(process.env.HOME, '.codex', 'AGENTS.md')),
  isolatedAuth: !existsSync(join(process.env.CODEX_HOME, 'AGENTS.md')),
}) + '\n')

function makeValue(node, name) {
  if (node.anyOf) return null
  if (node.type === 'object') {
    return Object.fromEntries(Object.entries(node.properties).map(([key, value]) => [key, makeValue(value, key)]))
  }
  if (node.type === 'array') return []
  if (node.type === 'boolean') return prompt.includes('Ultra Round 1') && name === 'hasNewFindings'
  if (node.enum) return node.enum[0]
  return name === 'location' ? 'src/sample.go:1' : 'static review'
}

if (scenario === 'stderr-and-exit') {
  console.error('private fixture diagnostic')
  process.exit(7)
}
if (scenario === 'timeout') process.exit(124)
if (scenario === 'tool') {
  process.stdout.write(JSON.stringify({ type: 'item.started', item: { type: 'command_execution' } }) + '\n')
}
if (scenario !== 'no-output') {
  let value = makeValue(schema)
  if (scenario === 'wrong-schema') value = { invented: true }
  if (scenario === 'nested-wrong-schema') {
    value.issues = [{ severity: 'unexpected', category: 'design', location: 'src/sample.go:1', description: 'test', suggestion: 'test' }]
  }
  writeFileSync(byFlag('--output-last-message'), scenario === 'empty' ? ' \n' : JSON.stringify(value))
}
if (scenario === 'failed-with-output') console.log(JSON.stringify({ type: 'turn.failed' }))
else if (scenario !== 'no-turn') console.log(JSON.stringify({ type: 'turn.completed' }))
