// 背景タスクの表と「知らせる時か」の判定・文面。$ に触らない純粋関数だけを置く (register.ts が配線する)。
import type { Call, Task, Watch } from '../types'

export const EMPTY: Watch = { tasks: {}, busy: false, lastActivityAt: 0, alertedAt: null, alerts: 0, alertKey: '', wakes: [] }

// 同じタスクの組に知らせる回数の上限。表に終わったタスクが残ったとき (通知の取りこぼし・意図して長く走らせる dev server)、
// 上限が無いと人のいない夜の間ずっと鳴り続ける。組が変わる (タスクが増える・減る) か、人がプロンプトを打つと数え直す
export const MAX_ALERTS = 3

// 人がプロンプトを打つまでに agent を起こす回数の上限。起こされた agent がタスクをやり直すと組が変わるので、上限が無いと、
// 同じ所で固まり直すタスクに、人のいない間ずっと 1 ターンずつ使い続ける
export const MAX_WAKES = 3

/** タスクの組。終わった agent に続きを頼むと、前と同じ id でまた走る。agent は起動の時刻も入れて、別の組に数える */
export const keyOf = (tasks: Record<string, Task>) =>
  Object.values(tasks)
    .map(t => (t.kind === 'agent' ? `${t.id}@${t.startedAt}` : t.id))
    .sort()
    .join(',')

/** 同じ組に何回知らせたか (組が変わっていれば 0) */
export const alertsFor = (w: Watch) => (w.alertKey === keyOf(w.tasks) ? w.alerts : 0)

// 通知の <status> のうち、タスクが終わったもの。これ以外 (Monitor の途中の出来事・不明な値) では表から消さない
// (消すと、まだ走っている背景タスクを見張りから外す。残す側の誤りは、MAX_ALERTS 回の知らせで止まる)
const TERMINAL = new Set(['completed', 'failed', 'killed', 'stopped', 'cancelled', 'error'])

// Monitor が時間切れなどで終わったときの通知には <status> が無い。式は Claude Code 自身が見分けに使うもの (2.1.358 の実行ファイルから写した)
const MONITOR_ENDED = /<event>\s*\[Monitor (?:stopped|timed out|expired)/

// CI の結果を見る道具が、コマンドを書く位置 (先頭・区切りの後・if や timeout の後) にあるか。
// 位置を問わないと、パスや引数に名前が出るだけの手元のタスク (`make test > tmp/ci-log/unit.log`) まで CI の待ちと読む。
// 語を足すときは、手元のタスクを CI の待ちと読まないかを先に見る: 読み違えると固まっても起こさない。CI の待ちを見落としても、1 ターン使うだけ
const CI_COMMAND =
  /(?:^|[;&\n{]|(?<!\w)\(|\b(?:do|then|if|until|timeout \S+)\b)\s*(?:[\w./~$"{}-]*\/)?(?:(?:ci-log|verify-agent-(?:push|performance))(?![\w/.-])|gh (?:(?:-R|--repo)[= ]\S+ )?(?:run|pr checks)\b)/

/** CI の結果を待つだけのタスクか。手元で走らせる検査の説明にも「CI」は出る (「CI と同じ検査を回す」) ので、説明では「待つ」も求める */
const waitsForCi = (command: string, description: string) =>
  CI_COMMAND.test(command) || (/\bCI\b|GitHub Actions/.test(description) && /待|\bwait/i.test(description))

const str = (v: unknown): string | undefined => (typeof v === 'string' && v !== '' ? v : undefined)

const MAX_LABEL = 200

/** 知らせと agent への文に出す、道具の呼び出しの 1 行。改行は空白にし、長いもの (agent への依頼文・複数行のコマンド) は切る */
export function labelOf(tool: string, input: Record<string, unknown>): string {
  const what = [input.description, input.command, input.prompt, input.summary, input.name, input.scriptPath].map(str).find(v => v !== undefined)
  const label = [...(what === undefined ? tool : `${tool}: ${what}`).replace(/\s+/g, ' ').trim()]
  return label.length > MAX_LABEL ? `${label.slice(0, MAX_LABEL).join('')}…` : label.join('')
}

/**
 * tool 呼び出しの結果から、起動した背景タスクを読む。起動していなければ null。
 * 形は 2.1.358 の実測: Bash は result.backgroundTaskId (時間の上限を超えて背景へ回されたときも同じ)、
 * Agent は result.status === 'async_launched' と result.agentId、Monitor と Workflow は result.taskId、
 * ターンを終えた agent (自分の背景タスクを待っているものも) に続きを頼んだ SendMessage は result.resumedAgentId
 * (前と同じ id でまた走る。ターンの途中の agent に送ったときは無い)
 */
export function launched(tool: string, input: Record<string, unknown>, result: unknown, nowMs: number): Task | null {
  if (result === null || typeof result !== 'object') return null
  const r = result as Record<string, unknown>
  const label = labelOf(tool, { name: r.workflowName, ...input }) // 台本を渡した Workflow の名前は、結果にだけ出る
  const ci = (tool === 'Bash' || tool === 'Monitor') && waitsForCi(str(input.command) ?? '', str(input.description) ?? '')
  const task = (id: string, kind: Task['kind']): Task => ({ id, kind, label, startedAt: nowMs, ci })
  const bgId = str(r.backgroundTaskId)
  if (bgId !== undefined) return task(bgId, tool === 'Bash' ? 'shell' : 'other')
  const agentId = str(r.agentId)
  if (tool === 'Agent' && r.status === 'async_launched' && agentId !== undefined) return task(agentId, 'agent')
  const resumedId = str(r.resumedAgentId)
  if (tool === 'SendMessage' && resumedId !== undefined) return task(resumedId, 'agent')
  if (tool !== 'Bash' && tool !== 'Agent') {
    // TaskCreate などの「タスク一覧」の taskId を拾わないよう、背景で走る道具だけに限る
    const taskId = str(r.taskId)
    if ((tool === 'Monitor' || tool === 'Workflow') && taskId !== undefined) return task(taskId, 'other')
  }
  return null
}

const withTask = (w: Watch, task: Task): Watch => ({ ...w, tasks: { ...w.tasks, [task.id]: task } })

/** 見張っている agent が道具を呼び始めたことを、表に書く */
export function began(w: Watch, agentId: string | undefined, callId: string, call: Call): Watch {
  const task = agentId === undefined ? undefined : w.tasks[agentId]
  return task === undefined ? w : withTask(w, { ...task, calls: { ...task.calls, [callId]: call }, last: call })
}

/** 見張っている agent の道具が返ったことを、表に書く。started は、その道具が背景で起こしたもの (無ければ null) */
export function returned(w: Watch, agentId: string | undefined, callId: string, started: Task | null): Watch {
  const task = agentId === undefined ? undefined : w.tasks[agentId]
  if (task === undefined) return w
  const calls = { ...task.calls }
  delete calls[callId]
  const background = started === null ? {} : { background: { label: started.label, at: started.startedAt } }
  return withTask(w, { ...task, calls, ...background })
}

/** 通知の本文 (<task-notification> の並び) から、終わったタスクの id を全部読む */
export function finishedIds(text: string): string[] {
  const ids: string[] = []
  for (const block of text.match(/<task-notification>[\s\S]*?<\/task-notification>/g) ?? []) {
    const id = block.match(/<task-id>\s*([^<\s]+)\s*<\/task-id>/)?.[1]
    const status = block.match(/<status>\s*([^<\s]+)\s*<\/status>/)?.[1]
    if (id !== undefined && ((status !== undefined && TERMINAL.has(status)) || MONITOR_ENDED.test(block))) ids.push(id)
  }
  return ids
}

/** 知らせる時か: 見張る背景タスクがあり、メインのターンが止まっていて、最後の動きからも最後の知らせからも閾値を過ぎた */
export function due(w: Watch, nowMs: number, thresholdMs: number): boolean {
  if (Object.keys(w.tasks).length === 0 || w.busy) return false
  if (nowMs - w.lastActivityAt < thresholdMs) return false
  if (alertsFor(w) >= MAX_ALERTS) return false
  return w.alertedAt === null || nowMs - w.alertedAt >= thresholdMs
}

/**
 * 知らせると同時に agent を起こすか。1 度起こした組では、組が変わるか人が打つまで起こさない (起こせなかった組は、次の知らせで試し直す)。
 * CI を待つだけなら、手元で確かめられることが無いので起こさない
 */
export const shouldWake = (w: Watch) =>
  w.wakes.length < MAX_WAKES && w.wakes.at(-1) !== keyOf(w.tasks) && Object.values(w.tasks).some(t => !t.ci)

export const minutes = (ms: number) => Math.max(0, Math.floor(ms / 60_000))

function listed(w: Watch, nowMs: number, max: number): string {
  const tasks = Object.values(w.tasks).sort((a, b) => a.startedAt - b.startedAt)
  const shown = tasks.slice(0, max).map(t => `${t.label} (起動から ${minutes(nowMs - t.startedAt)} 分)`)
  const rest = tasks.length - shown.length
  return rest > 0 ? `${shown.join('、')} ほか ${rest} 件` : shown.join('、')
}

/** w は知らせる直前の値 (alerts はまだ増やしていない) */
export function alertText(w: Watch, nowMs: number): string {
  const last = alertsFor(w) + 1 >= MAX_ALERTS ? ' (この組では最後の知らせ。プロンプトを打つか、背景タスクが増減すると、また知らせる)' : ''
  return `🚨 背景タスクの完了待ちのまま ${minutes(nowMs - w.lastActivityAt)} 分動きがない: ${listed(w, nowMs, 2)}${last}`
}

export function statusText(w: Watch, nowMs: number): string {
  return `🚨 背景待ち ${minutes(nowMs - w.lastActivityAt)} 分`
}

function howLong(t: Task, nowMs: number): string {
  const said = [`起動から ${minutes(nowMs - t.startedAt)} 分`]
  if (t.kind === 'agent') {
    const shown = (c: Call) => `${minutes(nowMs - c.at)} 分前の「${c.label}」`
    const open = Object.values(t.calls ?? {})
    if (open.length > 0) said.push(`始めてまだ返っていない道具は ${open.map(shown).join('、')}`)
    else said.push(t.last === undefined ? '道具を呼んだ記録は無い' : `道具は全部返っていて、最後に始めたのは ${shown(t.last)}`)
    if (t.background !== undefined) said.push(`最後に背景で起こしたのは ${shown(t.background)}`)
  }
  return said.join('。')
}

export function wakePrompt(w: Watch, nowMs: number): string {
  const tasks = Object.values(w.tasks)
    .sort((a, b) => a.startedAt - b.startedAt)
    .map(t => `- ${t.kind} ${t.id}: 「${t.label}」 (${howLong(t, nowMs)})`)
  return [
    `[bg-watchdog] 背景タスクの完了を待ったまま ${minutes(nowMs - w.lastActivityAt)} 分、このセッションに動きがない。終わったと分かっていない背景タスク:`,
    ...tasks,
    'それぞれが動いているかを、今 1 回だけ確かめる。出力ファイルの末尾と更新時刻、プロセスの CPU 時間と子プロセスを見る。',
    'agent は、挙げた道具のプロセスを見る (背景で起こしたものは、道具が返った後も走っている)。出力ファイルは symlink なので更新時刻は `stat -L` で見て、中身は読まない (会話の全記録で、文脈が溢れる)。',
    '「完了の通知が来るまで見に行かない」という規範の例外で、この 1 回で終える。待つための sleep や Monitor を足さない (完了の通知は今のまま届く)。',
    '- 進んでいる: 根拠を 1 行で書いて待ちに戻る',
    '- 止まっている・失敗している: 理由を調べて止め、頼まれている作業の続きへ戻る。何が起きたかを報告に書く。止めるのは上の一覧のものだけで、TaskStop を使う (`ps` で見えたほかのプロセスは止めない)',
    '- どちらか分からない: 止めずに、分からないと書く。終わるまで何も出力しないビルドやテストがあるので、更新が無いことだけを理由に止めない',
    'ユーザーが止めた作業は再開しない。ユーザーの返事を待っている質問があれば、最後に書き直す (この確認で画面の上へ流れるため)。',
  ].join('\n')
}
