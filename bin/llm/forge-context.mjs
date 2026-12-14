import { execFileSync } from 'node:child_process'
import { closeSync, constants, fstatSync, lstatSync, openSync, readSync, realpathSync } from 'node:fs'
import { isAbsolute, posix, resolve, sep } from 'node:path'

const MAX_FILES = 60
const MAX_FILE_BYTES = 48 * 1024
const MAX_SOURCE_BYTES = 192 * 1024
const TEXT = /(?:\.(?:swift|go|[cm]?js|[cm]?ts|jsx|tsx|[ch]|cc|cpp|hpp|rs|py|rb|java|kt|sh|zsh|bash|css|scss|html|vue|svelte|md|rst|txt|json|toml|ya?ml|sql|xml)|(?:^|\/)(?:Makefile|Dockerfile|Gemfile))$/i
const SENSITIVE_PATH = /^(?:\.git|\.codex|\.claude|\.aws|\.ssh|\.gnupg|\.netrc|\.npmrc|\.env(?:[._-].*)?|auth\.json|credentials?(?:[._-].*)?|secrets?(?:[._-].*)?|id_(?:rsa|dsa|ecdsa|ed25519)(?:\..*)?)$/i
const CREDENTIAL_FILE = /\.(?:pem|key|p8|p12|pfx|kdbx|jks|keystore|gpg)$/i
const CONTROL = /[\x00-\x1f\x7f]/

export class ScopeError extends Error {}

export function resemblesSecret(text) {
  return /-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|\b(?:sk-[A-Za-z0-9_-]{24,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[A-Z0-9]{16}|xox[baprs]-[A-Za-z0-9-]{16,})\b/.test(text)
    || /\b(?:api[_-]?key|access[_-]?token|secret[_-]?key|password)\s*[:=]\s*["'][^"'\n]{16,}["']/i.test(text)
}

function isSensitive(path) {
  return path.split('/').some(part => SENSITIVE_PATH.test(part) || CREDENTIAL_FILE.test(part))
}

function selection(value) {
  if (!value || isAbsolute(value) || CONTROL.test(value) || value.includes('\\') || value.split('/').includes('..')) {
    throw new ScopeError('--path にリポジトリ内の相対パスを指定してください（.. や制御文字は不可）')
  }
  const normalized = posix.normalize(value).replace(/\/$/, '') || '.'
  if (isSensitive(normalized) || resemblesSecret(normalized)) {
    throw new ScopeError('資格情報やローカル状態を含む場所は指定できません')
  }
  return normalized
}

function git(cwd, args) {
  try {
    return execFileSync('git', args, {
      cwd, maxBuffer: 8 * 1024 * 1024, encoding: 'utf8',
      env: { ...process.env, GIT_OPTIONAL_LOCKS: '0' }, stdio: ['ignore', 'pipe', 'ignore'],
    })
  } catch {
    throw new ScopeError('現在の Git リポジトリの作業ツリーを調べられません')
  }
}

function readText(path) {
  let fd
  try {
    // lstat と open の間に最終要素が symlink や FIFO に替わっても辿らない。
    fd = openSync(path, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK)
    const info = fstatSync(fd)
    if (!info.isFile()) return null
    if (info.size > MAX_FILE_BYTES) throw new ScopeError('1ファイルの上限 48 KiB を超えています。範囲を絞ってください')
    const bytes = Buffer.alloc(MAX_FILE_BYTES + 1)
    let size = 0
    while (size < bytes.length) {
      const read = readSync(fd, bytes, size, bytes.length - size, null)
      if (read === 0) break
      size += read
    }
    if (size > MAX_FILE_BYTES) throw new ScopeError('1ファイルの上限 48 KiB を超えています。範囲を絞ってください')
    const data = bytes.subarray(0, size)
    if (data.includes(0)) return null
    try {
      return { text: new TextDecoder('utf-8', { fatal: true }).decode(data), size }
    } catch {
      return null
    }
  } catch (error) {
    if (error instanceof ScopeError) throw error
    throw new ScopeError('対象の読み取り中にファイルが変化したか、読み取れませんでした')
  } finally {
    if (fd !== undefined) closeSync(fd)
  }
}

export function collectSources(requested, cwd = process.cwd()) {
  const paths = [...new Set(requested.map(selection))]
  const repo = realpathSync(git(cwd, ['rev-parse', '--show-toplevel']).replace(/\n$/, ''))
  const entries = git(repo, ['--literal-pathspecs', 'ls-files', '--stage', '-z', '--', ...paths])
  const files = new Map()
  let excluded = 0
  let size = 0

  for (const entry of entries.split('\0').filter(Boolean)) {
    const tab = entry.indexOf('\t')
    const [mode, , stage] = entry.slice(0, tab).split(' ')
    const path = entry.slice(tab + 1)
    if (tab < 0 || CONTROL.test(path) || isSensitive(path) || resemblesSecret(path)
      || !TEXT.test(path) || stage !== '0' || !['100644', '100755'].includes(mode)) {
      excluded++
      continue
    }
    if (files.has(path)) continue
    const abs = resolve(repo, path)
    if (!abs.startsWith(repo + sep)) throw new ScopeError('リポジトリ外のファイルは送信できません')
    let regular
    try {
      regular = lstatSync(abs).isFile() && realpathSync(abs) === abs
    } catch {
      regular = false
    }
    if (!regular) {
      excluded++
      continue
    }
    const data = readText(abs)
    if (!data) {
      excluded++
      continue
    }
    if (resemblesSecret(data.text)) {
      throw new ScopeError('対象内に資格情報らしい文字列があり、Codex を起動しません')
    }
    size += data.size
    if (files.size >= MAX_FILES || size > MAX_SOURCE_BYTES) {
      throw new ScopeError('対象が上限（60ファイル・計192 KiB）を超えています。範囲を絞ってください')
    }
    files.set(path, data.text)
  }
  for (const path of paths) {
    const matched = [...files.keys()].some(file => path === '.' || file === path || file.startsWith(path + '/'))
    if (!matched) throw new ScopeError('指定した範囲に送信可能な追跡済みテキストファイルがありません')
  }
  return { repo, paths, files: [...files].map(([path, text]) => ({ path, text })), excluded, bytes: size }
}
