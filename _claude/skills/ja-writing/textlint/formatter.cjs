// textlint の整形 (bin/ja-textlint が、出力の形を指定しないときに渡す)。
// 避ける語と表示されない太字を先に並べ、文の長さは最後にファイルごとの 1 行へまとめる。残りの見た目は textlint の stylish に任せる。
//
// 1 件ずつの行を消すだけで、件数は必ず出す: 消したことが分からないと「文の長さの指摘は無い」と読まれる。
// 🚨 stylish は textlint の内部のファイルなので、textlint を上げたら場所が変わりうる (変わると textlint が整形を読めずに失敗し、tests/bin/test_ja_textlint.sh が落ちる)。
"use strict";
const fs = require("node:fs");
const { createRequire } = require("node:module");

const FIRST = new Set(["ja-ai-vocabulary", "ja-bold-not-rendered"]);
const LENGTH = "ja-technical-writing/sentence-length";

// この整形は node_modules の外にあるので、起動した textlint の場所から辿る
const fromTextlint = createRequire(fs.realpathSync(process.argv[1]));
const stylish = createRequire(fromTextlint.resolve("@textlint/linter-formatter"))("./formatters/stylish.js").default;

module.exports = function format(results, options) {
  const isLong = (m) => m.ruleId === LENGTH;
  const kept = results.map((r) => {
    const rest = r.messages.filter((m) => !isLong(m));
    return { ...r, messages: [...rest.filter((m) => FIRST.has(m.ruleId)), ...rest.filter((m) => !FIRST.has(m.ruleId))] };
  });
  const long = results.map((r) => ({ path: r.filePath, at: r.messages.filter(isLong).map((m) => m.line) })).filter((x) => x.at.length > 0);
  if (long.length === 0) return stylish(kept, options);
  const total = long.reduce((n, x) => n + x.at.length, 0);
  return (
    stylish(kept, options) +
    `\n長い文 (${LENGTH}) は上の件数に入れていない: ${total} 件。1 件ずつ見るには -f stylish\n` +
    long.map((x) => `  ${x.path}: ${x.at.length} 件 (行 ${[...new Set(x.at)].join(", ")})\n`).join("")
  );
};
