package tfm

import (
	"errors"
	"strings"
	"testing"
)

// spec describes a small synthetic .tfm so that each guard of Parse can be
// exercised alone, on both sides of its boundary, and asserted by its message.
type spec struct {
	lh              int
	bc, ec          int
	chars           [][4]byte // nil: every character {1,0,0,0}
	design          uint32
	widths, heights []uint32
	depths, italics []uint32
	lig             [][4]byte
	kern            []uint32
	ext             [][4]byte
	params          []uint32
}

func baseSpec() spec {
	return spec{
		lh: 2, bc: 65, ec: 66, design: 10 << 20,
		widths: []uint32{0, 1 << 19}, heights: []uint32{0}, depths: []uint32{0}, italics: []uint32{0},
	}
}

func word(b []byte, v uint32) []byte { return append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v)) }

func (s spec) build() []byte {
	nc := s.ec - s.bc + 1
	if nc < 0 {
		nc = 0
	}
	chars := s.chars
	if chars == nil {
		for i := 0; i < nc; i++ {
			chars = append(chars, [4]byte{1, 0, 0, 0})
		}
	}
	counts := []int{s.lh, s.bc, s.ec, len(s.widths), len(s.heights), len(s.depths), len(s.italics),
		len(s.lig), len(s.kern), len(s.ext), len(s.params)}
	lf := 6 + s.lh + nc
	for _, n := range counts[3:] {
		lf += n
	}
	var b []byte
	b = append(b, byte(lf>>8), byte(lf))
	for _, n := range counts {
		b = append(b, byte(n>>8), byte(n))
	}
	hdr := []uint32{0x12345678, s.design}
	for len(hdr) < s.lh {
		hdr = append(hdr, 0)
	}
	for _, w := range hdr[:s.lh] {
		b = word(b, w)
	}
	for _, c := range chars {
		b = append(b, c[:]...)
	}
	for _, t := range [][]uint32{s.widths, s.heights, s.depths, s.italics} {
		for _, w := range t {
			b = word(b, w)
		}
	}
	for _, l := range s.lig {
		b = append(b, l[:]...)
	}
	for _, k := range s.kern {
		b = word(b, k)
	}
	for _, e := range s.ext {
		b = append(b, e[:]...)
	}
	for _, p := range s.params {
		b = word(b, p)
	}
	return b
}

func expectErr(t *testing.T, name string, data []byte, want string) {
	t.Helper()
	f, err := Parse(data)
	if err == nil {
		t.Errorf("%s: accepted (%v), want an error containing %q", name, f != nil, want)
		return
	}
	if !errors.Is(err, ErrMalformed) || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: error %q, want it to contain %q", name, err, want)
	}
}

func expectOK(t *testing.T, name string, data []byte) *Font {
	t.Helper()
	f, err := Parse(data)
	if err != nil {
		t.Errorf("%s: %v", name, err)
	}
	return f
}

func TestSyntheticHeaderGuards(t *testing.T) {
	good := baseSpec().build()
	expectOK(t, "base", good)

	expectErr(t, "23 bytes", good[:23], "shorter")
	expectOK(t, "trailing bytes ignored", append(append([]byte{}, good...), 1, 2, 3))
	expectErr(t, "one byte short", good[:len(good)-1], "fewer than")

	for i := 0; i < 12; i++ {
		expectErr(t, "negative subfile", patch(good, map[int]byte{2 * i: 0x80}), "is negative")
		f, err := Parse(patch(good, map[int]byte{2 * i: 0x7f}))
		if err == nil || strings.Contains(err.Error(), "is negative") {
			t.Errorf("first byte 127 of size %d: %v %v", i, f != nil, err)
		}
	}
	expectErr(t, "lf + 1", patch(good, map[int]byte{1: good[1] + 1}), "add up")

	// Character code range.
	s := baseSpec()
	s.bc, s.ec = 67, 65
	expectErr(t, "bc = ec+2", s.build(), "character code range")
	s.bc, s.ec = 66, 65
	if f := expectOK(t, "bc = ec+1 (empty)", s.build()); f != nil && (f.Exists(65) || f.Exists(66)) {
		t.Error("empty font has characters")
	}
	expectErr(t, "ec = 256", patch(good, map[int]byte{6: 1, 7: 0}), "character code range")
	s = baseSpec()
	s.bc, s.ec = 0, 255
	if f := expectOK(t, "0..255", s.build()); f != nil && (f.BC != 0 || f.EC != 255) {
		t.Errorf("range %d..%d", f.BC, f.EC)
	}
	s = baseSpec()
	s.bc, s.ec = 1, 0
	empty := patch(s.build(), map[int]byte{4: 1, 5: 0, 6: 0, 7: 255}) // bc=256 ec=255
	if f := expectOK(t, "bc=256 ec=255", empty); f != nil && (f.BC != 1 || f.EC != 0) {
		t.Errorf("empty font range %d..%d", f.BC, f.EC)
	}

	// Header length.
	s = baseSpec()
	s.lh = 1
	expectErr(t, "lh = 1", s.build(), "header length")
	s.lh = 0
	expectErr(t, "lh = 0", s.build(), "header length")
	s.lh = 2
	expectOK(t, "lh = 2", s.build())

	// Dimension subfiles.
	for _, c := range []struct {
		name string
		mod  func(*spec)
	}{
		{"nw = 0", func(s *spec) { s.widths = nil }},
		{"nh = 0", func(s *spec) { s.heights = nil }},
		{"nd = 0", func(s *spec) { s.depths = nil }},
		{"ni = 0", func(s *spec) { s.italics = nil }},
	} {
		s = baseSpec()
		c.mod(&s)
		expectErr(t, c.name, s.build(), "incomplete")
	}

	// ne.
	s = baseSpec()
	for i := 0; i < 256; i++ {
		s.ext = append(s.ext, [4]byte{0, 0, 0, 65})
	}
	expectOK(t, "ne = 256", s.build())
	s.ext = append(s.ext, [4]byte{0, 0, 0, 65})
	expectErr(t, "ne = 257", s.build(), "extensible recipes")
}

func TestSyntheticDesignAndFixWords(t *testing.T) {
	s := baseSpec()
	good := s.build()
	expectErr(t, "negative design", patch(good, map[int]byte{28: 0x80}), "negative design")
	if _, err := Parse(patch(good, map[int]byte{28: 0x7f})); err != nil && strings.Contains(err.Error(), "negative") {
		t.Errorf("design size with first byte 127 is not negative: %v", err)
	}
	s.design = 0x000fffff
	expectErr(t, "design just under 1pt", s.build(), "below 1pt")
	s.design = 0x00100000
	if f := expectOK(t, "design 1pt", s.build()); f != nil && f.DesignSize != Unity {
		t.Errorf("design %d", f.DesignSize)
	}

	s = baseSpec()
	s.widths = []uint32{0, 0x01000000}
	expectErr(t, "width >= 16", s.build(), "width 1")
	s.widths = []uint32{0, 0xfff80000}
	expectOK(t, "negative width", s.build())
	s.widths = []uint32{0, 0xfe000000}
	expectErr(t, "width first byte 254", s.build(), "width 1")

	s = baseSpec()
	s.heights = []uint32{0, 0x02000000}
	s.depths, s.italics = []uint32{0, 0x03000000}, []uint32{0, 0x04000000}
	expectErr(t, "height >= 16", s.build(), "height 1")
	s = baseSpec()
	s.depths = []uint32{0, 0x03000000}
	expectErr(t, "depth >= 16", s.build(), "depth 1")
	s = baseSpec()
	s.italics = []uint32{0, 0x04000000}
	expectErr(t, "italic >= 16", s.build(), "italic correction 1")
	s = baseSpec()
	s.kern = []uint32{0x05000000}
	expectErr(t, "kern >= 16", s.build(), "kern 0")

	for name, mod := range map[string]func(*spec){
		"width[0]":  func(s *spec) { s.widths[0] = 1 },
		"height[0]": func(s *spec) { s.heights[0] = 1 },
		"depth[0]":  func(s *spec) { s.depths[0] = 1 },
		"italic[0]": func(s *spec) { s.italics[0] = 1 },
	} {
		s = baseSpec()
		mod(&s)
		f := expectOK(t, name, s.build()) // parses, as in tftopl (a warning)
		if f == nil {
			continue
		}
		// TeX tests the scaled value: 1 fix_word unit at 10pt scales to 0 sp.
		if _, err := f.Scale(10 * Unity); err != nil {
			t.Errorf("%s = 1 scales to zero at 10pt: %v", name, err)
		}
		big := map[string]func(*spec){
			"width[0]":  func(s *spec) { s.widths[0] = 1 << 20 },
			"height[0]": func(s *spec) { s.heights[0] = 1 << 20 },
			"depth[0]":  func(s *spec) { s.depths[0] = 1 << 20 },
			"italic[0]": func(s *spec) { s.italics[0] = 1 << 20 },
		}
		s = baseSpec()
		big[name](&s)
		g := expectOK(t, name, s.build())
		if g == nil {
			continue
		}
		if _, err := g.Scale(10 * Unity); err == nil || !strings.Contains(err.Error(), "scale to zero") {
			t.Errorf("%s = 1.0: %v", name, err)
		}
	}

	// Parameters: the slant may be any number, the others are range-checked.
	s = baseSpec()
	s.params = []uint32{0x05000000, 0x00100000}
	f := expectOK(t, "slant first byte 5", s.build())
	if f != nil && f.Param(1) != Fix(0x05000000) {
		t.Errorf("slant %#x", f.Param(1))
	}
	s.params = []uint32{0, 0x01000000}
	expectErr(t, "param 2 >= 16", s.build(), "parameter 2")
	s.params = []uint32{0, 0xff000000}
	expectOK(t, "param 2 negative", s.build())
}

func TestSyntheticCharInfoGuards(t *testing.T) {
	for name, c := range map[string][4]byte{
		"width index":  {2, 0, 0, 0},
		"height index": {1, 0x10, 0, 0},
		"depth index":  {1, 0x01, 0, 0},
		"italic index": {1, 0, 1 << 2, 0},
	} {
		s := baseSpec()
		s.chars = [][4]byte{{1, 0, 0, 0}, c}
		expectErr(t, name, s.build(), "dimension index")
	}
	s := baseSpec()
	s.chars = [][4]byte{{1, 0, byte(LigTag), 0}, {1, 0, 0, 0}}
	expectErr(t, "lig start with no program", s.build(), "lig/kern start")
	s.chars = [][4]byte{{1, 0, byte(ExtTag), 0}, {1, 0, 0, 0}}
	expectErr(t, "extensible with no recipe", s.build(), "extensible recipe 0")
	s.ext = [][4]byte{{0, 0, 0, 65}}
	expectOK(t, "extensible recipe 0", s.build())
	s.chars = [][4]byte{{1, 0, byte(ExtTag), 1}, {1, 0, 0, 0}}
	expectErr(t, "extensible recipe 1 of 1", s.build(), "extensible recipe 1")
}

func TestSyntheticCharlist(t *testing.T) {
	list := func(rem byte) [4]byte { return [4]byte{1, 0, byte(ListTag), rem} }
	plain := [4]byte{1, 0, 0, 0}
	mk := func(a, b, c [4]byte) []byte {
		s := baseSpec()
		s.ec = 67
		s.chars = [][4]byte{a, b, c}
		return s.build()
	}
	expectOK(t, "66 -> 65", mk(plain, list(65), plain))
	expectOK(t, "65 -> 66 -> 67", mk(list(66), list(67), plain))
	expectOK(t, "67 -> 66 -> 65", mk(plain, plain, list(66)))
	expectErr(t, "66 -> 64", mk(plain, list(64), plain), "leaves the font")
	expectErr(t, "chain 67 -> 66 -> 64", mk(plain, list(64), list(66)), "leaves the font")
	expectErr(t, "65 -> 68", mk(list(68), plain, plain), "leaves the font")
	expectErr(t, "66 -> 68", mk(plain, list(68), plain), "leaves the font")
	expectErr(t, "65 <-> 66", mk(list(66), list(65), plain), "cycle")
	expectErr(t, "66 -> 66", mk(plain, list(66), plain), "cycle")
	expectErr(t, "cycle 65 -> 66 -> 67 -> 65", mk(list(66), list(67), list(65)), "cycle")
}

func TestSyntheticLigKern(t *testing.T) {
	// 65 -> step 0, 66 -> step 2, 67 -> step 4 (a jump to step 3), 68 none.
	s := baseSpec()
	s.ec = 68
	s.chars = [][4]byte{
		{1, 0, byte(LigTag), 0}, {1, 0, byte(LigTag), 2}, {1, 0, byte(LigTag), 4}, {1, 0, 0, 0},
	}
	s.kern = []uint32{0x00008000}
	s.lig = [][4]byte{
		{0, 66, 128, 0},   // after 66: kern 0, then the next step
		{128, 65, 0, 66},  // after 65: ligature char 66, stop
		{128, 66, 128, 0}, // after 66: kern 0, stop (skip byte 128)
		{0, 67, 128, 0},   // after 67: kern 0, then the next step
		{200, 0, 0, 3},    // a jump to step 3
	}
	f := expectOK(t, "program", s.build())
	if f == nil {
		return
	}
	for _, c := range []struct {
		a, b int
		ok   bool
	}{
		{65, 66, true}, {65, 65, false}, {65, 67, false},
		{66, 66, true}, {66, 65, false},
		{67, 67, true}, {67, 65, false},
		{68, 66, false}, {70, 66, false},
	} {
		k, ok := f.Kern(c.a, c.b)
		if ok != c.ok || (ok && k != 0x00008000) {
			t.Errorf("Kern(%d,%d) = %#x, %v; want ok=%v", c.a, c.b, k, ok, c.ok)
		}
	}
	if i, ok := f.LigKernStart(67); !ok || i != 3 {
		t.Errorf("LigKernStart(67) = %d, %v; want 3 (through the jump)", i, ok)
	}
	if i, ok := f.LigKernStart(65); !ok || i != 0 {
		t.Errorf("LigKernStart(65) = %d, %v", i, ok)
	}
	if _, ok := f.LigKernStart(68); ok {
		t.Error("char 68 has no program")
	}

	bad := func(name, want string, kern int, step [4]byte, extra ...[4]byte) {
		t.Helper()
		s := baseSpec()
		s.kern = make([]uint32, kern)
		s.lig = append([][4]byte{step}, extra...)
		expectErr(t, name, s.build(), want)
	}
	ok := func(name string, kern int, step [4]byte, extra ...[4]byte) *Font {
		t.Helper()
		s := baseSpec()
		s.kern = make([]uint32, kern)
		s.lig = append([][4]byte{step}, extra...)
		return expectOK(t, name, s.build())
	}
	ok("stop step", 0, [4]byte{128, 65, 0, 65})
	bad("next char missing", "names nonexistent", 0, [4]byte{128, 70, 0, 65})
	bad("lig char missing", "produces nonexistent", 0, [4]byte{128, 65, 0, 70})
	bad("lig char 0", "produces nonexistent", 0, [4]byte{128, 65, 0, 0})
	ok("kern 0 of 1", 1, [4]byte{128, 65, 128, 0})
	bad("kern 1 of 1", "kern index", 1, [4]byte{128, 65, 128, 1})
	bad("kern 256 of 1", "kern index", 1, [4]byte{128, 65, 129, 0})
	bad("skip too far", "skips too far", 0, [4]byte{0, 65, 0, 65})
	ok("skip 0 of 2", 0, [4]byte{0, 65, 0, 65}, [4]byte{128, 65, 0, 65})
	bad("skip 1 of 2", "skips too far", 0, [4]byte{1, 65, 0, 65}, [4]byte{128, 65, 0, 65})
	ok("jump to 0", 0, [4]byte{129, 0, 0, 0})
	bad("jump to 1 of 1", "jumps beyond", 0, [4]byte{129, 0, 0, 1})
	bad("jump to 256", "jumps beyond", 0, [4]byte{200, 0, 1, 0})

	// Boundary characters: a first step 255 names the right boundary char, the
	// last step 255 starts the left boundary program.
	f = ok("boundary", 0, [4]byte{255, 200, 0, 1}, [4]byte{128, 200, 0, 65})
	if f != nil && f.BoundaryChar != 200 {
		t.Errorf("BoundaryChar = %d", f.BoundaryChar)
	}
	f = ok("left boundary", 0, [4]byte{128, 65, 0, 65}, [4]byte{255, 0, 0, 0})
	if f != nil && (f.LeftBoundaryStart != 0 || f.BoundaryChar != -1) {
		t.Errorf("LeftBoundaryStart = %d, BoundaryChar = %d", f.LeftBoundaryStart, f.BoundaryChar)
	}
	f = ok("no boundary", 0, [4]byte{128, 65, 0, 65})
	if f != nil && (f.LeftBoundaryStart != -1 || f.BoundaryChar != -1) {
		t.Errorf("LeftBoundaryStart = %d, BoundaryChar = %d", f.LeftBoundaryStart, f.BoundaryChar)
	}
}

func TestSyntheticExtensibles(t *testing.T) {
	try := func(name string, e [4]byte, want string) {
		t.Helper()
		s := baseSpec()
		s.ext = [][4]byte{e}
		if want == "" {
			expectOK(t, name, s.build())
			return
		}
		expectErr(t, name, s.build(), want)
	}
	try("all present", [4]byte{65, 66, 65, 66}, "")
	try("top, mid and bot may be 0", [4]byte{0, 0, 0, 65}, "")
	try("top missing", [4]byte{70, 0, 0, 65}, "extensible recipe 0")
	try("mid missing", [4]byte{0, 70, 0, 65}, "extensible recipe 0")
	try("bot missing", [4]byte{0, 0, 70, 65}, "extensible recipe 0")
	try("rep 0 is not optional", [4]byte{0, 0, 0, 0}, "extensible recipe 0")
	try("rep missing", [4]byte{0, 0, 0, 70}, "extensible recipe 0")
}

// The named parameters are bounded by what family 2 and 3 fonts define, not
// only by how many parameters the file happens to hold.
func TestSyntheticSigmaXiBounds(t *testing.T) {
	s := baseSpec()
	for i := 1; i <= 25; i++ {
		s.params = append(s.params, uint32(i)<<16)
	}
	f := expectOK(t, "25 params", s.build())
	if f == nil {
		return
	}
	z, err := f.Scale(10 * Unity)
	if err != nil {
		t.Fatal(err)
	}
	if z.Param(23) == 0 || z.Param(7) == 0 || z.Param(14) == 0 {
		t.Fatal("test parameters must be nonzero")
	}
	if z.Sigma(0) != 0 || z.Sigma(23) != 0 || z.Sigma(25) != 0 || z.Sigma(1) != z.Param(1) || z.Sigma(22) != z.Param(22) {
		t.Error("Sigma must cover exactly 1..22")
	}
	if z.Xi(7) != 0 || z.Xi(14) != 0 || z.Xi(25) != 0 || z.Xi(8) != z.Param(8) || z.Xi(13) != z.Param(13) {
		t.Error("Xi must cover exactly 8..13")
	}
	if z.Param(0) != 0 || z.Param(26) != 0 || z.Param(25) == 0 || z.Param(1) == 0 {
		t.Error("Param bounds")
	}
	if f.Param(0) != 0 || f.Param(26) != 0 || f.Param(25) == 0 || f.Param(1) == 0 {
		t.Error("Font.Param bounds")
	}
}

func TestSyntheticScaleBounds(t *testing.T) {
	f := expectOK(t, "base", baseSpec().build())
	if f == nil {
		return
	}
	for _, at := range []Sp{0, -1, MaxAtSize, MaxAtSize + 1} {
		if _, err := f.Scale(at); err == nil || !strings.Contains(err.Error(), "not in (0, 2048pt)") {
			t.Errorf("Scale(%d): %v", at, err)
		}
	}
	for _, at := range []Sp{1, MaxAtSize - 1} {
		if _, err := f.Scale(at); err != nil {
			t.Errorf("Scale(%d): %v", at, err)
		}
	}
	for _, mag := range []int{0, 32769} {
		if _, err := f.ScaleMag(mag); err == nil || !strings.Contains(err.Error(), "magnification") {
			t.Errorf("ScaleMag(%d): %v", mag, err)
		}
	}
	if _, err := f.ScaleMag(1); err != nil {
		t.Errorf("ScaleMag(1): %v", err)
	}
	if _, err := f.ScaleMag(32768); err != nil { // 10pt * 32.768 = 327.68pt
		t.Errorf("ScaleMag(32768): %v", err)
	}
	for _, hand := range []*Font{
		{DesignSize: 10 * Unity},
		{DesignSize: 10 * Unity, width: []Fix{0}, height: []Fix{0}, depth: []Fix{0}},
		{DesignSize: 10 * Unity, width: []Fix{0}, height: []Fix{0}, italic: []Fix{0}},
	} {
		if _, err := hand.ScaleDesign(); err == nil || !strings.Contains(err.Error(), "no dimension tables") {
			t.Errorf("hand-built font: %v", err)
		}
	}
	if (&Font{BC: 0, EC: 255}).Exists(0) {
		t.Error("a zero Font has no characters")
	}
	huge := &Font{DesignSize: MaxAtSize - 1}
	if _, err := huge.ScaleMag(32768); err == nil || !strings.Contains(err.Error(), "overflows") {
		t.Errorf("ScaleMag overflow: %v", err)
	}
	s, _ := f.Scale(10 * Unity)
	if s.Param(0) != 0 || s.Param(1) != 0 {
		t.Error("a font without parameters reads 0")
	}
	if _, _, _, _, ok := s.Char(64); ok {
		t.Error("Sized.Char below BC")
	}
	if w, _, _, _, ok := s.Char(65); !ok || w != 5*Unity {
		t.Errorf("width of 65 = %d, %v; want 5pt", w, ok)
	}
}
