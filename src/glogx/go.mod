module glogx

go 1.26.0

require (
	github.com/charmbracelet/x/ansi v0.12.0
	github.com/fsnotify/fsnotify v1.10.1
	github.com/jiikko/dotfiles/src/testwait v0.0.0
	github.com/quasilyte/go-ruleguard/dsl v0.3.23
	github.com/rivo/uniseg v0.4.7
	golang.org/x/term v0.45.0
	tmpclean v0.0.0
)

require (
	charm.land/lipgloss/v2 v2.0.5 // indirect
	github.com/alecthomas/chroma/v2 v2.27.0 // indirect
	github.com/bits-and-blooms/bitset v1.24.6 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261229025949-248a43a2084f // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	howett.net/plist v1.0.1 // indirect
	proctree v0.0.0 // indirect
	userdirs v0.0.0 // indirect
)

require (
	atomicfile v0.0.0
	charm.land/bubbletea/v2 v2.4.2
	doctor v0.0.0
	github.com/charmbracelet/colorprofile v0.4.3
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/dlclark/regexp2/v2 v2.5.2 // indirect
	github.com/jiikko/dotfiles/src/ctxwait v0.0.0 // indirect
	github.com/jiikko/dotfiles/src/termsafe v0.0.0
	github.com/jiikko/dotfiles/src/tuikit v0.0.0
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.30 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/xo/terminfo v1.0.0 // indirect
	golang.org/x/sys v0.47.0
	mac-lan-manager v0.0.0
	ratelimit v0.0.0
	safefs v0.0.0 // indirect
	subproc v0.0.0
	treefiler v0.0.0
)

replace atomicfile => ../atomicfile

replace doctor => ../doctor

replace ratelimit => ../ratelimit

replace subproc => ../subproc

replace treefiler => ../treefiler

replace github.com/jiikko/dotfiles/src/termsafe => ../termsafe

replace github.com/jiikko/dotfiles/src/tuikit => ../tuikit

replace safefs => ../safefs

replace mac-lan-manager => ../mac-lan-manager

replace userdirs => ../userdirs

replace tmpclean => ../tmpclean

replace github.com/jiikko/dotfiles/src/testwait => ../testwait

replace proctree => ../proctree

replace github.com/jiikko/dotfiles/src/ctxwait => ../ctxwait

replace oplog => ../oplog

replace github.com/charmbracelet/colorprofile => ./third_party/colorprofile

require oplog v0.0.0
