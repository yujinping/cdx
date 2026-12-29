package kernel

import "embed"

//go:embed browsericons/*.svg
var browserIconFS embed.FS

var browserIconBrands = map[string]bool{
	"chrome":   true,
	"chromium": true,
	"safari":   true,
	"edge":     true,
	"firefox":  true,
	"arc":      true,
	"brave":    true,
	"opera":    true,
	"vivaldi":  true,
}

func BuiltinBrowserIcon(brand string) ([]byte, bool) {
	name := "generic"
	if browserIconBrands[brand] {
		name = brand
	}
	data, err := browserIconFS.ReadFile("browsericons/" + name + ".svg")
	if err != nil {
		return nil, false
	}
	return data, true
}
