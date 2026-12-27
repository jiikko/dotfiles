import { expect, test } from 'claude-code/testing'

import { EMPTY, MAX_WAKES, alertText, due, finishedIds, keyOf, labelOf, launched, shouldWake, wakePrompt } from '../hooks/watch'
import type { Watch } from '../types'

// 2.1.322 の本物の通知 (probe の mod で prompt.submit の e.text を写した。パスだけ短くした)
const REAL_NOTIFICATION =
  '<task-notification>\n<task-id>bjz027mo4</task-id>\n<tool-use-id>toolu_01DRyATbxJg2Gh5EbT9i2HGG</tool-use-id>\n' +
  '<output-file>/private/tmp/claude-501/x/tasks/bjz027mo4.output</output-file>\n<status>completed</status>\n' +
  '<summary>Background command "Sleep 90 seconds in background" completed (exit code 0)</summary>\n</task-notification>'

test('通知から終わったタスクの id を読む (本物の形)', () => {
  expect(finishedIds(REAL_NOTIFICATION)).toEqual(['bjz027mo4'])
})

test('通知が複数並べば全部、終わっていない状態 (status 無し・途中) は読まない', () => {
  const failed = REAL_NOTIFICATION.replace('bjz027mo4', 'b2').replace('completed', 'failed')
  const progress = '<task-notification>\n<task-id>m1</task-id>\n<status>running</status>\n</task-notification>'
  const noStatus = '<task-notification>\n<task-id>m2</task-id>\n<summary>event</summary>\n</task-notification>'
  expect(finishedIds(`${REAL_NOTIFICATION}\n${failed}\n${progress}\n${noStatus}`)).toEqual(['bjz027mo4', 'b2'])
  expect(finishedIds('ふつうのプロンプト <task-id>x</task-id>')).toEqual([])
})

// 本物の通知の形 (id と概要だけ書き換えた)。時間切れの通知には <status> が無い
const monitorEvent = (event: string) =>
  `<task-notification>\n<task-id>m1</task-id>\n<summary>Monitor event: "watch the log"</summary>\n<event>${event}</event>\n</task-notification>`

test('時間切れなどで終わった Monitor も、終わったタスクとして読む', () => {
  for (const event of [
    '[Monitor expired after 30m with no events delivered. Re-arm it if you still need the watch — and widen the filter if silence was unexpected.]',
    '[Monitor expired after 30m with 12 events delivered. Re-arm it if you still need the watch.]',
    // ここから下は、engine の式にある残りの語に合わせて作った文 (本物の通知は取れていない)
    '[Monitor timed out. Re-arm if needed.]',
    '[Monitor stopped]',
  ]) {
    expect(finishedIds(monitorEvent(event))).toEqual(['m1'])
  }
})

test('Monitor の途中の出来事では、終わったと読まない (見張る先の出力が同じ文を引用していても)', () => {
  expect(finishedIds(monitorEvent('ERROR: test failed'))).toEqual([])
  expect(finishedIds(monitorEvent('log: [Monitor expired after 30m] と書いてあった'))).toEqual([])
})

test('起動の読み取り: 背景の Bash・Agent・Monitor・Workflow と、終わった agent に続きを頼んだ SendMessage (本物の形)', () => {
  const bash = launched('Bash', { command: 'sleep 90', description: 'Sleep 90 seconds' }, { stdout: '', stderr: '', interrupted: false, backgroundTaskId: 'bjz027mo4' }, 5)
  expect(bash).toEqual({ id: 'bjz027mo4', kind: 'shell', label: 'Bash: Sleep 90 seconds', startedAt: 5, ci: false })
  const agent = launched('Agent', { description: 'Reply DONE probe', prompt: 'p' }, { isAsync: true, status: 'async_launched', agentId: 'aa197812d27cbf0a6' }, 7)
  expect(agent).toEqual({ id: 'aa197812d27cbf0a6', kind: 'agent', label: 'Agent: Reply DONE probe', startedAt: 7, ci: false })
  const monitor = launched('Monitor', { command: 'tail -f x.log', description: 'watch the log' }, { taskId: 'm1', timeoutMs: 1_800_000, persistent: false }, 9)
  expect(monitor).toEqual({ id: 'm1', kind: 'other', label: 'Monitor: watch the log', startedAt: 9, ci: false })
  const workflow = launched('Workflow', { script: 'export const meta = …' }, { status: 'async_launched', taskId: 'w1', runId: 'wf_1', taskType: 'local_workflow', workflowName: 'forge' }, 11)
  expect(workflow).toEqual({ id: 'w1', kind: 'other', label: 'Workflow: forge', startedAt: 11, ci: false })
  const resumed = launched('SendMessage', { to: 'a1', summary: 'continue the review', message: 'm' }, { success: true, message: 'Resuming agent a1', resumedAgentId: 'a1', revivedAgentId: 'a1' }, 13)
  expect(resumed).toEqual({ id: 'a1', kind: 'agent', label: 'SendMessage: continue the review', startedAt: 13, ci: false })
})

test('呼び出しの 1 行: 説明・コマンド・依頼文・要約・名前・台本のパスの順で選び、どれも無ければ道具の名前だけにする', () => {
  const fields = Object.entries({ description: 'run the tests', command: 'make test', prompt: 'review', summary: 'go on', name: 'forge', scriptPath: '/x/forge.js' })
  // 前の欄から 1 つずつ外すと、次の欄を選ぶ
  for (const [i, [, value]] of fields.entries()) expect(labelOf('T', Object.fromEntries(fields.slice(i)))).toBe(`T: ${value}`)
  expect(labelOf('Read', { file_path: '/x' })).toBe('Read')
})

test('呼び出しの 1 行は、改行を空白にし、200 字で切る (サロゲートペアの途中では切らない)', () => {
  expect(labelOf('Agent', { prompt: 'review\nthe diff' })).toBe('Agent: review the diff')
  expect(labelOf('Agent', { prompt: 'あ'.repeat(193) })).toBe(`Agent: ${'あ'.repeat(193)}`)
  expect(labelOf('Agent', { prompt: '😀'.repeat(194) })).toBe(`Agent: ${'😀'.repeat(193)}…`)
})

const isCi = (tool: string, input: { command?: string; description?: string }) =>
  launched(tool, input, tool === 'Agent' ? { status: 'async_launched', agentId: 'a1' } : tool === 'Monitor' ? { taskId: 'm1' } : { backgroundTaskId: 'b1' }, 1)?.ci

test('CI を待つだけのタスクを、コマンドか説明から見分ける', () => {
  for (const command of [
    'ci-log -w abc',
    '~/dotfiles/bin/ci-log -w abc',
    'cd x && bin/ci/verify-agent-push 0123',
    'bin/ci/verify-agent-performance 0123',
    'gh run watch 1',
    'gh -R o/r run watch 1',
    'gh --repo o/r run watch 1',
    'gh --repo=o/r run watch 1',
    'sleep 5; gh pr checks 3 --watch',
    'sha=0123\nbin/ci/verify-agent-push "$sha"',
    'until gh run view 1 --json status | grep -q completed; do sleep 30; done',
    'timeout 600 ci-log -w abc',
    'for id in 1 2; do gh run watch "$id"; done',
    'if [ -n "$id" ]; then gh run watch "$id"; fi',
    'if gh run watch 1 --exit-status; then echo ok; fi',
    '(gh run watch 1; echo "rc=$?") > run.log',
    'out=$(ci-log -w abc); echo "$out"',
    '{ ci-log -w abc; echo done; } > run.log',
  ]) {
    expect(isCi('Bash', { command, description: 'wait' })).toBe(true)
    expect(isCi('Monitor', { command, description: 'wait' })).toBe(true)
  }
  // コマンドはスクリプトの名前だけで、CI とは説明にしか書かれていない
  for (const description of ['3 本の CI を回し直して待つ', 'Push the commits and wait for their CI', 'Wait for CI verification result', 'GitHub Actions の結果を待つ']) {
    expect(isCi('Bash', { command: 'bash rerun.sh', description })).toBe(true)
  }
})

test('手元で走るタスクは、名前や説明に CI が出ても、CI の待ちに数えない', () => {
  for (const [command, description] of [
    ['make test', 'CI と同じ検査を手元で回す'],
    ['bash full.sh', 'Run every check of the changed CI scripts'],
    ['make test-ci-logs', 'ログの検査を待つ'], // ci-log は語の途中
    ['make test > tmp/ci-log/unit.log 2>&1', '全部のテストを回す'], // 道具ではなく出力先
    ['bash tests/test_ci-log_rerun.sh ci-log', 'ci-log のテストを回す'], // 引数
    ['tests/ci-log.test.sh', '道具のテストを回す'], // 名前から始まるファイル
    ["make test && grep -rnE 'make test|gh run' docs", '全部のテストを回す'], // 引用した式の中
    ["cat > x.py <<'PY'\nedit(\"bin/ci-log\", [])\nPY\npython3 x.py", '置き換えてから検査を回す'], // 書き出すファイルの中の、関数の引数
    ['bin/ci-log-selftest && bin/ci/verify-agent-push-selftest', '道具のテストを回す'], // 名前の続きが違う道具
    ['bash shoot.sh', 'specimen の撮影が終わるのを待つ'], // speCImen
    ['gh release list', '一覧を待つ'],
  ] as const) {
    expect(isCi('Bash', { command, description })).toBe(false)
  }
  // agent は自分で考えて動くので、CI を見る依頼でも固まりうる
  expect(isCi('Agent', { description: 'CI の赤を調べて、終わるまで待つ' })).toBe(false)
})

test('背景で起こさなかったものは拾わない (前景の Bash・前景の Agent・タスク一覧の TaskCreate・伝言だけの SendMessage)', () => {
  expect(launched('Bash', { command: 'ls' }, { stdout: 'a', stderr: '', interrupted: false }, 1)).toBeNull()
  expect(launched('Agent', { prompt: 'p' }, { status: 'completed', agentId: 'a1' }, 1)).toBeNull()
  expect(launched('TaskCreate', { subject: 's' }, { taskId: '3' }, 1)).toBeNull()
  expect(launched('Bash', { command: 'x' }, 'not an object', 1)).toBeNull()
  expect(launched('SendMessage', { to: 'a1', message: 'm' }, { success: true, message: 'queued' }, 1)).toBeNull() // まだ走っている agent に送った
})

const waiting = (over: Partial<Watch> = {}): Watch => ({
  ...EMPTY,
  tasks: { b1: { id: 'b1', kind: 'shell', label: 'Bash: make test', startedAt: 0, ci: false } },
  lastActivityAt: 0,
  ...over,
})
const MIN = 60_000

test('知らせる時: 閾値ちょうどから。タスク無し・ターン中・閾値未満では知らせない', () => {
  expect(due(waiting(), 20 * MIN, 20 * MIN)).toBe(true)
  expect(due(waiting(), 20 * MIN - 1, 20 * MIN)).toBe(false)
  expect(due(waiting({ tasks: {} }), 99 * MIN, 20 * MIN)).toBe(false)
  expect(due(waiting({ busy: true }), 99 * MIN, 20 * MIN)).toBe(false)
})

test('知らせた後は、同じ閾値が過ぎるまで繰り返さない', () => {
  expect(due(waiting({ alertedAt: 20 * MIN }), 39 * MIN, 20 * MIN)).toBe(false)
  expect(due(waiting({ alertedAt: 20 * MIN }), 40 * MIN, 20 * MIN)).toBe(true)
})

test('agent を起こす時: 1 度起こした組・CI だけの待ち・上限の後は起こさない', () => {
  const local = waiting().tasks
  const ci: Watch['tasks'] = { c1: { id: 'c1', kind: 'shell', label: 'Bash: ci-log -w', startedAt: 0, ci: true } }
  expect(shouldWake(waiting())).toBe(true)
  expect(shouldWake(waiting({ alerts: 1, alertKey: keyOf(local) }))).toBe(true) // 知らせたが、起こせなかった
  expect(shouldWake(waiting({ wakes: [keyOf(local)] }))).toBe(false)
  expect(shouldWake(waiting({ wakes: [keyOf(local), 'b0'] }))).toBe(true) // 組が 1 度変わって、また同じ組に戻った
  expect(shouldWake(waiting({ tasks: ci }))).toBe(false)
  expect(shouldWake(waiting({ tasks: { ...ci, ...local } }))).toBe(true)
  const others = Array.from({ length: MAX_WAKES }, (_, i) => `x${i}`)
  expect(shouldWake(waiting({ wakes: others.slice(1) }))).toBe(true)
  expect(shouldWake(waiting({ wakes: others }))).toBe(false)
})

test('文面: 動きの無い分数と、起動の古い順に、知らせは 2 件まで (残りは件数)、起こすプロンプトは全部を並べる', () => {
  const w = waiting({
    tasks: {
      b2: { id: 'b2', kind: 'shell', label: 'Bash: b', startedAt: 10 * MIN, ci: false },
      b1: { id: 'b1', kind: 'shell', label: 'Bash: a', startedAt: 0, ci: false },
      a1: { id: 'a1', kind: 'agent', label: 'Agent: c', startedAt: 15 * MIN, ci: false },
    },
    lastActivityAt: 16 * MIN,
  })
  expect(alertText(w, 36 * MIN)).toBe('🚨 背景タスクの完了待ちのまま 20 分動きがない: Bash: a (起動から 36 分)、Bash: b (起動から 26 分) ほか 1 件')
  expect(wakePrompt(w, 36 * MIN).split('\n').slice(0, 5)).toEqual([
    '[bg-watchdog] 背景タスクの完了を待ったまま 20 分、このセッションに動きがない。終わったと分かっていない背景タスク:',
    '- shell b1: 「Bash: a」 (起動から 36 分)',
    '- shell b2: 「Bash: b」 (起動から 26 分)',
    '- agent a1: 「Agent: c」 (起動から 21 分。道具を呼んだ記録は無い)',
    expect.stringContaining('今 1 回だけ確かめる'),
  ])
})

test('起こす文は、1 回だけ確かめること・止める相手と条件・ユーザーの質問の書き直しを頼む', () => {
  const text = wakePrompt(waiting(), 20 * MIN)
  for (const request of [
    '今 1 回だけ確かめる',
    '待つための sleep や Monitor を足さない',
    '更新時刻は `stat -L` で見て、中身は読まない',
    '止めるのは上の一覧のものだけで、TaskStop を使う (`ps` で見えたほかのプロセスは止めない)',
    '挙げた道具のプロセスを見る (背景で起こしたものは、道具が返った後も走っている)',
    'どちらか分からない: 止めずに、分からないと書く',
    'ユーザーが止めた作業は再開しない',
    '質問があれば、最後に書き直す',
  ]) {
    expect(text).toContain(request)
  }
})
