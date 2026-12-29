module github.com/yujinping/cdx/desktop

go 1.27.4

tool github.com/vivaui/viva/cmd/viva

require (
	github.com/vivaui/viva v0.7.2
	github.com/yujinping/cdx v0.0.0
)

replace github.com/yujinping/cdx => ../

require (
	github.com/dsnet/compress v0.0.0-20171208185109-cc9eb1d7ad76 // indirect
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	golang.org/x/sys v0.50.0 // indirect
)
