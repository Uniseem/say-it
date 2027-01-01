package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
)

// FLEURS by Google Research, CC BY 4.0, https://huggingface.co/datasets/google/fleurs.
// Stream public test data without saving recordings or reference text.
const fleursRevision = "70bb2e84b976b7e960aa89f1c648e09c59f894dd"

func fleursSource(ctx context.Context, lang, name string) (io.ReadCloser, error) {
	u := "https://huggingface.co/datasets/google/fleurs/resolve/" + fleursRevision + "/data/" + lang + "/" + name
	req, e := http.NewRequestWithContext(ctx, "GET", u, nil)
	if e != nil {
		return nil, e
	}
	httpClient := http.Client{Timeout: 20 * time.Minute}
	r, e := httpClient.Do(req)
	if e != nil {
		return nil, errors.New("could not read FLEURS")
	}
	if r.StatusCode != 200 {
		r.Body.Close()
		return nil, fmt.Errorf("FLEURS HTTP %d", r.StatusCode)
	}
	return r.Body, nil
}
func readWave(buf []byte) ([]byte, error) {
	bad := errors.New("invalid WAV")
	if len(buf) < 12 || string(buf[:4]) != "RIFF" || string(buf[8:12]) != "WAVE" {
		return nil, bad
	}
	var format, bits uint16
	le := binary.LittleEndian
	for b := buf[12:]; len(b) >= 8; {
		n := int(le.Uint32(b[4:8]))
		if n > len(b)-8 {
			return nil, bad
		}
		data := b[8 : 8+n]
		switch string(b[:4]) {
		case "fmt ":
			if n < 16 || le.Uint16(data[2:]) != 1 || le.Uint32(data[4:]) != 16000 {
				return nil, bad
			}
			format, bits = le.Uint16(data), le.Uint16(data[14:])
		case "data":
			if format == 1 && bits == 16 && n%2 == 0 {
				return data, nil
			}
			if format == 3 && bits == 32 && n%4 == 0 {
				out := make([]byte, n/2)
				for i := 0; i < n; i += 4 {
					x := math.Float32frombits(le.Uint32(data[i:]))
					le.PutUint16(out[i/2:], uint16(int16(min(32767, max(-32768, x*32768)))))
				}
				return out, nil
			}
			return nil, fmt.Errorf("unexpected WAV %d/%d", format, bits)
		}
		size := 8 + n + n%2
		if size > len(b) {
			break
		}
		b = b[size:]
	}
	return nil, bad
}

func units(s string, english bool) []string {
	plain := strings.Map(func(c rune) rune {
		if unicode.IsLetter(c) || unicode.IsNumber(c) {
			return unicode.ToLower(c)
		}
		if english && unicode.IsSpace(c) {
			return ' '
		}
		return -1
	}, s)
	if english {
		return strings.Fields(plain)
	}
	return strings.Split(plain, "")
}
func distance(ref, hyp []string) int {
	col := make([]int, len(hyp)+1)
	for j := range col {
		col[j] = j
	}
	for i, x := range ref {
		prev := col[0]
		col[0] = i + 1
		for j, y := range hyp {
			cost := 0
			if x != y {
				cost = 1
			}
			next := min(col[j]+1, col[j+1]+1, prev+cost)
			prev, col[j+1] = col[j+1], next
		}
	}
	return col[len(hyp)]
}
func fleurs(ctx context.Context, bins executables, enc *json.Encoder, count int, english bool) error {
	if count <= 0 || count > 250 {
		return errors.New("select 1 to 250 FLEURS clips with -limit")
	}
	l, e := launch(ctx, bins)
	if e != nil {
		return e
	}
	defer l.close()
	lang, locale := "cmn_hans_cn", "zh-Hans"
	if english {
		lang, locale = "en_us", "en"
	}
	index, e := fleursSource(ctx, lang, "test.tsv")
	if e != nil {
		return e
	}
	refs := map[string]string{}
	scanner := bufio.NewScanner(io.LimitReader(index, 2<<20))
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) == 7 {
			refs[path.Base(fields[1])] = fields[2]
		}
	}
	index.Close()
	if e = scanner.Err(); e != nil {
		return e
	}
	if len(refs) < count {
		return errors.New("missing references")
	}
	stream, e := fleursSource(ctx, lang, "audio/test.tar.gz")
	if e != nil {
		return e
	}
	defer stream.Close()
	gz, e := gzip.NewReader(stream)
	if e != nil {
		return e
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for len(seen) < count {
		h, e := tr.Next()
		if e != nil {
			return e
		}
		name := path.Base(h.Name)
		ref := refs[name]
		if h.Typeflag != tar.TypeReg || h.Size > 4<<20 || ref == "" || seen[ref] {
			continue
		}
		b, e := io.ReadAll(tr)
		if e != nil {
			return e
		}
		pcm, e := readWave(b)
		if e != nil {
			return e
		}
		if len(pcm) > 40*32000 {
			continue
		}
		seen[ref] = true
		r, e := l.run(job{Language: locale}, pcm)
		if e != nil {
			return e
		}
		expected := units(ref, english)
		if e = enc.Encode(map[string]any{"ID": lang + "/" + name, "Hash": fmt.Sprintf("%x", sha256.Sum256(pcm)), "DurationMS": len(pcm) / 32, "Status": r.Status, "units": len(expected), "localErrors": distance(expected, units(r.Local, english)), "asrErrors": distance(expected, units(r.Raw, english)), "finalErrors": distance(expected, units(r.Text, english))}); e != nil {
			return e
		}
	}
	return nil
}
