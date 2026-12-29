module codexreview

go 1.25.0

require (
	atomicfile v0.0.0
	github.com/jiikko/dotfiles/src/testwait v0.0.0
	proctree v0.0.0
	safefs v0.0.0
	subproc v0.0.0
	userdirs v0.0.0
)

require golang.org/x/sys v0.47.0 // indirect

replace atomicfile => ../atomicfile

replace github.com/jiikko/dotfiles/src/testwait => ../testwait

replace proctree => ../proctree

replace safefs => ../safefs

replace subproc => ../subproc

replace userdirs => ../userdirs
