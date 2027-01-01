// Command models builds the pinned upstream TinyASR shared library, outside the source tree.
package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

//go:embed objects.json
var objects []byte

const commit = "82df8aaa266baacd80f54f80459028dd24e55b31"
const src = ".runtime/tinyasr/"
const out = ".runtime/models/"

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func fetch(name, ref string) {
	verify := func(b []byte) bool {
		return fmt.Sprintf("%x", sha1.Sum(append(fmt.Appendf(nil, "blob %d%c", len(b), 0), b...))) == ref
	}
	dest := src + name
	b, _ := os.ReadFile(dest)
	if !verify(b) {
		client := http.Client{Timeout: 2 * time.Minute}
		res, e := client.Get("https://raw.githubusercontent.com/dkaraush/tinyasr/" + commit + "/" + name)
		must(e)
		defer res.Body.Close()
		b, e = io.ReadAll(res.Body)
		must(e)
		if !verify(b) {
			panic("unexpected upstream file " + name)
		}
		must(os.MkdirAll(filepath.Dir(dest), 0755))
		must(os.WriteFile(dest, b, 0644))
	}
	if filepath.Ext(name) == ".gz" {
		gz, e := gzip.NewReader(bytes.NewReader(b))
		must(e)
		f, e := os.Create(out + filepath.Base(name[:len(name)-3]))
		must(e)
		_, e = io.Copy(f, gz)
		must(e)
		must(f.Close())
		must(gz.Close())
	}
}
func main() {
	must(os.MkdirAll(out, 0755))
	var refs map[string]string
	must(json.Unmarshal(objects, &refs))
	var wg sync.WaitGroup
	slots := make(chan bool, 5)
	for k, v := range refs {
		slots <- true
		wg.Go(func() { defer func() { <-slots }(); fetch(k, v) })
	}
	wg.Wait()
	manifest := src + "Cargo.toml"
	data, e := os.ReadFile(manifest)
	must(e)
	must(os.WriteFile(manifest, bytes.Replace(data, []byte(`["rlib", "staticlib"]`), []byte(`["cdylib"]`), 1), 0644))
	defer os.WriteFile(manifest, data, 0644)
	cmd := exec.Command("cargo", "build", "--release", "--features", "c-api")
	cmd.Dir = src
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	must(cmd.Run())
	name := map[string]string{"darwin": "libtinyasr.dylib", "windows": "tinyasr.dll", "linux": "libtinyasr.so"}[runtime.GOOS]
	for dest, source := range map[string]string{name: "target/release/" + name, "TinyASR-LICENSE.txt": "LICENSE"} {
		b, e := os.ReadFile(src + source)
		must(e)
		must(os.WriteFile(out+dest, b, 0644))
	}
}
