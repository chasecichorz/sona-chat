module git.stormux.org/storm/barnard

go 1.26.0

require (
	al.essio.dev/pkg/shellescape v1.6.0
	github.com/hraban/opus v0.0.0-20260708213942-bde8e4304501
	github.com/jfreymuth/oggvorbis v1.0.6
	github.com/kennygrant/sanitize v1.2.4
	github.com/mattn/go-runewidth v0.0.27
	github.com/mewkiz/flac v1.0.13
	github.com/nsf/termbox-go v1.1.1
	github.com/pelletier/go-toml/v2 v2.4.3
	golang.org/x/sys v0.51.0
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/icza/bitio v1.1.0 // indirect
	github.com/mewkiz/pkg v0.0.0-20250417130911-3f050ff8c56d // indirect
	github.com/mewpkg/term v0.0.0-20241026122259-37a80af23985 // indirect
	golang.org/x/net v0.57.0 // indirect
)

replace git.stormux.org/storm/barnard/gumble/go-openal => ./gumble/go-openal
