module github.com/yujinping/cdx/desktop

go 1.27.4

tool github.com/vivaui/viva/cmd/viva

require (
	github.com/srwiley/oksvg v0.0.0-20221011165216-be6e8873101c
	github.com/srwiley/rasterx v0.0.0-20220730225603-2ab79fcdd4ef
	github.com/vivaui/viva v0.7.2
	github.com/yujinping/cdx v0.0.0
	golang.org/x/image v0.30.0
	golang.org/x/net v0.65.0
)

replace github.com/yujinping/cdx => ../

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/dsnet/compress v0.0.0-20171208185109-cc9eb1d7ad76 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)
