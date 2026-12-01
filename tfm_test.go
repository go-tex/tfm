package tfm

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func readTestFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".tfm"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHeader(t *testing.T) {
	cases := []struct {
		name   string
		scheme string
		family string
		design Sp
		np     int
	}{
		{"cmsy10", "TeX math symbols", "CMSY", 10 * Unity, 22},
		{"cmsy7", "TeX math symbols", "CMSY", 7 * Unity, 22},
		{"cmsy5", "TeX math symbols", "CMSY", 5 * Unity, 22},
		{"cmex10", "TeX math extension", "CMEX", 10 * Unity, 13},
		{"cmmi10", "TeX math italic", "CMMI", 10 * Unity, 6},
		{"cmr10", "TeX text", "CMR", 10 * Unity, 7},
	}
	for _, c := range cases {
		f := loadTestFont(t, c.name)
		if f.CodingScheme != c.scheme || f.Family != c.family || f.DesignSize != c.design || f.NumParams() != c.np {
			t.Errorf("%s: scheme %q family %q design %d np %d", c.name, f.CodingScheme, f.Family, f.DesignSize, f.NumParams())
		}
		if f.Checksum == 0 {
			t.Errorf("%s: zero checksum", c.name)
		}
		if f.DesignSizeFix != Fix(int32(c.design)<<4) {
			t.Errorf("%s: design fix %#x", c.name, f.DesignSizeFix)
		}
	}
	if !loadTestFont(t, "cmsy10").IsMathSymbols() || !loadTestFont(t, "cmsy10").HasMathSymbolsParams() {
		t.Error("cmsy10 is a math symbols font with 22 parameters")
	}
	if !loadTestFont(t, "cmex10").IsMathExtension() || !loadTestFont(t, "cmex10").HasMathExtensionParams() {
		t.Error("cmex10 is a math extension font with 13 parameters")
	}
	if loadTestFont(t, "cmr10").IsMathSymbols() || loadTestFont(t, "cmr10").HasMathSymbolsParams() {
		t.Error("cmr10 is not a math symbols font")
	}
}

// The values the design note decoded from the files by hand, as fix_words
// (design-size units times 2^20).
func TestParamsAreFixWords(t *testing.T) {
	f := loadTestFont(t, "cmsy10")
	em := float64(1 << 20)
	for _, c := range []struct {
		n    int
		want float64
	}{{5, 0.4306}, {6, 1.0}, {13, 0.4129}, {20, 2.39}, {21, 1.01}, {22, 0.25}} {
		got := float64(f.Param(c.n)) / em
		if d := got - c.want; d > 5e-5 || d < -5e-5 {
			t.Errorf("cmsy10 param %d = %.5f, want %.4f", c.n, got, c.want)
		}
	}
	if f.Param(0) != 0 || f.Param(23) != 0 {
		t.Error("out-of-range parameters read as 0")
	}
}

func TestCharlistAndExtensibles(t *testing.T) {
	f := loadTestFont(t, "cmex10")
	n, ok := f.NextLarger(0)
	if !ok || n != 0x10 {
		t.Errorf("cmex10 char 0 next larger = %d, %v; want 16", n, ok)
	}
	if _, ok := f.NextLarger(0x3C); ok {
		t.Error("char 0x3C is extensible, not in a charlist")
	}
	exts := 0
	for c := f.BC; c <= f.EC; c++ {
		if f.Tag(c) != ExtTag {
			continue
		}
		exts++
		e, ok := f.Extensible(c)
		if !ok || !f.Exists(int(e.Rep)) {
			t.Errorf("char %d: bad extensible recipe %+v", c, e)
		}
	}
	if exts == 0 {
		t.Error("cmex10 has extensible characters")
	}
	if _, ok := f.Extensible(0); ok {
		t.Error("char 0 is not extensible")
	}
	if f.Exists(f.EC+1) || f.Exists(-1) {
		t.Error("Exists must reject out-of-range codes")
	}
	if _, ok := f.Char(f.EC + 1); ok {
		t.Error("Char must reject out-of-range codes")
	}
}

func TestKernAndLigKern(t *testing.T) {
	f := loadTestFont(t, "cmmi10")
	if len(f.LigKernProgram()) == 0 || len(f.KernTable()) == 0 {
		t.Fatal("cmmi10 has a lig/kern program and kerns")
	}
	found := 0
	for c := f.BC; c <= f.EC; c++ {
		for d := f.BC; d <= f.EC; d++ {
			if k, ok := f.Kern(c, d); ok {
				found++
				if k == 0 {
					t.Errorf("kern %d,%d is a zero entry", c, d)
				}
			}
		}
	}
	if found == 0 {
		t.Error("no kern pair found in cmmi10")
	}
	if _, ok := f.Kern(f.EC+1, 0); ok {
		t.Error("kern of a nonexistent character")
	}
	// A character with no program has no kern.
	g := loadTestFont(t, "cmsy10")
	if _, ok := g.LigKernStart(0xFF); ok {
		t.Error("cmsy10 char 255 has no lig/kern program")
	}
	r := loadTestFont(t, "cmr10")
	if r.BoundaryChar < 0 && r.LeftBoundaryStart < 0 {
		t.Log("cmr10 has no boundary programs")
	}
	if k, ok := r.Kern('A', 'V'); !ok || k >= 0 {
		t.Errorf("cmr10 A,V kern = %d, %v; want a negative kern", k, ok)
	}
	if _, ok := r.Kern('f', 'i'); ok {
		t.Error("f i is a ligature, not a kern")
	}
}

func TestScaleBounds(t *testing.T) {
	f := loadTestFont(t, "cmsy10")
	for _, at := range []Sp{0, -1, MaxAtSize, MaxAtSize + 1} {
		if _, err := f.Scale(at); !errors.Is(err, ErrMalformed) {
			t.Errorf("Scale(%d) = %v, want an error", at, err)
		}
	}
	if _, err := f.Scale(MaxAtSize - 1); err != nil {
		t.Errorf("Scale(2048pt-1sp): %v", err)
	}
	if _, err := f.Scale(1); err != nil {
		t.Errorf("Scale(1sp): %v", err)
	}
	for _, mag := range []int{0, -3, 32769} {
		if _, err := f.ScaleMag(mag); err == nil {
			t.Errorf("ScaleMag(%d) must fail", mag)
		}
	}
	s, err := f.ScaleMag(1000)
	if err != nil || s.Size != f.DesignSize {
		t.Errorf("ScaleMag(1000) = %v, %v", s, err)
	}
	s, _ = f.ScaleMag(2000)
	if s.Size != 2*f.DesignSize {
		t.Errorf("ScaleMag(2000) size %d", s.Size)
	}
	// 2048pt design * 32768/1000 overflows TeX's xn_over_d.
	big := &Font{DesignSize: MaxAtSize - 1}
	if _, err := big.ScaleMag(32768); err == nil {
		t.Error("ScaleMag overflow must fail")
	}
	d, _ := f.ScaleDesign()
	if d.Size != f.DesignSize {
		t.Error("ScaleDesign")
	}
}

// Sized values that do not need TeX to be known: scaling at the design size
// of a font whose design size is a power of two keeps the fix_word exactly.
func TestScaleExact(t *testing.T) {
	f := loadTestFont(t, "cmsy10")
	s, _ := f.Scale(Unity) // 1pt: sp = fix_word >> 20 << 16 ... exact check below
	for i := 1; i <= f.NumParams(); i++ {
		if i == 1 {
			continue
		}
		want := Sp(int64(f.Param(i)) >> 4) // fix_word*z/2^20 with z=2^16
		if got := s.Param(i); got < want-1 || got > want {
			t.Errorf("param %d at 1pt: %d, want about %d", i, got, want)
		}
	}
	// Slant is never scaled.
	a, _ := f.Scale(Unity)
	b, _ := f.Scale(100 * Unity)
	if a.Slant() != b.Slant() || a.Slant() != Sp(int32(f.Param(1))>>4) {
		t.Errorf("slant %d %d", a.Slant(), b.Slant())
	}
	if s.Sigma(0) != 0 || s.Sigma(23) != 0 || s.Xi(7) != 0 || s.Xi(14) != 0 || s.Param(99) != 0 {
		t.Error("out-of-range Sigma/Xi/Param read as 0")
	}
	if _, _, _, _, ok := s.Char(-1); ok {
		t.Error("Sized.Char(-1)")
	}
	if s.Height(-1) != 0 || s.Depth(-1) != 0 || s.Italic(-1) != 0 || s.Width(-1) != 0 {
		t.Error("nonexistent character dimensions read as 0")
	}
	if _, ok := s.Kern(-1, 0); ok {
		t.Error("kern of nonexistent")
	}
	if len(s.KernTable()) != len(f.KernTable()) {
		t.Error("KernTable")
	}
}

func TestNamedAccessorsAreParams(t *testing.T) {
	f := loadTestFont(t, "cmsy10")
	s, _ := f.Scale(10 * Unity)
	got := []Sp{s.Slant(), s.Space(), s.SpaceStretch(), s.SpaceShrink(), s.XHeight(), s.Quad(), s.ExtraSpace(),
		s.Num1(), s.Num2(), s.Num3(), s.Denom1(), s.Denom2(), s.Sup1(), s.Sup2(), s.Sup3(),
		s.Sub1(), s.Sub2(), s.SupDrop(), s.SubDrop(), s.Delim1(), s.Delim2(), s.AxisHeight()}
	for i, v := range got {
		if v != s.Param(i+1) || v != s.Sigma(i+1) {
			t.Errorf("sigma%d accessor = %d, param = %d", i+1, v, s.Param(i+1))
		}
	}
	e, _ := loadTestFont(t, "cmex10").Scale(10 * Unity)
	xi := []Sp{e.DefaultRuleThickness(), e.BigOpSpacing1(), e.BigOpSpacing2(), e.BigOpSpacing3(), e.BigOpSpacing4(), e.BigOpSpacing5()}
	for i, v := range xi {
		if v != e.Xi(8+i) || v != e.Param(8+i) || v == 0 {
			t.Errorf("xi%d accessor = %d", 8+i, v)
		}
	}
}

func BenchmarkParseCmsy10(b *testing.B) {
	data := readTestFile(b, "cmsy10")
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		if _, err := Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkScaleCmsy10(b *testing.B) {
	f, err := Parse(readTestFile(b, "cmsy10"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := f.Scale(10 * Unity); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int32
		want string
	}{{0, "0.0"}, {65536, "1.0"}, {1, "0.00002"}, {-32768, "-0.5"}, {26213, "0.39998"}} {
		if got := printScaled(c.sp); got != c.want {
			t.Errorf("printScaled(%d) = %s, want %s", c.sp, got, c.want)
		}
	}
}
