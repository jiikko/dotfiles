package issues

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// issue ファイルを状態ディレクトリへ移す層 (viewer の n = 「次にやる」の目印)。
//
// 🚨 git mv を使わない: 実ファイルの移動だけを行い、index には触れない。git mv は移動を即座に
// stage するため、同じ repo で並行して作業しているセッションの pathspec なし commit に巻き込まれる
// (dotfiles の commit-with-pathspec ルールが記録している実害)。viewer は「置き場所を変えるだけ」
// に徹し、commit するかどうかは人が決める。
//
// 🚨 上書きしない: 同じ basename が 2 箇所にあるのは viewer が警告する異常 (spec 3 節の
// 「同じファイル名が 2 箇所にあったら警告する」) で、移動でそれを作らない。宛先があれば失敗させる。

// MoveToSubdir は issue を同じ issue ディレクトリ配下の subdir へ移す (subdir="" は直下へ戻す)。
// 戻り値は移動後の絶対パス (同一性キー。目印の付け外しではファイルが動かないので元の Path)。
// 🚨 失敗は「何も変わっていない」で返す (再実行できるように)。宛先の決定・group の拒否・同名の確認は
// 何にも触る前に済ませ、その後に失敗したら触ったものを戻す (同名の確認をバナーと目印を
// 外した後に置くと、失敗しても claim が黙って外れる)。next から出る経路は「目印を外す → 動かす →
// 動かした先でバナーを外す」の順で、バナーを外せなければファイルと目印を戻す。バナーを最後にするのは、
// 外した後の失敗でバナーを戻すと元の文言 (他のホストの署名かもしれない) を復元できないため。
// 「目印は外れたが Status はもう Next でない」半端を残すと、もう一度 n を押しても解除が skip され、古いバナーを
// UI から外す手段が無くなる。
// 残る既知の半端: 失敗の後の巻き戻しも失敗する二重失敗は "" とエラー (両方の理由) を返すが、目印・ファイルは
// 動いている。呼び出し側は失敗時に再スキャンするので一覧は正される。
//
// `next` だけは例外で、**直下にある issue にはファイルを動かさず symlink の目印を置く** (nextlink.go。
// rename すると本文の相対リンクが切れる)。目印の解除は symlink の削除。直下に無い issue
// (pending/ done/ に居るもの) は ../<base> が成立しないので従来どおり rename で next/ へ運ぶ。
// 旧運用でファイルそのものが next/ に居る issue の解除も従来どおり rename で直下へ戻す。
// 🚨 2 つのプロセス (2 つの glogx・glogx と scripts/issue_claim.sh) が同じ issue の解除と claim を同時に行う形は排他していない:
// 解除が本文を読んでから書くまでに相手が claim すると、「目印はあるがバナーは無い」が残りうる (再現はしていない)。
// その形は CI のバナーの検査 (tests/issues/test_next_claims_have_banner.sh) が落とすので、黙っては残らない
func MoveToSubdir(iss *Issue, subdir string) (string, error) {
	if iss == nil {
		return "", errors.New("移動対象がない")
	}
	if subdir == NextDirName && iss.Status == StatusNext {
		return iss.Path, nil // 既に目印つき (symlink でも旧運用の配置でも)
	}
	if subdir == NextDirName && isOpenPlacement(iss) {
		if err := placeNextLink(iss); err != nil {
			return "", err
		}
		// 目印とバナーは 1 組 (CI はバナーの無い claim を落とす)。書けなければ目印も戻す
		if err := writeClaimBanner(iss.Path); err != nil {
			if rerr := os.Remove(NextLinkPath(iss)); rerr != nil {
				return "", fmt.Errorf("担当者バナーを書けず、目印も戻せません: %w (戻し: %w)", err, rerr)
			}
			return "", fmt.Errorf("担当者バナーを書けないため claim を取り消しました: %w", err)
		}
		return iss.Path, nil
	}
	if subdir == "" && iss.NextLink != "" {
		// 順序は上の doc のとおり「目印を外す → バナーを外す (外せなければ目印を戻す)」。逆順だと、目印を外せない
		// (next/<base> が実ファイルに差し替わった・権限) ときにバナーだけが消えた claim が残る (CI のバナー検査が落ちる)
		removed, err := removeNextLink(iss)
		if err != nil {
			return "", fmt.Errorf("next の目印を外せないため担当者バナーも外していません: %w", err)
		}
		if err := clearClaimBanner(iss.Path); err != nil {
			if !removed {
				return "", fmt.Errorf("担当者バナーを外せません (next の目印は元から無かった): %w", err)
			}
			if rerr := placeNextLink(iss); rerr != nil {
				return "", fmt.Errorf("担当者バナーを外せず、目印も戻せません: %w (戻し: %w)", err, rerr)
			}
			return "", fmt.Errorf("担当者バナーを外せないため next の目印を戻しました: %w", err)
		}
		return iss.Path, nil
	}
	base := filepath.Base(iss.Rel)
	// group issue は epic の外へ出さない。subdir="" は group 直下へ戻すので、claim の解除
	// (next -> open) も group 内で完結する。宛先の器は ContainerDir が唯一の判定 (迷子も含む)
	if iss.GroupKind == GroupEpic && iss.GroupKey == "" {
		// Scan を通っていない手組みの Issue。進むと ContainerDir が issue ルートを返し、group の
		// issue を epic の外へ運び出す
		return "", errors.New("group issue に GroupKey が無い (Scan を通っていない Issue)")
	}
	destDir := iss.ContainerDir()
	if subdir != "" {
		destDir = filepath.Join(destDir, subdir)
	}
	dest := filepath.Join(destDir, base)
	// 宛先が決まった時点で分かる失敗 (group の拒否・同名) は、目印にもバナーにも触る前に返す
	if dest == iss.Path {
		return iss.Path, nil // 既にそこに居る (呼び出し側が「変化なし」と数える)
	}
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("%s には同名のファイルが既にあります", filepath.Join(subdir, base))
	}
	removedLink := ""
	if iss.NextLink != "" {
		// done/ pending/ へ運ぶときは目印を消す。残すと dangling になり、同じ base の issue が
		// 直下へ戻った瞬間に古い目印が再び成立して「誰も claim していない issue が Next として
		// 共有される」。規律だけに任せず、この経路では構造で消す
		removed, err := removeNextLink(iss)
		if err != nil {
			return "", fmt.Errorf("%s へ移す前に next の目印を外せません: %w", subdir, err)
		}
		if removed {
			removedLink = iss.NextLink // 戻すのは自分が消したものだけ (removeNextLink の doc)
		}
	}
	// undo は目印を戻す。移動の失敗で「目印だけ外れた」を残さない
	undo := func(cause error) error {
		if removedLink == "" {
			return cause
		}
		if err := os.Symlink("../"+filepath.Base(removedLink), removedLink); err != nil {
			return fmt.Errorf("%w (next の目印も戻せません: %w)", cause, err)
		}
		return cause
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", undo(err)
	}
	if err := renameNoReplace(iss.Path, dest); err != nil {
		return "", undo(err)
	}
	if iss.Status == StatusNext && subdir != NextDirName {
		// next から出る (pending / done / 旧運用の実ファイルを直下へ戻す)。バナーは動かした後に外す (上の doc)
		if err := clearClaimBanner(dest); err != nil {
			if rerr := renameNoReplace(dest, iss.Path); rerr != nil {
				return "", fmt.Errorf("担当者バナーを外せず、元の場所へも戻せません: %w (戻し: %w)", err, rerr)
			}
			return "", undo(fmt.Errorf("担当者バナーを外せないため移動していません: %w", err))
		}
	}
	// バナーは next にいる間だけの表示。入るときは動かした後に書く (出るときは上で先に外している)
	if subdir == NextDirName {
		if err := writeClaimBanner(dest); err != nil {
			if rerr := renameNoReplace(dest, iss.Path); rerr != nil {
				return "", fmt.Errorf("担当者バナーを書けず、元の場所へも戻せません: %w (戻し: %w)", err, rerr)
			}
			return "", fmt.Errorf("担当者バナーを書けないため claim を取り消しました: %w", err)
		}
	}
	return dest, nil
}

// placeNextLink は `<parent>/next/<base>` に `../<base>` を指す symlink を作る。既に何かあれば失敗
// (旧運用の実ファイル・別の symlink を黙って置き換えない。上の「上書きしない」と同じ理由)。
func placeNextLink(iss *Issue) error {
	link := NextLinkPath(iss)
	if _, err := os.Lstat(link); err == nil {
		return fmt.Errorf("%s には同名のエントリが既にあります", filepath.Join(NextDirName, filepath.Base(link)))
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	return os.Symlink("../"+filepath.Base(link), link)
}

// removeNextLink は目印 symlink を消す。🚨 消す直前に「今も ../<base> を指す symlink か」を
// 取り直す: NextLink は前回走査時の値で、その後 `git pull` で next/<base> が旧運用の実ファイルに
// 差し替わっていると os.Remove は実ファイルを消す (2026-09-05 に実測。直下に同名が
// 無ければ唯一のコピーが消える)。既に無ければ成功 (解除の意図は満たされている)。
// removed は実際に消したか: 既に無かったものを「消した」と数えると、失敗時の戻しが元から無かった目印を作る
// (2026-10-14 に確認: 他のホストが外した claim を、失敗した移動の戻しが復活させた)。
// 残る窓: 取り直しから os.Remove までの間に実ファイルへ差し替わると、それを消す (POSIX に「symlink のときだけ消す」口は無い)。
// 一時の名前へ rename して確かめる形は、戻すときに同じ窓を作るので採っていない。取り直しは git pull の差し替え (秒の単位で
// 前に起きる) を拾うためのもので、同じ瞬間に別のプロセスが書く形は再現していない。再提起するなら、その書き手と再現手順を添える
func removeNextLink(iss *Issue) (removed bool, err error) {
	link := iss.NextLink
	fi, err := os.Lstat(link)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		return false, fmt.Errorf("%s は目印 (symlink) ではなく実ファイルになっています。消しません", filepath.Join(NextDirName, filepath.Base(link)))
	}
	if target, err := os.Readlink(link); err != nil || target != "../"+filepath.Base(link) {
		return false, fmt.Errorf("%s は目印の形 (../<同名>) ではありません。消しません", filepath.Join(NextDirName, filepath.Base(link)))
	}
	if err := os.Remove(link); err != nil {
		return false, err
	}
	return true, nil
}

// renameNoReplace は宛先が無いときだけ移す (renameatx_np の RENAME_EXCL。macOS 専用)。MoveToSubdir の Stat は失敗を早く返すための
// 確認で、確かめてから移すまでの間に同名が現れたら、os.Rename は黙って置き換える。失敗したときの戻しも同じ理由でこれを通す。
// RENAME_EXCL を受け付けない FS (SMB など) では ENOTSUP で失敗する。issues/ はローカルの APFS に置く前提なので os.Rename に切り替えない
// (切り替えると置き換えの窓が戻る)。ネットワークの FS に置く repo で使うことになったら、Link + Remove の形を再評価する。
func renameNoReplace(from, to string) error {
	if err := unix.RenameatxNp(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_EXCL); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}
