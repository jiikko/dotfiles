package disk

import (
	"doctor/brewledger"
	"doctor/runner"

	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"safefs"

	"golang.org/x/sys/unix"
	"howett.net/plist"
)

// bootTime は kern.boottime。sysctl の文字列を sed で切る形 (sec と usec の取り違えで 1970 年になり
// 全件通過 / 全件棄却に化けた実例) を避け、構造体で受ける。失敗は error (呼び出し側が fail-closed)。
func bootTime() (time.Time, error) {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return time.Time{}, err
	}
	if tv.Sec <= 0 {
		return time.Time{}, fmt.Errorf("kern.boottime が不正: sec=%d", tv.Sec)
	}
	return time.Unix(tv.Sec, int64(tv.Usec)), nil
}

// processRunning は完全一致でプロセスの有無を見る (pgrep -x)。部分一致は `tor` が thermalmonitord に
// 当たった実例があるので使わない。pgrep 自体が失敗したら error (fail-closed: 「起動中かもしれない」)。
func processRunning(ctx context.Context, run runner.Runner, name string) (bool, error) {
	_, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "pgrep", "-x", name)
	if err != nil {
		return false, err
	}
	switch rc {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return false, fmt.Errorf("pgrep: exit %d: %s", rc, strings.TrimSpace(stderr))
}

// simDeviceUDIDs は現存デバイスの UDID。既定のデバイスセットに加え、Xcode Previews のセット
// (~/Library/Developer/Xcode/UserData/Previews/Simulator Devices) も見る: Previews のデバイスは既定セットに
// 出ないので、そこだけ見ると Preview 中の生きた作業領域を孤児にする。
// どちらかが失敗したら error (孤児判定を全件「孤児でない」に倒す)。
func simDeviceUDIDs(ctx context.Context, run runner.Runner, env Env) (map[string]bool, error) {
	set := map[string]bool{}
	if err := simDeviceUDIDsInto(ctx, run, nil, set); err != nil {
		return nil, err
	}
	dirs, err := simDeviceSetDirs(env)
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		if err := simDeviceUDIDsInto(ctx, run, []string{"--set", dir}, set); err != nil {
			return nil, fmt.Errorf("デバイスセット %s: %w", dir, err)
		}
	}
	return set, nil
}

// simDeviceSetDirs は既定セット以外の実在するデバイスセット。**列挙で持つ**: セットは増える
// (実測 2026-09-03: Xcode Previews に加え ~/Library/Developer/XCTestDevices と XCPGDevices が実在し、
// どちらも simctl --set が rc=0 で応答する)。名前を直書きすると新しいセットが増えるたびに、
// そこのデバイスの作業領域が孤児と判定される。
//
// 拾い方は ~/Library/Developer 直下の `*Devices` ディレクトリ + Xcode Previews の固定パス。
// 前者は「並列テストの clone (XCTestDevices)」「Playground (XCPGDevices)」を名前を知らずに拾える。
// ~/Library/Developer が読めない場合は error (fail-closed)。無視して空を返すと「セットが無い」と
// 同じ結果になり、そこに生きたデバイスがあっても孤児と判定してしまう — この関数が防いでいる
// 失敗モードそのものを、診断の痕跡を出さずに再現する (実測 2026-09-03:
// chmod 000 で dirs が黙って空になった)。ディレクトリが無い場合だけは正常 (Xcode 未使用)。
func simDeviceSetDirs(env Env) ([]string, error) {
	var dirs []string
	dev := filepath.Join(env.Home, "Library", "Developer")
	entries, err := os.ReadDir(dev)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("デバイスセットの置き場を読めない (%s): %w", dev, err)
	}
	for _, e := range entries {
		// symlink も辿る (DirEntry.IsDir は symlink に false を返す)
		p := filepath.Join(dev, e.Name())
		if !strings.HasSuffix(e.Name(), "Devices") {
			continue
		}
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			dirs = append(dirs, p)
		}
	}
	previews := filepath.Join(dev, "Xcode", "UserData", "Previews", "Simulator Devices")
	if fi, err := os.Stat(previews); err == nil && fi.IsDir() {
		dirs = append(dirs, previews)
	}
	sort.Strings(dirs) // 呼ぶ順を決定論にする (テストが argv を固定できる)
	return dirs, nil
}

func simDeviceUDIDsInto(ctx context.Context, run runner.Runner, setArgs []string, set map[string]bool) error {
	args := append([]string{"simctl"}, setArgs...)
	args = append(args, "list", "devices", "-j")
	out, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "xcrun", args...)
	if err != nil {
		return err
	}
	if rc != 0 {
		return fmt.Errorf("simctl list devices: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	var doc struct {
		Devices map[string][]struct {
			UDID string `json:"udid"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return fmt.Errorf("simctl の JSON を解釈できない: %w", err)
	}
	for _, list := range doc.Devices {
		for _, d := range list {
			set[strings.ToUpper(d.UDID)] = true
		}
	}
	return nil
}

var simDeviceDirRe = regexp.MustCompile(`com\.apple\.CoreSimulator\.SimDevice\.([0-9A-Fa-f-]{36})`)

// simRuntime は `xcrun simctl runtime list -j` の 1 件 (走査しない。サイズは simctl の申告値)。
type simRuntime struct {
	Identifier string
	Name       string
	SizeBytes  int64
	LastUsedAt time.Time
	Path       string
}

func simRuntimes(ctx context.Context, run runner.Runner) ([]simRuntime, error) {
	out, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "xcrun", "simctl", "runtime", "list", "-j")
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, fmt.Errorf("simctl runtime list: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	var doc map[string]struct {
		Identifier        string `json:"identifier"`
		RuntimeIdentifier string `json:"runtimeIdentifier"`
		Version           string `json:"version"`
		Build             string `json:"build"`
		SizeBytes         int64  `json:"sizeBytes"`
		LastUsedAt        string `json:"lastUsedAt"`
		Path              string `json:"path"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return nil, fmt.Errorf("simctl の JSON を解釈できない: %w", err)
	}
	rts := make([]simRuntime, 0, len(doc))
	for _, r := range doc {
		rt := simRuntime{Identifier: r.Identifier, SizeBytes: r.SizeBytes, Path: r.Path,
			Name: fmt.Sprintf("%s (%s %s)", r.RuntimeIdentifier, r.Version, r.Build)}
		if t, err := time.Parse(time.RFC3339, r.LastUsedAt); err == nil {
			rt.LastUsedAt = t
		}
		rts = append(rts, rt)
	}
	return rts, nil
}

// installedBundleIDs は AppDirs 配下を再帰して bundle (.app / .appex / .xpc / .plugin 等) の Info.plist から
// CFBundleIdentifier を集める。mdfind (Spotlight) は使わない: インデックス欠落で実在するアプリを「無い」と
// 答えた実例がある。
//
// 🚨 直下の .app だけを見ると偽陽性になる: `/Applications/Adobe Acrobat DC/
// Adobe Acrobat.app` のようにフォルダに入った app、app 内蔵の appex / XPC / LoginItems は別の bundle id で
// コンテナを持つ。走査は深さ上限つきで bundle の中にも入る。
// 走査できないディレクトリがあれば error (fail-closed: 孤児判定をしない)。存在しない dir は無視。
// 🚨 ctx の取り消しも必ず error で返す: 途中までの集合を返すと、まだ見ていないアプリのコンテナを孤児と判定する。
func installedBundleIDs(ctx context.Context, env Env) (map[string]bool, error) {
	ids := map[string]bool{}
	for _, dir := range env.AppDirs {
		if _, err := os.Stat(dir); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if err := collectBundleIDs(ctx, dir, 0, ids); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("bundle id を 1 つも取れなかった (Applications の走査が壊れている)")
	}
	return ids, nil
}

// bundleMaxDepth は bundle を探す深さの上限 (/Applications/Vendor/App.app/Contents/PlugIns/X.appex/... を拾える程度)。
const bundleMaxDepth = 8

// 🚨 **セットアップを 2 箇所に書かない**。この関数は collectBundleIDsCounted へ委譲する。
// 両方が `map[[2]uint64]struct{}{}` と `var visits int64` を独立に組み立てると、
// テストは Counted 側だけを呼ぶことになり、**production が通る側 (この関数) に
// 共有状態を入れる変異が doctor 全体で素通り**する (実験で確認済み。
// 走査の並行性と巡回検出が production 経路では機械的に未検査になる)。
// 委譲にすれば、Counted を検査するテストがそのまま production 経路を守る。
func collectBundleIDs(ctx context.Context, dir string, depth int, ids map[string]bool) error {
	_, err := collectBundleIDsCounted(ctx, dir, depth, ids)
	return err
}

// collectBundleIDsCounted は collectBundleIDs の実体で、「実際に降りたディレクトリ数」も返す。
// 巡回検出が効いているかを**壁時計でなく回数**で判定するために要る (avoid-wall-clock-assertions)。
//
// 🚨 **数え上げは呼び出しごとに持つ**。package 変数 (`atomic.Int64`) には
// 数えない。数えると、テストは `Store(0)` してから絶対値を見ることになり、「同 package に並行して
// 走る走査が無い」ことを暗黙に前提にするので、`t.Parallel()` を 1 つ足した瞬間に flaky になる
// (幅が 9 しかないので当たりやすい)。呼び出しごとに数えれば前提そのものが消える。
func collectBundleIDsCounted(ctx context.Context, dir string, depth int, ids map[string]bool) (int64, error) {
	var visits int64
	err := collectBundleIDsSeen(ctx, dir, depth, ids, map[[2]uint64]struct{}{}, &visits)
	return visits, err
}

// dirKey は (device, inode)。同じディレクトリを 2 度走査しないための鍵。
func dirKey(fi os.FileInfo) ([2]uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return [2]uint64{}, false
	}
	return [2]uint64{uint64(st.Dev), st.Ino}, true
}

// collectBundleIDsSeen は seen で巡回を止める。
//
// 🚨 **symlink を辿るなら巡回検出が要る**: `e.IsDir()` は symlink に false を返すので
// 「symlink を辿らない」= 循環しない、を副次的に保証する。symlink を辿るようにするなら、
// 循環防止をノーガードで捨ててはいけない。`bundleMaxDepth` は深さしか縛らず**幅は無制限**なので、
// 同じディレクトリを指す symlink を n 個並べると n^8 に膨らむ。実測 (2026-09-03、
// ユーザー書き込み可能な ~/Applications で成立): n=2 で 67ms / n=3 で 1.32s / n=4 は 8 秒でも
// 終わらない。
func collectBundleIDsSeen(ctx context.Context, dir string, depth int, ids map[string]bool, seen map[[2]uint64]struct{}, visits *int64) error {
	if depth > bundleMaxDepth {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if depth == 0 {
			return err // ルートが読めないのは fail-closed
		}
		return nil // bundle 内の読めない dir は無視 (判定は続ける)
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := filepath.Join(dir, e.Name())
		// e.IsDir() で絞らない: DirEntry.IsDir は symlink に false を返すので、symlink の .app が
		// 走査から落ちる。os.Stat で解決先を見る。解決先が AppDirs の外でも
		// bundle id は集める (集めすぎても「実在するアプリ」が増えるだけで、孤児の見落とし = 安全側)
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() {
			continue
		}
		if k, ok := dirKey(fi); ok {
			if _, dup := seen[k]; dup {
				continue // 既に走査した実体 (symlink の巡回・別名)。中身は同一なので読み直さない
			}
			seen[k] = struct{}{}
		}
		*visits++
		if isBundleName(e.Name()) {
			readBundleID(p, ids)
		}
		// 返る error は取り消しだけ (読めない dir は上で無視する)
		if err := collectBundleIDsSeen(ctx, p, depth+1, ids, seen, visits); err != nil {
			return err
		}
	}
	return nil
}

// bundleInfoPlistPaths は bundle 内で Info.plist が置かれうる場所 (実在する 3 形)。
//   - Contents/Info.plist          : 通常の macOS bundle
//   - Wrapper/*/Info.plist         : iOS-on-Mac (flat 配置。X.app/Wrapper/Y.app/Info.plist)
//   - Versions/*/Resources/Info.plist : framework (実機に 1Password の Electron Framework 等)
//
// Contents/ しか読まないと、後ろ 2 つの bundle id が集まらず、
// そのアプリのコンテナが孤児と判定される。
func readBundleID(bundle string, ids map[string]bool) {
	// 🚨 **bundle のパスを glob パターンに素で埋めない**。`MyApp [Beta].app` のように名前に
	// メタ文字が入ると `[Beta]` が文字クラスとして解釈され、そのアプリの bundle id が集まらない。
	// 結果は「拾いすぎ」(安全側) ではなく**拾わなすぎ**で、実在するアプリのコンテナが孤児候補に
	// 出る = 孤児の誤判定の再発 (実測 2026-09-03)。
	// 固定パスは Glob を通さず、可変部があるものだけ prefix を escape して Glob する。
	esc := escapeGlobMeta(bundle)
	paths := []string{filepath.Join(bundle, "Contents", "Info.plist")}
	for _, g := range []string{
		filepath.Join(esc, "Wrapper", "*", "Info.plist"),
		filepath.Join(esc, "Versions", "*", "Resources", "Info.plist"),
	} {
		matches, err := filepath.Glob(g)
		if err != nil {
			continue
		}
		paths = append(paths, matches...)
	}
	{
		for _, m := range paths {
			data, err := os.ReadFile(m)
			if err != nil {
				continue
			}
			var info struct {
				ID string `plist:"CFBundleIdentifier"`
			}
			if _, err := plist.Unmarshal(data, &info); err == nil && info.ID != "" {
				ids[info.ID] = true
			}
		}
	}
}

func isBundleName(name string) bool {
	for _, ext := range []string{".app", ".appex", ".xpc", ".plugin", ".bundle", ".framework", ".systemextension", ".driver"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// containerUUIDNameRe は bundle id ではなく UUID を名前に持つコンテナ (iOS-on-Mac アプリのデータ
// コンテナはこの形)。bundle id は `.com.apple.containermanagerd.metadata.plist` にしか無く、その
// plist は TCC で読めない (plutil が operation not permitted)。名前で突合する仕組みでは**構造的に
// 素通りする**ので、孤児判定をせず候補から外す (実在する /Applications/やくそく帳.app の
// データコンテナが RiskConfirm trash の候補に出てしまう)。
var containerUUIDNameRe = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)

// containerIsUndiagnosable は「名前から bundle id を決められないコンテナ」か。
func containerIsUndiagnosable(name string) bool { return containerUUIDNameRe.MatchString(name) }

// containerOwnedByInstalled は container の bundle id が実在するアプリ本体か、その配下 (拡張・ウィジェット。
// `<app id>.<ext>` の形) かを見る。
func containerOwnedByInstalled(id string, installed map[string]bool) bool {
	if installed[id] {
		return true
	}
	for app := range installed {
		if strings.HasPrefix(id, app+".") {
			return true
		}
	}
	return false
}

// brewFormulae は Homebrew の台帳 (doctor/brewledger。旧名・別名を含む)。
func brewFormulae(ctx context.Context, run runner.Runner) (map[string]bool, error) {
	return brewledger.Installed(ctx, run)
}

// brewPrefix は `brew --prefix` の実測値を返す。取れない / 空 / 絶対パスでない / 実在しないは
// すべて error にする (fail-closed)。ここを既定値 (/opt/homebrew) に fallback させると、
// Intel Mac や非標準 prefix の環境で「候補なし」という false green に化ける。
// goModcache は `go env GOMODCACHE` の実効値 (今の go が使う 1 世代)。
//
// 🚨 **`go clean -modcache` が消せるのはここだけ**。カタログの `~/go/*/pkg/mod` は複数世代に
// 当たるので、削除の範囲と走査の範囲を一致させるためにこの値で分ける。
// brewPrefix と同じ作法で、解決できない / 絶対パスでない / "/" は**エラーにして fail-closed**
// (解決できないまま「一致しない = 現行でない世代」と読むと、現役のキャッシュが削除候補に出る)。
func goModcache(ctx context.Context, run runner.Runner) (string, error) {
	out, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "go", "env", "GOMODCACHE")
	if err != nil {
		return "", err
	}
	if rc != 0 {
		return "", fmt.Errorf("go env GOMODCACHE: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return "", errors.New("go env GOMODCACHE が空を返した")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("go env GOMODCACHE が絶対パスでない: %s", p)
	}
	if filepath.Clean(p) == "/" {
		return "", errors.New("go env GOMODCACHE が / を返した")
	}
	return p, nil
}

// goModcacheInUse は、現行でない module キャッシュの世代 p (`~/go/<版>/pkg/mod` か `~/go/pkg/mod`) を
// goModcacheIdentity は Go の module キャッシュの置き場 p を、候補に入れるパスと実体の (dev, ino) に変える。
// p が無ければ ok=false。
//
// 🚨 symlink を解くのは親の dir だけで、末尾 (`pkg/mod`) は解かない。`go clean -modcache` は GOMODCACHE を
// os.RemoveAll するので、末尾が symlink なら消えるのはリンクだけになる。末尾まで解いて実体を候補にすると、
// リンクが消えた後の走査し直しで「実体の大きさを解放した」と数える。
// 同じ実体かはパスの文字列でなく (dev, ino) で比べる (大文字と小文字だけが違う symlink の先も同じ実体になる)。
func goModcacheIdentity(env Env, p string) (path string, key [2]uint64, ok bool, err error) {
	dir, err := canonicalPath(env, filepath.Dir(p))
	if err != nil {
		return "", key, false, err
	}
	path = filepath.Join(dir, filepath.Base(p))
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, key, false, nil
	}
	if err != nil {
		return "", key, false, err
	}
	key, ok = dirKey(fi)
	if !ok {
		return "", key, false, fmt.Errorf("実体の stat 情報を取れない: %s", path)
	}
	return path, key, true, nil
}

// 今も使う go があるかを返す。goenv は版ごとに GOPATH を `~/go/<版>` にするので、`<版>` が
// goenvRoot の `versions/` に在れば、その版へ切り替えたときに使う。`~/go/pkg/mod` は GOPATH を
// 設定しない go (goenv の system の版・goenv を通らない go) の置き場で、使う go の有無を決められないので使う側に数える。
//
// 🚨 版の名前は glob が当たった生のパスから取る (canonicalPath で symlink を解いた後だと、`~/go` が
// symlink のとき HOME からの相対が取れない)。stat が「無い」以外で失敗したら error (fail-closed)。
// 版の名前の形でない dir (GOPATH を `~/go/<名前>` に手で置いたもの) は、goenv の版ではないので使う側に数える。
func goModcacheInUse(env Env, goenvRoot, p string) (bool, error) {
	rel, err := filepath.Rel(filepath.Join(env.Home, "go"), p)
	if err != nil {
		return false, err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case len(parts) == 2 && parts[0] == "pkg" && parts[1] == "mod":
		return true, nil
	case len(parts) == 3 && parts[1] == "pkg" && parts[2] == "mod" && !goVersionNameRe.MatchString(parts[0]):
		return true, nil
	case len(parts) == 3 && parts[1] == "pkg" && parts[2] == "mod":
		fi, err := os.Stat(filepath.Join(goenvRoot, "versions", parts[0]))
		if err == nil {
			return fi.IsDir(), nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return false, fmt.Errorf("~/go/<版>/pkg/mod の形でない: %s", p)
}

// goVersionNameRe は goenv が入れる Go の版の名前 (1.26.0・1.22・1.22rc1・1.21beta2)。
var goVersionNameRe = regexp.MustCompile(`^[0-9]+\.[0-9]+(\.[0-9]+)?((rc|beta)[0-9]+)?$`)

func brewPrefix(ctx context.Context, run runner.Runner) (string, error) {
	out, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "brew", "--prefix")
	if err != nil {
		return "", err
	}
	if rc != 0 {
		return "", fmt.Errorf("brew --prefix: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	p := strings.TrimSpace(out)
	if p == "" {
		return "", errors.New("brew --prefix が空を返した")
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("brew --prefix が絶対パスでない: %s", p)
	}
	// "/" を弾く: expand の TrimRight で空に潰れ、$BREW_PREFIX/var/* が /var/* に化ける
	// (深さ 3 なので validateTarget の minDepth も素通りする)
	if filepath.Clean(p) == "/" {
		return "", errors.New("brew --prefix がルート (/) を返した")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("brew prefix を確認できない: %w", err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("brew prefix がディレクトリでない: %s", p)
	}
	return p, nil
}

// brewSharedVarDirs は formula の状態ではない brew prefix の var 直下の共有ディレクトリ。台帳に名前が無いのは
// 当然で、孤児判定の対象外 (db は現役 redis の dump 置き場だった)。
var brewSharedVarDirs = map[string]bool{"homebrew": true, "log": true, "cache": true, "run": true, "db": true, "www": true,
	"lib": true, "spool": true, "mail": true, "tmp": true, "lock": true, "state": true}

var brewWouldRemoveRe = regexp.MustCompile(`^Would remove: (/\S.*?) \(`)

// brewCleanupTargets は `brew cleanup --dry-run` の stdout から `Would remove: <path> (…)` の絶対パスを取る。
// 「Would remove Library/Homebrew/vendor/…」のような相対表記は brew の prefix 配下として解決する。
func brewCleanupTargets(ctx context.Context, run runner.Runner) ([]string, error) {
	out, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "brew", "cleanup", "--dry-run")
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		return nil, fmt.Errorf("brew cleanup --dry-run: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	// prefix は相対表記の行が出たときだけ要る。先に取ると brew --prefix の失敗で
	// 絶対パスの行まで巻き添えで落ちるので、遅延して解決する。
	prefix, prefixErr := "", error(nil)
	resolvePrefix := func() (string, error) {
		if prefix == "" && prefixErr == nil {
			prefix, prefixErr = brewPrefix(ctx, run)
		}
		return prefix, prefixErr
	}
	lines := strings.Split(out, "\n")
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		if m := brewWouldRemoveRe.FindStringSubmatch(line); m != nil {
			paths = append(paths, m[1])
			continue
		}
		rest, ok := strings.CutPrefix(line, "Would remove ")
		if !ok || strings.HasPrefix(rest, "/") {
			continue
		}
		// 相対表記は prefix 配下として解決する。prefix が取れないなら**黙って捨てない**
		// (捨てると「brew cleanup が消す対象は無い」という false green になる)
		pre, err := resolvePrefix()
		if err != nil {
			return nil, fmt.Errorf("brew cleanup の相対表記 %q を解決できず (brew --prefix): %w", strings.TrimSpace(rest), err)
		}
		paths = append(paths, filepath.Join(pre, strings.TrimSpace(rest)))
	}
	return paths, nil
}

// effectiveVMRoot は <TOOL>_ROOT の実効値。環境変数があればそれ。無ければ .zshrc の lazy loader と
// 同じ規則 (anyenv 側 ~/.anyenv/envs/<tool> があればそちら、無ければ ~/.<tool> へ fallback)。
// 「ディレクトリの存在」で判定しない: ~/.rbenv は同じ形で現役だった (実測)。
func effectiveVMRoot(env Env, tool string) (string, error) {
	p, err := effectiveVMRootPath(env, tool)
	if err != nil {
		return "", err
	}
	return canonicalPath(env, p)
}

// effectiveVMRootPath は、symlink を解く前の effectiveVMRoot。
func effectiveVMRootPath(env Env, tool string) (string, error) {
	if v := env.Getenv(strings.ToUpper(tool) + "_ROOT"); v != "" {
		got, err := canonicalPath(env, v)
		if err != nil {
			return "", err
		}
		// 🚨 **環境変数と anyenv 側が食い違うなら「診断できず」へ倒す**。
		// `_zshrc:15-31` のローダは既存の <TOOL>_ROOT を**見ずに** anyenv 側で上書き export する。
		// つまりこの機の真の規則は「anyenv 側が在ればそれが現役」で、環境変数を最優先する
		// ここの順序とは**逆**。`anyenv install <tool>` より前に起動した shell から glogx を
		// 起動すると古い値を継承するので、判定が反転して**現役の root が孤児として候補に出る**。
		// どちらが現役かを言い切れない以上、候補 0 件ではなく診断できずにする
		// (この分岐が無いと、反転したまま黙って削除候補に出る)。
		if env.Home != "" {
			anyenv := filepath.Join(env.Home, ".anyenv", "envs", tool)
			if fi, err := os.Stat(anyenv); err == nil && fi.IsDir() {
				if want, err := canonicalPath(env, anyenv); err == nil && want != got {
					return "", fmt.Errorf("%s_ROOT (%s) と anyenv 側 (%s) が食い違っています (孤児判定をしない)",
						strings.ToUpper(tool), got, want)
				}
			}
		}
		return absPath(env, v)
	}
	// ここから先は HOME を前提にする (fallback の 2 つとも HOME 配下)。
	// 空のまま filepath.Join に渡すと ".anyenv/envs/<tool>" や ".<tool>" という**相対パス**が
	// でき、比較が必ず外れて現役の root を孤児と判定する (実測 2026-09-03)。
	//
	// 🚨 この検査は canonicalPath の HOME 検査に対して**冗長** (相対パスはあちらでも弾かれるので、
	// 外しても変異テストは green のまま)。それでも残すのは、下の `os.Stat` を**相対パスのまま
	// cwd 基準で走らせないため**: cwd にたまたま `.anyenv/envs/<tool>` があると、無関係な
	// ディレクトリを見て分岐が変わる。冗長さを理由に外すなら、その stat の副作用を先に潰すこと
	if env.Home == "" {
		return "", fmt.Errorf("HOME が空なので %s_ROOT の実効値を決められません (診断できず)", strings.ToUpper(tool))
	}
	anyenv := filepath.Join(env.Home, ".anyenv", "envs", tool)
	if fi, err := os.Stat(anyenv); err == nil && fi.IsDir() {
		return absPath(env, anyenv)
	}
	return absPath(env, filepath.Join(env.Home, "."+tool))
}

// vmRootUses は実効の root (root。symlink を解く前の path) が、別の場所にある候補 (cand。canonicalPath を通した値) を使っているか。
// 見るのは、root までの path が候補を通るかと、root の直下・vmRootLinkDirs の直下の symlink が候補を通るか。
// それより深い symlink (versions/<バージョン>/bin など) は見ない: バージョンの中身まで歩くことになる。
//
// dir が無い・root の中の dir が循環しているのは symlink が無いのと同じ。ほかの理由で読めないときは error (使っていないとは言えない)。
//
// path は字で比べるので、同じ場所の別の綴り (/System/Volumes/Data/Users/…・濁点の合成の違い) と、環境変数の値の「<symlink>/..」は
// 見落とす。どれも手で書かないと現れない。実際の設定で現れたら、辿る途中の dir を os.SameFile で比べる形にする。
func vmRootUses(root, cand string) (bool, error) {
	if passesThrough(root, cand) {
		return true, nil
	}
	for _, sub := range vmRootLinkDirs {
		dir := filepath.Join(root, sub)
		ents, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || sub != "" && errors.Is(err, syscall.ELOOP) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, e := range ents {
			if e.Type()&fs.ModeSymlink != 0 && passesThrough(filepath.Join(dir, e.Name()), cand) {
				return true, nil
			}
		}
	}
	return false, nil
}

var vmRootLinkDirs = []string{"", "versions", "plugins", "shims", "bin"}

// passesThrough は、絶対パス p を開くまでに dir (かその中) を通るか。
// 🚨 EvalSymlinks の結果だけを見ない: 先の無い symlink で失敗し、dir の中の symlink を経て外へ出る形 (dir を消すと切れる) も見落とす。
func passesThrough(p, dir string) bool {
	cur, rest := "/", strings.Split(p, "/")
	for links := 0; len(rest) > 0; {
		cur, rest = filepath.Join(cur, rest[0]), rest[1:]
		if safefs.WithinFold(cur, dir) { // 大小を区別する volume で別の dir を中と読んでも、候補から外す向き
			return true
		}
		dest, err := os.Readlink(cur)
		if err != nil {
			continue // symlink でないか、無い
		}
		if links++; links > 40 { // 循環
			return false
		}
		rest = append(strings.Split(dest, "/"), rest...)
		if cur = filepath.Dir(cur); filepath.IsAbs(dest) {
			cur = "/"
		}
	}
	return false
}

// canonicalPath は比較用の正規化 (~ 展開 / 絶対化 / symlink 解決)。🚨 削除対象の決定には使わない
// (EvalSymlinks はリンク先を指す。ここは「同じ場所か」の比較にだけ使う)。環境変数が相対や ~ 付きでも
// 現役 root を孤児にしない。
//
// 🚨 **HOME が空なら error を返す**。空のまま展開すると `~/y` が `/y` に、相対パスが
// ルート直下に化ける (実測 2026-09-03: `canonicalPath(Env{Home:""}, "~/y")` が `/y` を返した)。
// これは `rm -rf $UNSET/` と同じ形で、比較専用の関数であっても**結果は孤児判定を通じて
// 削除候補に影響する**。展開に使う値が空なら候補 0 件ではなく診断できずへ倒す
// (`expand` の各変数と同じ規律。ユーザー要求 2026-09-03)。
func canonicalPath(env Env, p string) (string, error) {
	p, err := absPath(env, p)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r, nil
	}
	return p, nil
}

// absPath は ~ の展開と絶対化をする (symlink は解かず、.. は字の上で畳む)。
func absPath(env Env, p string) (string, error) {
	needsHome := strings.HasPrefix(p, "~/") || p == "~" || !filepath.IsAbs(p)
	if needsHome && env.Home == "" {
		return "", fmt.Errorf("HOME が空なので %q を解決できません (診断できず)", p)
	}
	if strings.HasPrefix(p, "~/") || p == "~" {
		p = env.Home + p[1:]
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(env.Home, p)
	}
	return filepath.Clean(p), nil
}

// appSupportRoot は `~/Library/Application Support` の展開値。
func appSupportRoot(env Env) (string, bool) {
	if env.Home == "" {
		return "", false
	}
	return filepath.Join(env.Home, "Library", "Application Support"), true
}

// appSupportChild は p を含むアプリのディレクトリ (`~/Library/Application Support/<App>`)。
// **深さを固定しない**: `<App>/Cache` も `<App>/Service Worker/CacheStorage` も同じ App に
// 属するので、Application Support 直下の最初の 1 段を返す。p がその配下でなければ false。
func appSupportChild(env Env, p string) (string, bool) {
	root, ok := appSupportRoot(env)
	if !ok {
		return "", false
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	seg := strings.Split(rel, string(filepath.Separator))[0]
	if seg == "" || seg == "." || seg == ".." {
		return "", false
	}
	return filepath.Join(root, seg), true
}

// chromiumProfileMarkers は「Chromium (Electron) のプロファイルディレクトリ」と認める目印。
// **全部揃うことを要求する** (1 つでは偶然の一致がありうる)。実測 2026-09-04: この機で
// `Cache` を持つ 6 アプリ (Slack / Dropbox / Docker Desktop / Electron / Multi-Video Player 2 種)
// すべてで 2 点とも在り、型 (Preferences = ファイル / Local Storage = ディレクトリ) も揃っていた。
//
// 🚨 **`Code Cache` は目印に使わない**。これは**削除対象そのもの**なので、
// 目印に混ぜると「消した瞬間にそのアプリが検出圏外へ落ちる」— アプリを再起動するまで
// `Cache` / `GPUCache` が候補から消え、「もう溜まっていない」ように見える。
// 目印は**消さないもの**から選ぶ。
//
// 🚨 実測の射程は「この機の 6 件」で、Chromium 一般の性質ではない。目印を持たない構成
// (Local Storage を使わないアプリ等) は検出しない = **候補にしない**側に外れる (安全側)。
var chromiumProfileMarkers = []struct {
	name string
	dir  bool
}{
	{"Preferences", false},
	{"Local Storage", true},
}

// isChromiumProfile は app が Chromium 由来のプロファイルか。
//
// 🚨 **Lstat で見て型まで確かめる** (Stat だと symlink を辿る)。目印を symlink で用意されると、
// 中身が別物のディレクトリを「Chromium のプロファイル」と誤認する。
func isChromiumProfile(app string) bool {
	if fi, err := os.Lstat(app); err != nil || !fi.IsDir() {
		return false
	}
	for _, m := range chromiumProfileMarkers {
		fi, err := os.Lstat(filepath.Join(app, m.name))
		if err != nil || fi.IsDir() != m.dir || fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// livenessProbes は「そのアプリが動いていれば開いているはず」のファイル。
//
// 🚨 **削除対象の内側にあるものを probe にしない**。
// 目印について「削除対象を目印に使わない」と決めたのと同じ理由で、probe も同じ規律に従う:
// `GPUCache/index` や `Cache/Cache_Data/index` を probe にすると、**1 回削除した時点で
// probe が消えて `appIsLive` が永久に true** になり、そのアプリのキャッシュが二度と
// 候補に出なくなる (方向は安全側だが、直した罠の鏡像)。
// ここに残した 2 つはどちらも削除対象の外にある。
//
// 実測 2026-09-04: 稼働中の Dropbox は `Local Storage/leveldb/LOCK` を開いており、
// 停止中の Slack は 0 件。`Cache/Cache_Data/index` は稼働中でも開かれていなかったので、
// 削除対象の内側であること以前に probe として当てにならない。
var livenessProbes = []string{
	filepath.Join("Local Storage", "leveldb", "LOCK"),
	"SingletonLock",
}

// appIsLive は app のプロファイルを使っているプロセスが居るか。
//
// 🚨 **プロセス名を一切見ない**。ディレクトリ名 = プロセス名の完全一致を先読みに
// 使わない。**その前提はこの機の実アプリで既に破れている** (実測):
// `/Applications/VLC Multi-Video Player.app` は CFBundleExecutable が `VLCMultiVideoPlayer` で、
// 置き場は `Multi-Video Player for Dropbox` / `Dropbox Multi-Video Player` / `Electron`。
// `pgrep -x "Multi-Video Player for Dropbox"` は走行中でも rc=1 を返し、その 1 は
// 「起動していない」と区別できない = **fail-open** だった。
//
// 🚨 先読みとして残すこともしない (2 周目)。ディレクトリ名が **ERE / オプションとして**
// `pgrep` に渡るため、実測 2026-09-04 で 2 つの実害が出た:
//   - `pgrep -x 'Foo['` は **rc=2** (正規表現として不正) → アプリ 1 つの名前のせいで
//     エントリ全体が「診断できず」になり、他のアプリの候補まで消える
//   - `pgrep -x -foo` は **rc=0** (`-f -o -o` とオプション解釈され、パターン無しで成功) →
//     lsof を引かずに恒久 live。`Drop.ox` のような名前は ERE の `.` で別アプリに当たる
//
// 判定を lsof 1 本に寄せると、この面は丸ごと消える。
//
// 🚨 **lsof の終了コードは判定に使えない**。実測 2026-09-04: 開いているプロセスが在れば
// rc=0、**無くても存在しないパスでも rc=1** で、混在時は出力が在っても rc=1。
// つまり rc からは「0 件」と「見に行けなかった」を区別できないので、判定は stdout の中身で行い、
// 実行そのものが失敗したとき (err) だけ error にして呼び出し側を fail-closed にする。
//
// 判定できないときは **live 扱い** (触らない側) に倒す: probe が 1 つも実在しないアプリは
// 「開いているはずのファイル」を持たないので、不在を証明できない。
func appIsLive(ctx context.Context, run runner.Runner, app string) (bool, error) {
	args := []string{"-t", "--"}
	for _, probe := range livenessProbes {
		p := filepath.Join(app, probe)
		if _, err := os.Lstat(p); err == nil {
			args = append(args, p)
		}
	}
	if len(args) == 2 { // probe が 1 つも無い = 不在を証明できない
		return true, nil
	}
	stdout, _, _, err := runner.WithTimeout(ctx, run, cmdTimeout, "lsof", args...)
	if err != nil {
		return false, fmt.Errorf("lsof を実行できず: %w", err)
	}
	return strings.TrimSpace(stdout) != "", nil
}

// liveTextPaths は起動中のプロセスが実行ファイル・読み込み済みのライブラリとして掴んでいるパス
// (lsof の txt) を返す。
//
// 🚨 プロセス名 (pgrep) では判定しない。DerivedData から起動するアプリの名前はプロジェクトごとに違い、
// カタログに並べられない。実行ファイルのパス (ps の comm) だけでもなく txt を見るのは、本体が別の場所にあって
// DerivedData の framework / dylib だけを読み込んでいるプロセス (テストのホスト等) も拾うため。
// 実測 2026-10-22 (lsof 4.91): `lsof -nP -d txt -Fn` は 26,428 行 (`-Fni` は inode の行が足されて 39,477 行 / 0.19 秒) / 0.28 秒、stderr は空、rc=0。
// 起動中の Obaket の Debug ビルドが、本体と Obaket.debug.dylib の 2 行で当たった。
// 一般ユーザーの lsof が見えるのは自分のプロセスだけだが、DerivedData は本人のものなので足りる。
// rc が 0 でない・パスが 1 件も無いときは error にする (fail-closed: 「掴んでいるかもしれない」)。
func liveTextPaths(ctx context.Context, run runner.Runner) ([]heldFile, error) {
	stdout, stderr, rc, err := runner.WithTimeout(ctx, run, cmdTimeout, "lsof", "-nP", "-d", "txt", "-Fni")
	if err != nil {
		return nil, fmt.Errorf("lsof を実行できず: %w", err)
	}
	if rc != 0 {
		return nil, fmt.Errorf("lsof: exit %d: %s", rc, strings.TrimSpace(stderr))
	}
	// -F の出力はファイルごとに f → i → n の順 (実測 2026-10-22: txt の 12,946 件すべてに i があり、n より前)。
	// f で区切り直すので、i の無いファイルの n が前のファイルの inode を引き継ぐことはない
	var out []heldFile
	var cur heldFile
	for _, line := range strings.Split(stdout, "\n") {
		switch {
		case strings.HasPrefix(line, "f"), strings.HasPrefix(line, "p"):
			cur = heldFile{}
		case strings.HasPrefix(line, "i"):
			if v, err := strconv.ParseUint(line[1:], 10, 64); err == nil {
				cur.ino, cur.hasIno = v, true
			}
		case strings.HasPrefix(line, "n") && filepath.IsAbs(line[1:]):
			cur.path = unescapeLsofName(line[1:])
			out = append(out, cur)
		}
	}
	if len(out) == 0 {
		// lsof 自身と呼び出し元の実行ファイルが必ず出るので、0 件は出力の形が想定と違う
		return nil, errors.New("lsof の出力に txt のパスが 1 件も無い")
	}
	return out, nil
}

// heldFile は lsof の txt の 1 件 (名前と inode)。
type heldFile struct {
	path   string
	ino    uint64
	hasIno bool
}

// unescapeLsofName は lsof が名前に施すエスケープを戻す。
//
// 🚨 戻さずに比べると guard が外れる (fail-open)。実測 2026-10-22 (lsof 4.91): locale (LANG / LC_*) の無い環境では
// 非 ASCII を `\xNN` で出す (ja_JP.UTF-8 では原文のまま)。glogx は locale を持たない環境 (launchd・`env -i`) からも
// 起動されうる。locale を渡して起動する形にしないのは、locale があっても印字不能と判定された文字は `\xNN` で出るため (man lsof の OUTPUT 節)。
// `\` そのものは `\\`、タブは `\t` で出る (同日に実測)。
// 戻さないもの: 他の制御文字の `^X` 形式。`^` そのものはエスケープされないので区別できない (その名前の
// プロジェクトは照合が外れる)。
func unescapeLsofName(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	simple := map[byte]byte{'\\': '\\', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		if c, ok := simple[s[i+1]]; ok {
			b.WriteByte(c)
			i++
			continue
		}
		if s[i+1] == 'x' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// pathHeldUnder は dir の配下にある Mach-O (実行ファイル・dylib・framework の本体) を、txt のどれかが指しているか。
//
// 🚨 txt に出たパスを全部数えない。txt には mmap したデータファイルも出るので、起動していないアプリの
// リソースを他のプロセスが掴んでいるだけで止まる。実測 2026-10-22: NotificationCenter が、通知を出した
// Chromium のバンドルの `InfoPlist.strings` を 9/17 の起動から掴み続けていた (Chromium は動いていない)。
// 数えると、そのアプリのビルドは NotificationCenter が再起動するまで消せない。
// DerivedData から起動したアプリは自分の実行ファイルを必ず txt に持つので、Mach-O だけに絞っても本体は取りこぼさない。
//
// 🚨 dir は canonicalPath を通してから渡す。lsof は symlink を解決した実パスを出すので、
// 片側だけ解決すると外れる (/var → /private/var のような system の symlink。DerivedData そのものを symlink にした
// 構成は、親に symlink を挟む候補を validateTarget が拒否するので、もともと候補にならない)。
// 大文字小文字は無視する (APFS の既定は case-insensitive。excludedRootFor と同じく、余分に守る側へ倒す)。
func pathHeldUnder(dir string, txt []heldFile) bool {
	prefix := strings.ToLower(dir) + "/"
	for _, h := range txt {
		if strings.HasPrefix(strings.ToLower(h.path), prefix) && machOOrUnknown(h) {
			return true
		}
	}
	return false
}

// machOMagics は Mach-O と universal binary の先頭 4 バイト (big endian で読んだ値)。実測 2026-10-22: DerivedData の
// 実行ファイルと .debug.dylib は cffaedfe、/bin/ls と /usr/lib/dyld は cafebabe、Assets.car は 424f4d53 ("BOMS")。
// cafebabe は Java の class ファイルとも同じ値だが、使用中と読む側 (守る側) に倒れるので区別しない。
// fat64 (cafebabf) の実行ファイルはカーネルが exec を拒否する (実測 2026-10-22: rc=126) が、dylib として読み込まれるかは未確認なので含める。
var machOMagics = map[uint32]bool{
	0xfeedface: true, 0xcefaedfe: true, 0xfeedfacf: true, 0xcffaedfe: true,
	0xcafebabe: true, 0xbebafeca: true, 0xcafebabf: true, 0xbfbafeca: true,
}

// machOOrUnknown は h が Mach-O か、掴まれているファイルの中身を読めず判定できないとき true
// (fail-closed: 「使用中かもしれない」)。
//
// 🚨 名前だけで開いて読まない。lsof が出すのは vnode に最後に付いた名前で、そのファイルが消された後に同じ名前で
// 別のファイルが作られると、名前で開いたものは掴まれているファイルではない。実測 2026-10-22: 起動中の実行ファイルを
// `mv s s.old` → `rm s.old` → `printf hello > s.old` すると、lsof は消えた vnode を `s.old` (古い inode) で出し続けた。
// 開いた後の inode が lsof の inode と違えば、掴まれているファイルは読めないので true にする。
// 消されたファイル (開けない) も同じ。ビルドし直しで実行ファイルが消されても、起動中のアプリは配下を遅延して読み込む。
func machOOrUnknown(h heldFile) bool {
	if !h.hasIno {
		return true
	}
	// 通常ファイルでないもの (FIFO 等) は開くと止まりうるので、開かずに判定できない側へ倒す
	if fi, err := os.Stat(h.path); err != nil || !fi.Mode().IsRegular() {
		return true
	}
	f, err := os.Open(h.path)
	if err != nil {
		return true
	}
	defer func() { _ = f.Close() }()
	// 開いた後の fstat で比べる (Stat から Open までの間の差し替えも拾う)
	fi, err := f.Stat()
	if err != nil {
		return true
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || st.Ino != h.ino {
		return true
	}
	var b [4]byte
	if _, err := io.ReadFull(f, b[:]); err != nil {
		// 4 バイトに満たない (EOF) なら Mach-O ではない。それ以外の読み取りの失敗は判定できない
		return !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF)
	}
	return machOMagics[binary.BigEndian.Uint32(b[:])]
}

// excludedRootFor は p が踏み込んでいる除外ルート (無ければ空文字)。
//
// 🚨 **比較は展開・正規化した絶対パスで行う**。`excludedRoots` はテンプレート (`~/...`) なので、
// 文字列のまま比べると必ず外れる。HOME が空なら判定できない = error (fail-closed)。
// 🚨 **正規化結果をキャッシュしない** (据え置き判断、2026-09-08)。
// path 1 本ごとに 10 root すべてを `EvalSymlinks` し直すのは確かに重いが、これは
// **破壊的操作のガード**の一部で、`_claude/rules/sandbox-real-destructive-test-apis.md` の
// 「実行の直前に取り直した値で判定する」に真っ向から当たる。キャッシュは
// **検査と実行のあいだの TOCTOU の窓を広げる** (symlink を差し替えれば除外を外せる)。
// 🚨 **経路は 1 本しかない**。この関数の非テスト呼び出しは `scan.go:sizePaths` だけで、
// `delete.go` は一度も呼ばない — が、`planDelete` が**削除の直前に `Scan` を回し直す**
// (`fresh := Scan(...)`) ので、**この関数がそのまま破壊的操作の直前判定になる**。
// 「delete.go から呼ばれていない = 走査専用だからキャッシュして安全」と読まないこと (正反対)。
// 速くしたいなら呼び出し元を識別する引数を足して「走査だけキャッシュ・削除は取り直す」形に
// する必要がある。そこまでやる需要が出るまで据え置く。
func excludedRootFor(env Env, p string) (string, error) {
	target, err := canonicalPath(env, p)
	if err != nil {
		return "", err
	}
	for _, ex := range excludedRoots {
		root, err := canonicalPath(env, ex)
		if err != nil {
			return "", err
		}
		// 🚨 大文字小文字を無視して比べる。APFS の既定は case-insensitive なので
		// `~/downloads/x` と `~/Downloads/x` は同じファイル。厳密比較だと除外が外れる。
		// case-sensitive なボリュームでは「余分に除外する」側に倒れる (安全側)
		if strings.EqualFold(target, root) || strings.HasPrefix(strings.ToLower(target), strings.ToLower(root)+string(filepath.Separator)) {
			return ex, nil
		}
	}
	return "", nil
}
