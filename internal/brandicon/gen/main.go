// Command gen 把 internal/brandicon 的几何常量渲染成 public/ 下的图标资源。
//
//	go run ./internal/brandicon/gen -out public
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/yujinping/cdx/internal/brandicon"
)

func main() {
	out := flag.String("out", "public", "输出目录")
	flag.Parse()

	targets := []struct {
		name string
		size int
		fill float64
	}{
		{"icon-192.png", 192, brandicon.FillAny},
		{"icon-512.png", 512, brandicon.FillAny},
		{"apple-touch-icon-180.png", 180, brandicon.FillAny},
		{"icon-maskable-512.png", 512, brandicon.FillMaskable},
	}
	for _, t := range targets {
		path := filepath.Join(*out, t.name)
		f, err := os.Create(path)
		if err != nil {
			log.Fatalf("%s: %v", path, err)
		}
		if err := brandicon.Encode(f, t.size, t.fill); err != nil {
			f.Close()
			log.Fatalf("%s: %v", path, err)
		}
		if err := f.Close(); err != nil {
			log.Fatalf("%s: %v", path, err)
		}
		log.Printf("wrote %s (%dx%d)", path, t.size, t.size)
	}
}
