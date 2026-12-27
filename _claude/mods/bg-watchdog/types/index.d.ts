/** agent が始めた道具と、始めた時刻 */
export type Call = { label: string; at: number }

/**
 * 終わったと分かっていない背景タスク 1 つ。id は shell なら backgroundTaskId、agent なら agentId。
 * ci: CI の結果を待つだけのタスク (人には知らせるが、agent を起こす理由にはしない)。
 * calls: agent が始めて、まだ返っていない道具 (鍵は tool_use_id)。last: agent が最後に始めた道具。
 * background: agent が最後に背景で起こしたもの (終わりの通知は agent にだけ届くので、終わっていることもある)
 */
export type Task = {
  id: string
  kind: 'shell' | 'agent' | 'other'
  label: string
  startedAt: number
  ci: boolean
  calls?: Record<string, Call>
  last?: Call
  background?: Call
}

/**
 * busy: メインのターンが走っている (走っている間はターンの中の見張り = tool-elapsed の領分なので知らせない)。
 * lastActivityAt: 最後にプロンプト・ターン・tool 呼び出しが起きた時刻。alertedAt: この待ちの中で最後に知らせた時刻
 */
export type Watch = {
  tasks: Record<string, Task>
  busy: boolean
  lastActivityAt: number
  alertedAt: number | null
  /** alertKey (表のタスクの組 = keyOf) に対して何回知らせたか。組が変わるか、人がプロンプトを打つと数え直す */
  alerts: number
  alertKey: string
  /** 人が最後にプロンプトを打ってから agent を起こしたときの組 (keyOf) を、起こした順に */
  wakes: string[]
}

declare module 'claude-code' {
  interface PluginState {
    'bg-watchdog': { watch: Watch }
  }
}
