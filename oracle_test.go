package tfm

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The oracle is TeX itself: tectonic 0.17.0 (XeTeX) loads the same .tfm files
// and prints what it stored. testdata/tectonic-0.17.0.oracle holds those
// values; `go test -run TestOracle -update-oracle` regenerates it by running
// tectonic (it needs the tectonic on PATH and its bundle).
var updateOracle = flag.Bool("update-oracle", false, "regenerate testdata/tectonic-0.17.0.oracle with tectonic")

const oraclePath = "testdata/tectonic-0.17.0.oracle"

type oracleFont struct {
	name  string
	atPt  []int  // sizes in pt; 0 means the design size
	chars string // "all" or "every7"
}

var oracleFonts = []oracleFont{
	{"cmsy10", []int{7, 10, 12, 127, 128, 200, 1000, 2047}, "all"}, // 128pt+ takes TeX's halving path
	{"cmsy7", []int{0}, "all"},
	{"cmsy5", []int{0}, "all"},
	{"cmex10", []int{10, 12, 300, 2047}, "all"},
	{"cmmi10", []int{10, 5}, "every7"},
	{"cmr10", []int{10, 17}, "every7"},
}

type oracleQuery struct {
	font   string
	size   Sp
	kind   string // param, wd, ht, dp, ic, pair
	a, b   int
	expect Sp // filled by the log or by the golden file
}

// printScaled is tex.web §103: the shortest decimal that rounds back to s.
func printScaled(s int32) string {
	var sb strings.Builder
	if s < 0 {
		sb.WriteByte('-')
		s = -s
	}
	fmt.Fprintf(&sb, "%d.", s/65536)
	s = 10*(s%65536) + 5
	delta := int32(10)
	for {
		if delta > 65536 {
			s = s + 32768 - 50000
		}
		sb.WriteByte(byte('0' + s/65536))
		s = 10 * (s % 65536)
		delta *= 10
		if s <= delta {
			break
		}
	}
	return sb.String()
}

// parsePt turns TeX's "3.01389pt" into sp, and refuses it unless TeX's own
// print_scaled gives the same text back (so the decimal is unambiguous).
func parsePt(t *testing.T, txt string) Sp {
	t.Helper()
	v, err := strconv.ParseFloat(strings.TrimSuffix(txt, "pt"), 64)
	if err != nil {
		t.Fatalf("bad dimension %q: %v", txt, err)
	}
	sp := Sp(int32(roundHalfAway(v * 65536)))
	if got := printScaled(int32(sp)) + "pt"; got != txt {
		t.Fatalf("dimension %q is not print_scaled of %d sp (%s)", txt, sp, got)
	}
	return sp
}

func roundHalfAway(v float64) float64 {
	if v < 0 {
		return -float64(int64(-v + 0.5))
	}
	return float64(int64(v + 0.5))
}

func loadTestFont(t *testing.T, name string) *Font {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name+".tfm"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f
}

// queries lists what to ask TeX, derived from our own parse of the file.
func oracleQueries(t *testing.T) []oracleQuery {
	var qs []oracleQuery
	for _, of := range oracleFonts {
		f := loadTestFont(t, of.name)
		for _, pt := range of.atPt {
			size := f.DesignSize
			if pt > 0 {
				size = Sp(pt) * Unity
			}
			for i := 1; i <= f.NumParams(); i++ {
				qs = append(qs, oracleQuery{font: of.name, size: size, kind: "param", a: i})
			}
			n := 0
			for c := f.BC; c <= f.EC; c++ {
				if !f.Exists(c) {
					continue
				}
				n++
				if of.chars == "every7" && n%7 != 0 {
					continue
				}
				for _, k := range []string{"wd", "ht", "dp", "ic"} {
					qs = append(qs, oracleQuery{font: of.name, size: size, kind: k, a: c})
				}
				if of.chars == "every7" {
					cnt := 0
					for d := f.BC; d <= f.EC && cnt < 3; d++ {
						if _, ok := f.Kern(c, d); ok && f.Exists(d) {
							qs = append(qs, oracleQuery{font: of.name, size: size, kind: "pair", a: c, b: d})
							cnt++
						}
					}
				}
			}
		}
	}
	return qs
}

func sizeSpec(s Sp) string {
	return printScaled(int32(s)) + "pt"
}

// texSource builds the TeX file that prints one dimension per query, in order.
func texSource(qs []oracleQuery) string {
	var sb strings.Builder
	sb.WriteString("\\scrollmode\n")
	cur := ""
	for _, q := range qs {
		key := q.font + "@" + sizeSpec(q.size)
		if key != cur {
			fmt.Fprintf(&sb, "\\font\\f=%s at %s\n", q.font, sizeSpec(q.size))
			cur = key
		}
		switch q.kind {
		case "param":
			fmt.Fprintf(&sb, "\\showthe\\fontdimen%d\\f\n", q.a)
		case "wd":
			fmt.Fprintf(&sb, "\\setbox0\\hbox{\\f\\char%d}\\showthe\\wd0\n", q.a)
		case "ht":
			fmt.Fprintf(&sb, "\\showthe\\fontcharht\\f %d\n", q.a)
		case "dp":
			fmt.Fprintf(&sb, "\\showthe\\fontchardp\\f %d\n", q.a)
		case "ic":
			fmt.Fprintf(&sb, "\\showthe\\fontcharic\\f %d\n", q.a)
		case "pair":
			fmt.Fprintf(&sb, "\\setbox0\\hbox{\\f\\char%d\\char%d}\\showthe\\wd0\n", q.a, q.b)
		}
	}
	sb.WriteString("\\csname @@end\\endcsname\n")
	return sb.String()
}

var showRE = regexp.MustCompile(`(?m)^> (-?[0-9.]+pt)\.$`)

func runTectonic(t *testing.T, qs []oracleQuery) []Sp {
	t.Helper()
	exe, err := exec.LookPath("tectonic")
	if err != nil {
		t.Skip("tectonic not on PATH")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "q.tex"), []byte(texSource(qs)), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-X", "compile", "-Z", "continue-on-errors", "--keep-logs", "--outfmt", "xdv", "q.tex")
	cmd.Dir = dir
	cmd.Stdin = nil
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tectonic: %v\n%s", err, out)
	}
	log, err := os.ReadFile(filepath.Join(dir, "q.log"))
	if err != nil {
		t.Fatal(err)
	}
	m := showRE.FindAllSubmatch(log, -1)
	if len(m) != len(qs) {
		t.Fatalf("tectonic printed %d values for %d queries", len(m), len(qs))
	}
	vals := make([]Sp, len(m))
	for i := range m {
		vals[i] = parsePt(t, string(m[i][1]))
	}
	return vals
}

func writeOracle(t *testing.T, qs []oracleQuery, vals []Sp) {
	var b bytes.Buffer
	b.WriteString("# font\tsize_sp\tkind\ta\tb\tsp -- printed by tectonic 0.17.0 (\\showthe), see oracle_test.go\n")
	for i, q := range qs {
		fmt.Fprintf(&b, "%s\t%d\t%s\t%d\t%d\t%d\n", q.font, q.size, q.kind, q.a, q.b, vals[i])
	}
	if err := os.WriteFile(oraclePath, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readOracle(t *testing.T) []oracleQuery {
	fh, err := os.Open(oraclePath)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	var qs []oracleQuery
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		if len(p) != 6 {
			t.Fatalf("bad oracle line %q", line)
		}
		num := func(s string) int {
			v, err := strconv.Atoi(s)
			if err != nil {
				t.Fatalf("bad oracle line %q", line)
			}
			return v
		}
		qs = append(qs, oracleQuery{font: p[0], size: Sp(num(p[1])), kind: p[2], a: num(p[3]), b: num(p[4]), expect: Sp(num(p[5]))})
	}
	return qs
}

// ours is what this package says for the same question.
func ours(t *testing.T, fonts map[string]*Font, q oracleQuery) Sp {
	f := fonts[q.font]
	s, err := f.Scale(q.size)
	if err != nil {
		t.Fatal(err)
	}
	switch q.kind {
	case "param":
		return s.Param(q.a)
	case "wd":
		return s.Width(q.a)
	case "ht":
		return s.Height(q.a)
	case "dp":
		return s.Depth(q.a)
	case "ic":
		return s.Italic(q.a)
	case "pair":
		k, ok := s.Kern(q.a, q.b)
		if !ok {
			t.Fatalf("%s: no kern for %d %d", q.font, q.a, q.b)
		}
		return s.Width(q.a) + s.Width(q.b) + k
	}
	t.Fatalf("unknown kind %q", q.kind)
	return 0
}

// TestOracleTectonic compares every dimension against what TeX stored.
//
// gotex:reference tectonic 0.17.0 -- testdata/tectonic-0.17.0.oracle is its \showthe output for the fonts in oracleFonts
func TestOracleTectonic(t *testing.T) {
	if *updateOracle {
		qs := oracleQueries(t)
		writeOracle(t, qs, runTectonic(t, qs))
	}
	fonts := map[string]*Font{}
	for _, of := range oracleFonts {
		fonts[of.name] = loadTestFont(t, of.name)
	}
	qs := readOracle(t)
	if len(qs) < 2000 {
		t.Fatalf("oracle has only %d values", len(qs))
	}
	bad := 0
	for _, q := range qs {
		if got := ours(t, fonts, q); got != q.expect {
			bad++
			if bad <= 10 {
				t.Errorf("%s at %d sp: %s %d %d: ours %d sp, TeX %d sp", q.font, q.size, q.kind, q.a, q.b, got, q.expect)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d values differ from TeX", bad, len(qs))
	}
}

// TestOracleNamedValues pins the named accessors to the values TeX prints for
// cmsy10 and cmex10 (also in the golden file, here spelled out).
//
// gotex:reference tectonic 0.17.0 -- values read from `\showthe\fontdimen N\f` of this machine's tectonic
func TestOracleNamedValues(t *testing.T) {
	cases := []struct {
		font string
		at   Sp
		get  func(*Sized) Sp
		want string // as TeX prints it
	}{
		{"cmsy10", 7 * Unity, func(s *Sized) Sp { return s.XHeight() }, "3.01389pt"},
		{"cmsy10", 7 * Unity, func(s *Sized) Sp { return s.Quad() }, "7.00002pt"},
		{"cmsy10", 10 * Unity, func(s *Sized) Sp { return s.Sigma(5) }, "4.30554pt"},
		{"cmex10", 10 * Unity, func(s *Sized) Sp { return s.Xi(8) }, "0.39998pt"},
	}
	for _, c := range cases {
		s, err := loadTestFont(t, c.font).Scale(c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := printScaled(int32(c.get(s))) + "pt"; got != c.want {
			t.Errorf("%s at %d: got %s, TeX prints %s", c.font, c.at, got, c.want)
		}
	}
}
