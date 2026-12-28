// Package tmpclean は一時領域 (Claude Code の scratchpad と $TMPDIR の直下) を数え、ユーザーが承認した古いものだけを
// ゴミ箱へ移す CLI の本体。公開するのは Run (cmd/tmpclean の main はそれを呼ぶだけ) と、数えるだけの Count (glogx の doctor のタブ)。
//
// 判定 (生きている claude・使用中のパス・古さ) は外から推測するしかなく、完全には見分けられない
// (README の「検出しないもの」)。守りは層を重ね、最後の層をゴミ箱 (戻せる) にしている。
package tmpclean

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"safefs"
	"tmpclean/internal/runner"
)

// deps は外へ出る口と環境の値。production は prodDeps、テストは使い捨ての dir と fake の runner を入れる。
type deps struct {
	run         runner.Runner
	sessionRoot string // Claude Code の scratchpad の根 (/private/tmp/claude-<uid>)
	tmpDirEnv   string // $TMPDIR の生の値 (空 = 無い)
	trashRoot   string // ゴミ箱 (~/.Trash)
	// derivedDataRoot は Xcode の DerivedData の根 (~/Library/Developer/Xcode/DerivedData)
	derivedDataRoot string
	prefsRoot       string // ~/Library/Preferences (prefs の根)
	goneRoots       []goneRoot
	// worktreeRoots は worktrees を -root で指定しないときの根 (~/src・~/dotfiles)
	worktreeRoots []string
	// beforeRecheck は apply が 1 件ずつ判定し直す直前に呼ぶ (テストだけが、候補を作り直した後の変化を作るために入れる。production は nil)
	beforeRecheck func(path string)
	selfSID       string // 自分の CLAUDE_CODE_SESSION_ID
	selfPID       int    // 祖先をたどって自分の claude を探す起点
	now           func() time.Time
	// inner は safefs に渡す検査点の内側。production は safefs.ProductionGuard (テストのバイナリの中では拒否する)、
	// テストは safefs/sandbox。tmpclean 自身の検査 (根の中・深さちょうど) はこの外側に必ず被せる (trashGuard)
	inner safefs.Guard
	// strictRoots は根が本物の形か (/private/tmp/claude-<uid>・/private/var/folders/*/*/T) を検査するか。
	// テストだけが false にする (根を os.TempDir() 配下の使い捨て dir に向けるため)。CLI には差し替えの口を出さない
	strictRoots bool
}

func prodDeps() deps {
	home, _ := os.UserHomeDir()
	trash, derivedData, prefs := "", "", ""
	if home != "" {
		trash = filepath.Join(home, ".Trash")
		derivedData = filepath.Join(home, "Library/Developer/Xcode/DerivedData")
		prefs = filepath.Join(home, "Library/Preferences")
	}
	var wtRoots []string
	var gone []goneRoot
	if home != "" {
		wtRoots = []string{filepath.Join(home, "src"), filepath.Join(home, "dotfiles")}
		gone = prodGoneRoots(home)
	}
	return deps{
		run:             runner.Exec,
		sessionRoot:     fmt.Sprintf("/private/tmp/claude-%d", os.Getuid()),
		tmpDirEnv:       os.Getenv("TMPDIR"),
		trashRoot:       trash,
		derivedDataRoot: derivedData,
		prefsRoot:       prefs,
		goneRoots:       gone,
		worktreeRoots:   wtRoots,
		selfSID:         os.Getenv("CLAUDE_CODE_SESSION_ID"),
		selfPID:         os.Getpid(),
		now:             time.Now,
		inner:           safefs.ProductionGuard,
		strictRoots:     true,
	}
}
