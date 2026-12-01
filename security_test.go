package tfm

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"
)

func patch(data []byte, edits map[int]byte) []byte {
	out := append([]byte(nil), data...)
	for i, v := range edits {
		out[i] = v
	}
	return out
}

// header word offsets in bytes: lf 0, lh 2, bc 4, ec 6, nw 8, nh 10, nd 12,
// ni 14, nl 16, nk 18, ne 20, np 22 (low byte at +1).
func TestMalformedFilesAreRefused(t *testing.T) {
	good := readTestFile(t, "cmsy10")
	if _, err := Parse(good); err != nil {
		t.Fatal(err)
	}
	ex := readTestFile(t, "cmex10")
	cmmi := readTestFile(t, "cmmi10")
	cmr := readTestFile(t, "cmr10")
	lh := int(good[3])
	bc := int(good[5])
	ec := int(good[7])
	nw, nh, nd, ni := int(good[9]), int(good[11]), int(good[13]), int(good[15])
	nc := ec - bc + 1
	charBase := 24 + 4*lh
	widthBase := charBase + 4*nc
	heightBase := widthBase + 4*nw
	depthBase := heightBase + 4*nh
	italicBase := depthBase + 4*nd
	_ = italicBase + 4*ni

	cases := map[string][]byte{
		"empty":              nil,
		"23 bytes":           good[:23],
		"first byte > 127":   patch(good, map[int]byte{0: 0x80}),
		"lf = 0":             patch(good, map[int]byte{0: 0, 1: 0}),
		"lf huge":            patch(good, map[int]byte{0: 0x7f, 1: 0xff}),
		"lf too small":       patch(good, map[int]byte{1: good[1] - 1}),
		"lf too large":       patch(good, map[int]byte{1: good[1] + 1}),
		"truncated":          good[:len(good)-1],
		"truncated by word":  good[:len(good)-4],
		"lh negative":        patch(good, map[int]byte{2: 0x80}),
		"lh = 1":             patch(good, map[int]byte{2: 0, 3: 1}),
		"bc > ec+1":          patch(good, map[int]byte{4: 0, 5: 255}),
		"ec > 255":           patch(good, map[int]byte{6: 1, 7: 0}),
		"nw = 0":             patch(good, map[int]byte{8: 0, 9: 0}),
		"nh = 0":             patch(good, map[int]byte{10: 0, 11: 0}),
		"nd = 0":             patch(good, map[int]byte{12: 0, 13: 0}),
		"ni = 0":             patch(good, map[int]byte{14: 0, 15: 0}),
		"ne = 257":           patch(good, map[int]byte{20: 1, 21: 1}),
		"np negative":        patch(good, map[int]byte{22: 0x80}),
		"negative design":    patch(good, map[int]byte{28: 0x80}),
		"design < 1pt":       patch(good, map[int]byte{28: 0, 29: 0, 30: 0x0f, 31: 0xff}),
		"width[0] != 0":      patch(good, map[int]byte{widthBase + 3: 1}),
		"height[0] != 0":     patch(good, map[int]byte{heightBase + 3: 1}),
		"depth[0] != 0":      patch(good, map[int]byte{depthBase + 3: 1}),
		"italic[0] != 0":     patch(good, map[int]byte{italicBase + 3: 1}),
		"fix_word >= 16":     patch(good, map[int]byte{widthBase + 4: 7}),
		"width index":        patch(good, map[int]byte{charBase: byte(nw)}),
		"height index":       patch(good, map[int]byte{charBase + 1: byte(nh << 4)}),
		"depth index":        patch(cmr, map[int]byte{24 + 4*int(cmr[3]) + 1: 0x0f}), // cmr10 has nd=10 < 16
		"italic index":       patch(good, map[int]byte{charBase + 2: byte(ni << 2)}),
		"ext tag, no recipe": patch(good, map[int]byte{charBase + 4*5 + 2: 3, charBase + 4*5 + 3: 0}),
		"lig tag, no prog":   patch(good, map[int]byte{charBase + 4*5 + 2: 1, charBase + 4*5 + 3: 255}),
		"charlist to self":   patch(ex, map[int]byte{24 + 4*int(ex[3]) + 2: 2, 24 + 4*int(ex[3]) + 3: 0}),
		"charlist off font":  patch(ex, map[int]byte{24 + 4*int(ex[3]) + 3: 255}),
		"lig kern next char": patch(cmmi, map[int]byte{24 + 4*int(cmmi[3]) + 4*(int(cmmi[7])-int(cmmi[5])+1) + 4*(int(cmmi[9])+int(cmmi[11])+int(cmmi[13])+int(cmmi[15])) + 1: 0xfe}),
	}
	for name, data := range cases {
		f, err := Parse(data)
		if err == nil {
			t.Errorf("%s: accepted (%v)", name, f != nil)
			continue
		}
		if !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: error %v does not wrap ErrMalformed", name, err)
		}
	}
}

// A charlist of two characters pointing at each other must be refused.
func TestCharlistCycle(t *testing.T) {
	ex := readTestFile(t, "cmex10")
	cb := 24 + 4*int(ex[3])
	// char 0 -> 16, so make char 16 -> 0.
	bad := patch(ex, map[int]byte{cb + 4*16 + 2: byte(ex[cb+4*16+2]&^3) | 2, cb + 4*16 + 3: 0})
	if _, err := Parse(bad); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("charlist cycle: %v", err)
	}
}

// Every prefix of a valid file, and a flip of every byte, must give an error
// or a font -- never a panic.
func TestNoPanicOnTruncationOrBitFlips(t *testing.T) {
	for _, name := range []string{"cmsy10", "cmex10", "cmmi10", "cmr10"} {
		good := readTestFile(t, name)
		for n := 0; n < len(good); n++ {
			Parse(good[:n])
		}
		for i := range good {
			for _, v := range []byte{0x00, 0x01, 0x7f, 0x80, 0xfe, 0xff} {
				exerciseParse(patch(good, map[int]byte{i: v}))
			}
		}
	}
}

// exerciseParse parses data and, when it is accepted, calls every accessor.
func exerciseParse(data []byte) {
	f, err := Parse(data)
	if err != nil {
		return
	}
	exercise(f)
}

func exercise(f *Font) {
	for _, at := range []Sp{1, 7 * Unity, f.DesignSize, MaxAtSize - 1} {
		s, err := f.Scale(at)
		if err != nil {
			continue
		}
		for c := -1; c <= 256; c++ {
			s.Char(c)
			f.Char(c)
			f.NextLarger(c)
			f.Extensible(c)
			if _, ok := f.LigKernStart(c); ok {
				for d := 0; d < 256; d += 17 {
					f.Kern(c, d)
					s.Kern(c, d)
				}
			}
		}
		for i := 0; i <= f.NumParams()+1; i++ {
			s.Param(i)
		}
	}
	f.ScaleMag(1000)
	f.ScaleMag(32768)
}

func allocBytes(fn func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	fn()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// A header that claims the largest lengths a TFM can state, on a few bytes,
// is refused without allocating what it claims. Run under GOMEMLIMIT in CI
// (see TestBombUnderMemoryLimit's note).
func TestBombIsRefused(t *testing.T) {
	// lf = 32767 words, every count at its maximum, 24 bytes of file.
	bomb := make([]byte, 24)
	for i := 0; i < 12; i++ {
		bomb[2*i], bomb[2*i+1] = 0x7f, 0xff
	}
	bomb[6], bomb[7] = 0, 255 // ec = 255
	var err error
	got := allocBytes(func() { _, err = Parse(bomb) })
	if err == nil {
		t.Fatal("bomb header accepted")
	}
	if got > 4096 {
		t.Errorf("refusing the bomb allocated %d bytes", got)
	}

	// A consistent header (lf = sum of the parts, 32767 words = 128 KiB
	// claimed) on a 24-byte file: the length check, not an allocation, fails.
	var h [12]int
	h[1], h[2], h[3] = 2, 0, 255
	h[4], h[5], h[6], h[7] = 1, 1, 1, 1
	h[8], h[9], h[10], h[11] = 20000, 5000, 256, 5000
	h[0] = 6 + h[1] + (h[3] - h[2] + 1) + h[4] + h[5] + h[6] + h[7] + h[8] + h[9] + h[10] + h[11]
	for i, v := range h {
		bomb[2*i], bomb[2*i+1] = byte(v>>8), byte(v)
	}
	got = allocBytes(func() { _, err = Parse(bomb) })
	if err == nil || !strings.Contains(err.Error(), "fewer") {
		t.Fatalf("consistent bomb: %v", err)
	}
	if got > 4096 {
		t.Errorf("refusing the consistent bomb allocated %d bytes", got)
	}

	// Parse never allocates more than a small multiple of the input.
	good := readTestFile(t, "cmsy10")
	if a := allocBytes(func() { Parse(good) }); a > uint64(8*len(good)) {
		t.Errorf("Parse of %d bytes allocated %d", len(good), a)
	}
}

// The largest input a TFM can validly be is 4*32767 bytes; Parse of a
// maximal valid file stays within a small multiple of it.
func TestMaximalFileIsBounded(t *testing.T) {
	// 255 chars, all-zero char_info except width index 0 (nonexistent).
	var h [12]int
	h[1], h[2], h[3] = 2, 0, 255
	h[4], h[5], h[6], h[7] = 1, 1, 1, 1
	h[8], h[9], h[10], h[11] = 255, 255, 256, 100
	h[0] = 6 + h[1] + (h[3] - h[2] + 1) + h[4] + h[5] + h[6] + h[7] + h[8] + h[9] + h[10] + h[11]
	data := make([]byte, 4*h[0])
	for i, v := range h {
		data[2*i], data[2*i+1] = byte(v>>8), byte(v)
	}
	data[28] = 0
	data[29] = 10
	// Make lig/kern words valid: skip 128 (stop), next char 0, kern flag, index 0.
	// Characters do not exist, so check_existence fails: the file is refused.
	for i := 0; i < h[8]; i++ {
		p := 24 + 4*h[1] + 4*(h[3]+1) + 4*(h[4]+h[5]+h[6]+h[7]) + 4*i
		data[p], data[p+1], data[p+2], data[p+3] = 128, 0, 128, 0
	}
	if _, err := Parse(data); err == nil {
		t.Error("lig/kern step naming a nonexistent character accepted")
	}
	got := allocBytes(func() { Parse(data) })
	if got > uint64(8*len(data)) {
		t.Errorf("allocated %d for %d input bytes", got, len(data))
	}
}

// A corpus file named after a Windows device (nul, con, aux, prn, com1..,
// lpt1..) makes the module zip unextractable there (fleettools v0.207.0), and
// a module zip must pass x/mod/zip's own checks.
func TestModuleZipIsValid(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	mv := module.Version{Path: "github.com/go-tex/tfm", Version: "v0.1.0"}
	files, err := zip.CheckDir(cwd)
	if err != nil {
		t.Fatalf("CheckDir: %v", err)
	}
	if err := files.Err(); err != nil {
		t.Fatalf("module zip would be refused: %v", err)
	}
	var buf bytes.Buffer
	if err := zip.CreateFromDir(&buf, mv, cwd); err != nil {
		t.Fatalf("CreateFromDir: %v", err)
	}
	if buf.Len() == 0 {
		t.Fatal("empty module zip")
	}
}

var windowsReserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

func TestNoWindowsReservedNames(t *testing.T) {
	err := filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		base := strings.ToLower(d.Name())
		if i := strings.IndexByte(base, '.'); i >= 0 {
			base = base[:i]
		}
		reserved := windowsReserved[base]
		if len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) && base[3] >= '0' && base[3] <= '9' {
			reserved = true
		}
		if reserved {
			t.Errorf("%s: a Windows device name", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"cmsy10", "cmsy7", "cmsy5", "cmex10", "cmmi10", "cmr10"} {
		f.Add(readTestFile(f, name))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		font, err := Parse(data)
		if err != nil {
			if !errors.Is(err, ErrMalformed) {
				t.Fatalf("error does not wrap ErrMalformed: %v", err)
			}
			return
		}
		if 4*(font.EC-font.BC+1) > len(data) {
			t.Fatalf("more characters than input")
		}
		exercise(font)
	})
}
