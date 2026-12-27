import { expect, mock, test } from 'claude-code/testing'
import type { Engine, MockClock } from 'claude-code/testing'
import type { AgentStatus, On, PromptOrigin } from 'claude-code'

const MIN = 60_000
const TURN = { reason: 'answer', answer: 'ok', durationMs: 1, isAborted: false, turnId: 't1' } as const

type Floor = {
  clock: MockClock
  toasts: string[]
  status: Array<string | undefined>
  runs: string[][]
  /** agent を起こすプロンプト */
  woken: string[]
  logs: string[]
  agents: Array<{ id: string; status: string }> | null
  /** 失敗する道具と、失敗の仕方 ('deny' なら拒否、ほかは失敗の文) */
  fails: { tool: string; how: string } | null
  /** 名簿を読み始めてから、返るまでに起きること */
  duringList: () => Promise<unknown>
  /** tmux の script が走っている間に起きること */
  duringScript: () => Promise<unknown>
  /** 背景に回さない道具が走っている間に起きること */
  duringTool: (tool: string) => Promise<unknown>
  /** 返事待ちかを調べている間に起きること */
  duringInfo: () => Promise<unknown>
  /** agent を起こすプロンプトを送ってから、返事が返るまでに起きること */
  duringSubmit: () => Promise<unknown>
  /** $.session.info() の state。null なら読めない */
  session: { status: string; waitingFor?: string } | null
  /** agent を起こすプロンプトを断る理由。Error なら、断る代わりに呼び出しが失敗する */
  refuses: string | Error | null
}

// テストの on は engine の役 (plugin の下に座る)。$ の口は { value } で包んで答える
const floor = (on: On): Floor => {
  const f: Floor = {
    clock: mock.clock(on, { now: 1_000_000 }),
    toasts: [],
    status: [],
    runs: [],
    woken: [],
    logs: [],
    agents: [{ id: 'a1', status: 'running' }],
    fails: null,
    duringList: async () => undefined,
    duringScript: async () => undefined,
    duringTool: async () => undefined,
    duringInfo: async () => undefined,
    duringSubmit: async () => undefined,
    session: { status: 'idle' },
    refuses: null,
  }
  on('agent.list', async () => {
    const listed = f.agents
    await f.duringList()
    return listed === null ? { deny: 'unavailable' } : { value: listed.map(a => ({ ...a, description: 'review', type: 'general-purpose' })) }
  })
  // @ts-ignore: 見張りが読む state だけを答える
  on('session.info', async () => {
    await f.duringInfo()
    return f.session === null ? { deny: 'unavailable' } : { value: { state: f.session } }
  })
  on('session.start', ($, e) => ({ cwd: e.cwd }))
  on('turn.start', (_$, e) => ({ turnId: e.turnId }))
  on('turn.complete', () => ({ text: '' }))
  on('ui.toast', (_$, e) => {
    f.toasts.push(e.text)
    return { value: undefined }
  })
  on('ui.status', (_$, e) => {
    f.status.push(e.text)
    return { value: undefined }
  })
  on('ui.log', (_$, e) => {
    f.logs.push(e.text)
    return { value: undefined }
  })
  on('process.run', async (_$, e) => {
    f.runs.push([...e.argv])
    await f.duringScript()
    return { value: { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false } }
  })
  on('prompt.submit', async (_$, e) => {
    if (!e.text.startsWith('[bg-watchdog] 背景タスク')) return e
    if (f.refuses instanceof Error) throw f.refuses
    if (f.refuses !== null) return { drop: f.refuses }
    f.woken.push(e.text)
    await f.duringSubmit()
    return e
  })
  // 本物の結果の形 (2.1.322 と 2.1.358 で写した。id と名前は書き換え、読まない欄は省いた)。背景の Bash の id は 1 本目から b1, b2, …
  let bashes = 0
  on('tool.call', async (_$, e) => {
    if (e.tool === f.fails?.tool) return f.fails.how === 'deny' ? { deny: 'blocked by a hook' } : { result: f.fails.how, isError: true }
    if (e.tool === 'Bash' && (e as { run_in_background?: boolean }).run_in_background === true) {
      bashes += 1
      return { result: { stdout: '', stderr: '', interrupted: false, isImage: false, noOutputExpected: false, backgroundTaskId: `b${bashes}` } }
    }
    if (e.tool === 'Monitor') return { result: { taskId: 'm1', timeoutMs: 1_800_000, persistent: false } }
    if (e.tool === 'Workflow') return { result: { status: 'async_launched', taskId: 'w1', runId: 'wf_1', taskType: 'local_workflow', workflowName: 'forge' } }
    if (e.tool === 'Agent') return { result: { isAsync: true, status: 'async_launched', agentId: 'a1', description: 'review' } }
    if (e.tool === 'SendMessage') return { result: { success: true, message: 'Resuming agent a1', resumedAgentId: 'a1', revivedAgentId: 'a1' } }
    await f.duringTool(e.tool)
    return { result: { stdout: 'ok', stderr: '', interrupted: false } }
  })
  return f
}

const MAKE_TEST = { tool: 'Bash', command: 'make test', description: 'make test', run_in_background: true } as const
const REVIEW = { tool: 'Agent', prompt: 'review', description: 'review', run_in_background: true } as const
const CI_WAIT = { tool: 'Bash', command: 'ci-log -w', description: 'CI を待つ', run_in_background: true } as const

// メインのターンの中で背景タスク (指定しなければ手元の Bash 1 本) を起こし、ターンを終える (= 背景の完了を待って止まった状態)
async function turnWith($: Engine, calls: ReadonlyArray<object>, end: object = TURN): Promise<void> {
  // @ts-ignore: turn.start の入力の型は省く
  await $.turn.start({ turnId: 't1' })
  // @ts-ignore: tool.call の入力の型は省く
  for (const call of calls) await $.tool.call(call)
  // @ts-ignore: turn.complete の入力の型は省く
  await $.turn.complete(end)
}
async function launchAndIdle($: Engine, calls: ReadonlyArray<object> = [MAKE_TEST]): Promise<void> {
  await $.session.start({ cwd: '/w', surface: 'terminal', isInteractive: true })
  await turnWith($, calls)
}

const notification = (id: string) =>
  `<task-notification>\n<task-id>${id}</task-id>\n<status>completed</status>\n<summary>done</summary>\n</task-notification>`
// 自分の背景タスクが残っている agent がターンを終えたときに届く、本物の通知 (2.1.358。id・名前・パスだけ書き換え、後ろの <result> を省いた)
const INTERIM = {
  text:
    '<task-notification>\n<task-id>a1</task-id>\n<output-file>/private/tmp/claude-501/x/tasks/a1.output</output-file>\n<status>completed</status>\n' +
    '<summary>Agent "review" is waiting on its own background work</summary>\n' +
    '<note>This agent stopped with background work of its own still running. It may resume on its own when that work completes or reports, ' +
    'and the same task-id notifies again if it does; the result below may be interim.</note>\n</task-notification>',
  origin: { kind: 'task-notification' },
} as const
// 見張っていないタスク (agent が起こしたものなど) の完了の通知。人のいない間に届くプロンプトの代表
const OTHER_DONE = { text: notification('x9'), origin: { kind: 'task-notification' } } as const

test('背景の完了待ちのまま 20 分動きがなければ、toast・status・tmux の script で 1 回知らせる (19 分では知らせない)', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(19 * MIN)
  expect(f.toasts).toEqual([])
  await f.clock.advance(1 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.toasts[0]).toContain('背景タスクの完了待ちのまま 20 分動きがない: Bash: make test')
  expect(f.status.at(-1)).toBe('🚨 背景待ち 20 分')
  expect(f.runs.length).toBe(1)
  expect(f.runs[0]?.[0]?.replace(/^.*\/_claude\//, '')).toBe('mods/bg-watchdog/../../hooks/tmux-pane-state.sh')
  expect(f.runs[0]?.slice(1, 2)).toEqual(['bg-stuck'])
})

test('知らせた後も動きがなければ、さらに 20 分ごとに繰り返す', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(39 * MIN)
  expect(f.toasts.length).toBe(1)
  await f.clock.advance(1 * MIN)
  expect(f.toasts.length).toBe(2)
})

test('完了の通知が届いたタスクは見張りから外れ、知らせない', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(5 * MIN)
  await $.prompt.submit({ text: notification('b1'), origin: { kind: 'task-notification' } })
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
  await f.clock.advance(60 * MIN)
  expect(f.toasts).toEqual([])
})

test('通知と同じ形の文でも、人が打ったプロンプトではタスクを外さない', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await $.prompt.submit({ text: notification('b1'), origin: { kind: 'composer' } })
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
})

test('動き (プロンプト・tool 呼び出し) があれば数え直し、出していた status を消す', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  await $.tool.call({ tool: 'Bash', command: 'tail out' })
  expect(f.status.at(-1)).toBeUndefined()
  const shown = f.status.length
  await $.tool.call({ tool: 'Bash', command: 'tail out' })
  expect(f.status.length).toBe(shown) // 消すのは知らせを出していた後の最初の動きだけ (tool 呼び出しのたびに status を書かない)
  await f.clock.advance(19 * MIN)
  expect(f.toasts.length).toBe(1)
  await f.clock.advance(1 * MIN)
  expect(f.toasts.length).toBe(2)
})

test('メインのターンが走っている間は知らせない (ターンの中の待ちは tool-elapsed の領分)', async ($, on) => {
  const f = floor(on)
  await $.session.start({ cwd: '/w', surface: 'terminal', isInteractive: true })
  // @ts-ignore: 上と同じ
  await $.turn.start({ turnId: 't1' })
  await $.tool.call({ tool: 'Bash', command: 'make test', run_in_background: true })
  await f.clock.advance(30 * MIN)
  expect(f.toasts).toEqual([])
})

test('自分の背景タスクを待ってターンを終えた agent は、途中の通知が届いても見張る。終われば (名簿で completed) 外れる', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [REVIEW])
  // @ts-ignore: 上と同じ
  await $.turn.complete({ ...TURN, turnId: 's1', agentId: 'a1' })
  f.agents = [{ id: 'a1', status: 'waiting' }]
  await $.prompt.submit(INTERIM)
  await turnWith($, [])
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  f.agents = [{ id: 'a1', status: 'completed' }]
  await f.clock.advance(60 * MIN)
  expect(f.toasts.length).toBe(1)
})

for (const [name, dropped] of [['見張りから外れた後に', true], ['見張りから外れる前に', false]] as const) {
  test(`終わった agent に、${name} SendMessage で続きを頼むと、同じ id でも別の組に数え、また上限まで知らせて起こす`, { timeoutMs: 30_000 }, async ($, on) => {
    const f = floor(on)
    await launchAndIdle($, [REVIEW])
    // @ts-ignore: 上と同じ
    await $.tool.call({ ...MAKE_TEST, agentId: 'a1' })
    await f.clock.advance(60 * MIN)
    expect([f.toasts.length, f.woken.length]).toEqual([3, 1])
    if (dropped) {
      f.agents = [{ id: 'a1', status: 'completed' }]
      await f.clock.advance(1 * MIN)
      f.agents = [{ id: 'a1', status: 'running' }]
    }
    await turnWith($, [{ tool: 'SendMessage', to: 'a1', summary: 'continue the review', message: 'go on' }])
    await f.clock.advance(20 * MIN)
    expect([f.toasts.length, f.woken.length]).toEqual([4, 2])
    expect(f.woken[1]).toContain('- agent a1: 「SendMessage: continue the review」 (起動から 20 分。道具を呼んだ記録は無い)')
  })
}

test('agent が起こした背景タスクは表に入れず、それを待つ agent の側で知らせる。起こすプロンプトには、その agent が最後に始めた道具と、最後に背景で起こしたものを書く', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [REVIEW])
  // @ts-ignore: 上と同じ
  await $.tool.call({ ...MAKE_TEST, agentId: 'a1' })
  await f.clock.advance(5 * MIN)
  // @ts-ignore: 上と同じ
  await $.tool.call({ tool: 'Read', file_path: '/x', agentId: 'a1' })
  // @ts-ignore: 上と同じ
  await $.tool.call({ tool: 'SubagentHandback', message: 'done', agentId: 'a1' })
  f.agents = [{ id: 'a1', status: 'waiting' }]
  await f.clock.advance(20 * MIN)
  expect(f.toasts).toEqual(['🚨 背景タスクの完了待ちのまま 20 分動きがない: Agent: review (起動から 25 分)'])
  expect(f.woken[0]).toContain(
    '- agent a1: 「Agent: review」 (起動から 25 分。道具は全部返っていて、最後に始めたのは 20 分前の「Read」。最後に背景で起こしたのは 25 分前の「Bash: make test」)',
  )
})

for (const [name, how] of [['失敗した', 'File does not exist.'], ['{ deny } で拒否された', 'deny']] as const) {
  test(`agent の、${name}道具も、返ったと数える`, async ($, on) => {
    const f = floor(on)
    await launchAndIdle($, [REVIEW])
    f.fails = { tool: 'Read', how }
    // @ts-ignore: 上と同じ
    await $.tool.call({ tool: 'Read', file_path: '/x', agentId: 'a1' })
    await f.clock.advance(20 * MIN)
    expect(f.woken[0]).toContain('道具は全部返っていて、最後に始めたのは 20 分前の「Read」')
  })
}

test('名簿に無いときに外すのは agent だけ (Bash・Monitor・Workflow は、名簿に載らない)', async ($, on) => {
  const f = floor(on)
  f.agents = []
  await launchAndIdle($, [{ tool: 'Monitor', command: 'tail -f x.log', description: 'watch the log' }, { tool: 'Workflow', script: 'export const meta = …' }, MAKE_TEST])
  await f.clock.advance(20 * MIN)
  expect(f.toasts[0]).toContain('Monitor: watch the log (起動から 20 分)、Workflow: forge (起動から 20 分) ほか 1 件')
})

test('背景の agent のターンの始まりと終わりを、メインのターンと取り違えない', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  // @ts-ignore: 上と同じ
  await $.turn.start({ turnId: 's1', agentId: 'a2' })
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1) // メインは止まっている
  // @ts-ignore: 上と同じ
  await $.turn.start({ turnId: 't2' })
  // @ts-ignore: 上と同じ
  await $.turn.complete({ ...TURN, turnId: 's1', agentId: 'a2' })
  await f.clock.advance(60 * MIN)
  expect(f.toasts.length).toBe(1) // メインは走っている
})

test('長く走った道具の後は、終わった時から数える', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [REVIEW])
  f.duringTool = () => f.clock.advance(15 * MIN)
  // @ts-ignore: 上と同じ
  await $.tool.call({ tool: 'Bash', command: 'make test', agentId: 'a1' })
  await f.clock.advance(19 * MIN)
  expect(f.toasts).toEqual([])
  await f.clock.advance(1 * MIN)
  expect(f.toasts.length).toBe(1)
})

test('TaskStop で止めたタスクは見張りから外れる', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await $.tool.call({ tool: 'TaskStop', task_id: 'b1' })
  await f.clock.advance(60 * MIN)
  expect(f.toasts).toEqual([])
})

test('1 回目の知らせと一緒に、状態を確かめさせるプロンプトを 1 度だけ送る (2 回目・3 回目の知らせでは送らない)', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(19 * MIN)
  expect(f.woken).toEqual([])
  await f.clock.advance(1 * MIN)
  expect(f.woken.length).toBe(1)
  expect(f.woken[0]).toContain('[bg-watchdog]')
  expect(f.woken[0]).toContain('- shell b1: 「Bash: make test」 (起動から 20 分)')
  await f.clock.advance(100 * MIN)
  expect(f.toasts.length).toBe(3)
  expect(f.woken.length).toBe(1)
})

test('wake を切ると、知らせるだけで agent を起こさない', { options: { wake: false } }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken).toEqual([])
})

test('CI の結果を待つだけなら、知らせるだけで agent を起こさない', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [CI_WAIT])
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken).toEqual([])
})

test('起こすプロンプトに、背景 agent が始めてまだ返っていない道具の全部 (後から呼んだ道具が先に返っていても) と、最後に背景で起こしたものを、時刻と一緒に書く', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [REVIEW])
  // @ts-ignore: 上と同じ
  await $.tool.call({ tool: 'Monitor', command: 'tail -f x.log', description: 'watch the log', agentId: 'a1' })
  for (const command of ['make test', 'make lint']) {
    await f.clock.advance(5 * MIN)
    await new Promise<void>(started => {
      f.duringTool = () => {
        started()
        return new Promise(() => undefined)
      }
      // 返らない道具の呼び出しは、テストが終わるときに engine が失敗させる
      // @ts-ignore: 上と同じ
      $.tool.call({ tool: 'Bash', command, agentId: 'a1' }).catch(() => undefined)
    })
  }
  f.duringTool = async () => undefined
  // @ts-ignore: 上と同じ
  await $.tool.call({ tool: 'Read', file_path: '/x', agentId: 'a1' })
  await f.clock.advance(20 * MIN)
  expect(f.woken[0]).toContain(
    '- agent a1: 「Agent: review」 (起動から 30 分。始めてまだ返っていない道具は 25 分前の「Bash: make test」、20 分前の「Bash: make lint」。最後に背景で起こしたのは 30 分前の「Monitor: watch the log」)',
  )
})

test('無人の claude -p でも、知らせて起こす', async ($, on) => {
  const f = floor(on)
  // @ts-ignore: -p と SDK では surface が null
  await $.session.start({ cwd: '/w', surface: null, isInteractive: false })
  await turnWith($, [MAKE_TEST])
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken.length).toBe(1)
})

for (const waitingFor of ['permission prompt', 'input needed', 'dialog open']) {
  test(`画面が人の返事を待っている間 (${waitingFor}) は、知らせるだけで起こさない。返事の後の知らせで起こす`, { timeoutMs: 30_000 }, async ($, on) => {
    const f = floor(on)
    f.session = { status: 'waiting', waitingFor }
    await launchAndIdle($, [REVIEW])
    await f.clock.advance(20 * MIN)
    expect(f.toasts.length).toBe(1)
    expect(f.woken).toEqual([])
    f.session = { status: 'busy' }
    await f.clock.advance(20 * MIN)
    expect(f.toasts.length).toBe(2)
    expect(f.woken.length).toBe(1)
  })
}

test('session の状態を読めなければ、返事待ちではないとみなして起こす', async ($, on) => {
  const f = floor(on)
  f.session = null
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(1)
})

test('CI の待ちと手元のタスクが両方あれば起こす', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [CI_WAIT, MAKE_TEST])
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(1)
})

test('人がプロンプトを打った後、また 20 分止まれば、同じ組でももう 1 度起こす', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })
  await turnWith($, [])
  f.woken.length = 0
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(1)
})

test('人が来ないまま組が変わり続けても、起こすのは 3 回まで。人が打つとまた起こす', { timeoutMs: 60_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  for (let i = 1; i <= 5; i += 1) {
    await f.clock.advance(20 * MIN)
    await $.prompt.submit({ text: notification(`b${i}`), origin: { kind: 'task-notification' } })
    await turnWith($, [MAKE_TEST]) // 終わったタスクの代わりに、agent がもう 1 本起こした
  }
  expect(f.toasts.length).toBe(5)
  expect(f.woken.length).toBe(3)
  await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })
  await turnWith($, [])
  f.woken.length = 0
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(1)
})

for (const [name, alerts, alertKey, told, woken] of [
  ['まだ知らせていなければ、知らせて起こす', 0, '', 1, 1],
  ['同じ組に 3 回知らせていれば、もう知らせない', 3, 'b9', 0, 0],
] as const) {
  test(`前のバージョンの mod が書いた状態 (欄が足りない) を引き継ぐ: ${name}`, { timeoutMs: 30_000 }, async ($, on) => {
    const f = floor(on)
    let held: { value: unknown; version: number } = {
      value: { tasks: { b9: { id: 'b9', kind: 'shell', label: 'Bash: make test', startedAt: 0 } }, busy: false, lastActivityAt: 0, alertedAt: null, alerts, alertKey },
      version: 1,
    }
    // @ts-ignore: 今の型には足りない値を答える
    on('state.get', () => ({ value: held }))
    // @ts-ignore: 上と同じ
    on('state.set', (_$, e) => {
      if (e.ifVersion !== undefined && e.ifVersion !== held.version) return { value: { isSet: false, version: held.version } }
      held = { value: e.value, version: held.version + 1 }
      return { value: { isSet: true, version: held.version } }
    })
    await $.session.start({ cwd: '/w', surface: 'terminal', isInteractive: true }) // hot reload の後にも呼ばれる
    await f.clock.advance(20 * MIN)
    expect([f.toasts.length, f.woken.length]).toEqual([told, woken])
  })
}

test('知らせている間に agent が動けば起こさず、また 20 分止まったときに起こす', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  f.duringScript = async () => {
    f.duringScript = async () => undefined
    // @ts-ignore: 上と同じ
    await $.tool.call({ tool: 'Read', file_path: '/x', agentId: 'a2' })
  }
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken).toEqual([])
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(2)
  expect(f.woken.length).toBe(1)
})

test('返事待ちかを調べている間に人が打てば起こさない', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  f.duringInfo = async () => {
    f.duringInfo = async () => undefined
    await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })
  }
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken).toEqual([])
})

test('起こすプロンプトの返事が返らないうちに次の知らせが来ても、もう 1 度は送らない', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  f.duringSubmit = () => new Promise(() => undefined)
  await launchAndIdle($)
  await f.clock.advance(40 * MIN)
  expect(f.toasts.length).toBe(2)
  expect(f.woken.length).toBe(1)
})

test('起こすプロンプトを送る間に人が打てば、その後また 20 分止まったときに、同じ組でも起こす', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  f.duringSubmit = async () => {
    f.duringSubmit = async () => undefined
    await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })
  }
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  await turnWith($, [])
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(2)
})

test('tmux の script が起動できなくても起こす', async ($, on) => {
  const f = floor(on)
  f.duringScript = () => Promise.reject(new Error('no such file'))
  await launchAndIdle($)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.woken.length).toBe(1)
})

for (const [name, refuses, reason] of [
  ['断られた (人がターンを止めた後など)', 'the session was stopped', 'the session was stopped'],
  ['失敗した', new Error('gone'), 'HooksError'], // テストの engine は、投げた error を自分の文に包む
] as const) {
  test(`起こすプロンプトが${name}ら、理由を画面に 1 行残し、次の知らせで送り直す。送れたら、同じ組ではもう送らない`, { timeoutMs: 30_000 }, async ($, on) => {
    const f = floor(on)
    f.refuses = refuses
    await launchAndIdle($)
    await f.clock.advance(20 * MIN)
    expect(f.logs.length).toBe(1)
    expect(f.logs[0]).toContain(`agent を起こせなかった: ${reason}`)
    f.refuses = null
    await f.clock.advance(20 * MIN)
    expect(f.woken.length).toBe(1)
    await f.clock.advance(20 * MIN)
    expect(f.toasts.length).toBe(3)
    expect(f.woken.length).toBe(1)
  })
}

test('起こすプロンプトを断られても、人が来るまでに起こす回数の上限は、起こした分を数えたまま', { timeoutMs: 60_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  const another = async (done: string) => {
    await $.prompt.submit({ text: notification(done), origin: { kind: 'task-notification' } })
    await turnWith($, [MAKE_TEST])
  }
  for (const done of ['b1', 'b2']) {
    await f.clock.advance(20 * MIN)
    await another(done)
  }
  f.refuses = 'the session was stopped'
  await f.clock.advance(20 * MIN)
  f.refuses = null
  await f.clock.advance(20 * MIN)
  expect([f.logs.length, f.woken.length]).toEqual([1, 3])
  await another('b3')
  await f.clock.advance(20 * MIN)
  expect(f.woken.length).toBe(3)
})

test('時間切れで終わった Monitor は見張りから外れ、知らせない', async ($, on) => {
  const f = floor(on)
  await launchAndIdle($, [{ tool: 'Monitor', command: 'tail -f x.log', description: 'watch the log' }])
  const expired = '<task-notification>\n<task-id>m1</task-id>\n<event>[Monitor expired after 30m with no events delivered.]</event>\n</task-notification>'
  await $.prompt.submit({ text: expired, origin: { kind: 'task-notification' } })
  await turnWith($, [])
  await f.clock.advance(60 * MIN)
  expect(f.toasts).toEqual([])
})

test('thresholdMinutes で分数を変えられる', { options: { thresholdMinutes: 5 } }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(5 * MIN)
  expect(f.toasts.length).toBe(1)
  expect(f.toasts[0]).toContain('5 分動きがない')
})

test('同じタスクの組には 3 回まで知らせ、人がプロンプトを打つと、また知らせる', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(100 * MIN)
  expect(f.toasts.length).toBe(3)
  expect(f.toasts[2]).toContain('この組では最後の知らせ')
  await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(4)
})

test('人でないプロンプト (通知) では数え直さない: 知らせは 3 回で止まる', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(60 * MIN)
  expect(f.toasts.length).toBe(3)
  await $.prompt.submit(OTHER_DONE)
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
  await f.clock.advance(60 * MIN)
  expect(f.toasts.length).toBe(3)
})

// 型定義にある名簿の状態の全部と、終わったものか
const ENDED: Record<AgentStatus, boolean> = { pending: false, running: false, waiting: false, idle: false, completed: true, failed: true, killed: true }
for (const [status, ended] of Object.entries(ENDED)) {
  test(`名簿で ${status} の背景 agent は、${ended ? '通知が来なくても見張りから外れる' : '見張る'}`, async ($, on) => {
    const f = floor(on)
    await launchAndIdle($, [REVIEW])
    f.agents = [{ id: 'a1', status }]
    await f.clock.advance(20 * MIN)
    expect(f.toasts).toEqual(ended ? [] : [expect.stringContaining('Agent: review')])
  })
}

test('名簿を読んでいる間に起動した背景 agent は、その名簿に無くても見張る', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  f.agents = []
  await launchAndIdle($)
  f.duringList = async () => {
    f.duringList = async () => undefined
    await turnWith($, [REVIEW])
    f.agents = [{ id: 'a1', status: 'running' }]
  }
  await f.clock.advance(21 * MIN)
  expect(f.toasts).toEqual([expect.stringContaining('Agent: review')])
})

for (const [name, how] of [['失敗した', 'The user denied this tool call'], ['{ deny } で拒否された', 'deny']] as const) {
  test(`${name} TaskStop では見張りから外さない (タスクはまだ走っているかもしれない)`, async ($, on) => {
    const f = floor(on)
    await launchAndIdle($)
    f.fails = { tool: 'TaskStop', how }
    await $.tool.call({ tool: 'TaskStop', task_id: 'b1' })
    await f.clock.advance(20 * MIN)
    expect(f.toasts.length).toBe(1)
  })
}

async function launchAgentAndIdle($: Engine): Promise<void> {
  await $.session.start({ cwd: '/w', surface: 'terminal', isInteractive: true })
  // @ts-ignore: 上と同じ
  await $.turn.start({ turnId: 't1' })
  await $.tool.call({ tool: 'Agent', prompt: 'review', description: 'review', run_in_background: true })
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
}

test('名簿に無い (engine が落とした) 背景 agent も見張りから外れる', async ($, on) => {
  const f = floor(on)
  await launchAgentAndIdle($)
  f.agents = []
  await f.clock.advance(60 * MIN)
  expect(f.toasts).toEqual([])
})

test('名簿が読めないときは agent を落とさない (落とすと止まった agent を黙って見逃す)', async ($, on) => {
  const f = floor(on)
  await launchAgentAndIdle($)
  f.agents = null
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(1)
})

test('上限まで知らせた後でも、背景タスクの組が変われば数え直す', { timeoutMs: 30_000 }, async ($, on) => {
  const f = floor(on)
  await launchAndIdle($)
  await f.clock.advance(60 * MIN)
  expect(f.toasts.length).toBe(3)
  // 人のいない間に始まったターンの中で、別の背景 agent が増えた
  await $.prompt.submit(OTHER_DONE)
  // @ts-ignore: 上と同じ
  await $.turn.start({ turnId: 't3' })
  await $.tool.call({ tool: 'Agent', prompt: 'review', description: 'review', run_in_background: true })
  // @ts-ignore: 上と同じ
  await $.turn.complete(TURN)
  await f.clock.advance(20 * MIN)
  expect(f.toasts.length).toBe(4)
})

// 型定義にある入口の全部と、人が打ったものか
const BY_PERSON: Record<PromptOrigin['kind'], boolean> = {
  composer: true,
  bridge: true,
  'slack-ping': true,
  sdk: false,
  'task-notification': false,
  'scheduled-trigger': false,
  peer: false,
  'peer-send-message': false,
  'projects-relay': false,
  channel: false,
  coordinator: false,
  observer: false,
  'observer-activity': false,
  'auto-continuation': false,
  unclassified: false,
  plugin: false,
}
for (const [kind, person] of Object.entries(BY_PERSON)) {
  test(`${kind} のプロンプトの後は、知らせる回数と起こす回数を${person ? '数え直す' : '数え直さない'}`, { timeoutMs: 30_000 }, async ($, on) => {
    const f = floor(on)
    await launchAndIdle($)
    await f.clock.advance(60 * MIN)
    // @ts-ignore: 種類ごとの欄 (channel の server など) は省く
    await $.prompt.submit({ text: 'どう？', origin: { kind } })
    await turnWith($, [])
    await f.clock.advance(20 * MIN)
    expect(f.toasts.length).toBe(person ? 4 : 3)
    expect(f.woken.length).toBe(person ? 2 : 1)
  })
}

test('見張りが状態を書けなくても、プロンプト・ターン・道具は止まらない', async ($, on) => {
  const f = floor(on)
  // @ts-ignore: 値を返さずに断る
  on('state.set', () => ({ deny: 'read-only' }))
  // @ts-ignore: 上と同じ
  expect(await $.session.start({ cwd: '/w', surface: 'terminal', isInteractive: true })).toEqual({ cwd: '/w' })
  // @ts-ignore: 上と同じ
  expect((await $.prompt.submit({ text: 'どう？', origin: { kind: 'composer' } })).text).toBe('どう？')
  // @ts-ignore: 上と同じ
  expect(await $.turn.start({ turnId: 't1' })).toEqual({ turnId: 't1' })
  // @ts-ignore: 上と同じ
  expect((await $.tool.call(MAKE_TEST)).result.backgroundTaskId).toBe('b1')
  // @ts-ignore: 上と同じ
  expect(await $.turn.complete(TURN)).toEqual({ text: '' })
  await f.clock.advance(60 * MIN)
  expect(f.woken).toEqual([])
})
