// Package tfm reads TeX Font Metric (.tfm) files.
//
// The reader is pure Go and validates a file the way TeX itself does
// (tex.web §560-§575, "Read and check the font data") and the way TFtoPL does
// (tftopl.web §§1-80): every length field is checked against the size of the
// input before anything is allocated, every table index is checked against
// its table, and a malformed file yields an error, never a panic.
//
// Dimensions are stored as fix_words (Fix, design-size units times 2^20).
// Font.Scale turns them into scaled points (Sp) with the exact integer
// arithmetic of tex.web's store_scaled (§571-§572), so that a scaled value is
// bit-identical to the sp TeX computes for the same font at the same size.
package tfm

import (
	"errors"
	"fmt"
)

// Fix is a TFM fix_word: a signed 32-bit binary fraction with 12 bits to the
// left of the binary point, measured in design-size units (tftopl.web §10).
type Fix int32

// Sp is a TeX scaled point, 2^-16 of a TeX point (tex.web §101).
type Sp int32

// Unity is one TeX point in sp.
const Unity Sp = 1 << 16

// MaxAtSize is the exclusive upper bound of a font size: 2048pt
// (tex.web §1259, "Improper at size").
const MaxAtSize Sp = 1 << 27

// ErrMalformed is wrapped by every error Parse and Scale report for an input
// that is not a valid TFM file.
var ErrMalformed = errors.New("tfm: malformed file")

func bad(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMalformed, fmt.Sprintf(format, args...))
}

// Tag is the 2-bit tag of a char_info word (tftopl.web §14).
type Tag uint8

// The four tags.
const (
	NoTag   Tag = 0 // remainder is unused
	LigTag  Tag = 1 // the character has a lig/kern program
	ListTag Tag = 2 // the character has a successor in a charlist
	ExtTag  Tag = 3 // the character is extensible
)

// charInfo is one unpacked char_info word.
type charInfo struct {
	wi, hi, di, ii uint8 // width, height, depth, italic indexes
	tag            Tag
	rem            uint8
}

// LigKern is one instruction of the lig/kern program (tftopl.web §15).
type LigKern struct {
	SkipByte  uint8 // 128 or more: final step; otherwise steps to skip
	NextChar  uint8 // the instruction applies if this character follows
	OpByte    uint8 // below 128: ligature step; 128 or more: kern step
	Remainder uint8
}

// IsKern reports whether the instruction is a kern step.
func (l LigKern) IsKern() bool { return l.OpByte >= 128 }

// KernIndex is the index in the kern table of a kern step.
func (l LigKern) KernIndex() int { return 256*int(l.OpByte-128) + int(l.Remainder) }

// Extensible is an extensible recipe (tftopl.web §16). A zero Top, Mid or Bot
// means the piece is absent; Rep is always present.
type Extensible struct{ Top, Mid, Bot, Rep uint8 }

// Font is a parsed TFM file. All dimensions are Fix values in design-size
// units; use Scale to obtain scaled points.
type Font struct {
	// Checksum is header[0].
	Checksum uint32
	// DesignSize is header[1] in sp, truncated as tex.web §568 does (z).
	DesignSize Sp
	// DesignSizeFix is header[1] exactly, in points times 2^20.
	DesignSizeFix Fix
	// CodingScheme is the BCPL string of header[2..11], or "" when the header
	// is shorter than 12 words.
	CodingScheme string
	// Family is the BCPL string of header[12..16], or "" when the header is
	// shorter than 17 words.
	Family string
	// BC and EC are the smallest and largest character codes; BC=1, EC=0
	// denotes an empty font (tex.web §565).
	BC, EC int
	// BoundaryChar is the right boundary character, or -1.
	BoundaryChar int
	// LeftBoundaryStart is the lig/kern index of the left boundary program, or -1.
	LeftBoundaryStart int

	chars  []charInfo // EC-BC+1 entries
	width  []Fix
	height []Fix
	depth  []Fix
	italic []Fix
	lig    []LigKern
	kern   []Fix
	exten  []Extensible
	param  []Fix // param[0] is parameter 1
}

func be16(b []byte) int { return int(b[0])<<8 | int(b[1]) }

func fixAt(b []byte) Fix {
	return Fix(int32(uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])))
}

// bcpl decodes a BCPL string whose length byte is first, in a field of n
// bytes including the length byte (tftopl.web §50, check_BCPL).
func bcpl(b []byte, n int) string {
	l := int(b[0])
	if l >= n {
		l = n - 1 // tftopl shortens an over-long string
	}
	return string(b[1 : 1+l])
}

// Parse decodes and validates a TFM file. Trailing bytes after the length
// the file states are ignored, as TeX ignores them (tex.web §575).
func Parse(data []byte) (*Font, error) {
	if len(data) < 24 {
		return nil, bad("%d bytes is shorter than the 24-byte preamble", len(data))
	}
	var h [12]int
	for i := range h {
		if data[2*i] > 127 {
			return nil, bad("subfile size %d is negative", i)
		}
		h[i] = be16(data[2*i:])
	}
	lf, lh, bc, ec := h[0], h[1], h[2], h[3]
	nw, nh, nd, ni, nl, nk, ne, np := h[4], h[5], h[6], h[7], h[8], h[9], h[10], h[11]
	if bc > ec+1 || ec > 255 {
		return nil, bad("character code range %d..%d is illegal", bc, ec)
	}
	if bc > 255 { // bc=256 and ec=255: an empty font
		bc, ec = 1, 0
	}
	if lh < 2 {
		return nil, bad("header length %d is below 2", lh)
	}
	if nw == 0 || nh == 0 || nd == 0 || ni == 0 {
		return nil, bad("incomplete subfiles for character dimensions")
	}
	if ne > 256 { // stricter than TeX (tftopl.web's limit): such a file is refused

		return nil, bad("%d extensible recipes", ne)
	}
	nc := ec - bc + 1
	if lf != 6+lh+nc+nw+nh+nd+ni+nl+nk+ne+np {
		return nil, bad("subfile sizes do not add up to the stated length %d", lf)
	}
	// The one bound that guards every allocation below: the file must really
	// hold the 4*lf bytes it claims (tftopl.web §"The file has fewer bytes").
	if len(data) < 4*lf {
		return nil, bad("file has %d bytes, fewer than the %d it claims", len(data), 4*lf)
	}
	data = data[:4*lf]

	f := &Font{BC: bc, EC: ec, BoundaryChar: -1, LeftBoundaryStart: -1}
	hdr := data[24 : 24+4*lh]
	f.Checksum = uint32(hdr[0])<<24 | uint32(hdr[1])<<16 | uint32(hdr[2])<<8 | uint32(hdr[3])
	if hdr[4] > 127 {
		return nil, bad("negative design size")
	}
	f.DesignSizeFix = fixAt(hdr[4:])
	f.DesignSize = Sp(int32(f.DesignSizeFix) >> 4)
	if f.DesignSize < Unity {
		return nil, bad("design size is below 1pt")
	}
	if lh >= 12 {
		f.CodingScheme = bcpl(hdr[8:], 40)
	}
	if lh >= 17 {
		f.Family = bcpl(hdr[48:], 20)
	}

	// Section bases, in bytes (tftopl.web §"Compute the base addresses").
	p := 24 + 4*lh
	charB := data[p : p+4*nc]
	p += 4 * nc
	fixes := make([]Fix, nw+nh+nd+ni+nk+np)
	chars := make([]charInfo, nc)
	f.chars = chars
	k := 0
	take := func(n int, src []byte, name string, scaled bool) ([]Fix, error) {
		out := fixes[k : k+n : k+n]
		k += n
		for i := range out {
			out[i] = fixAt(src[4*i:])
			// Only the design size and the slant may have a first byte other
			// than 0 or 255 (tftopl.web §10; tex.web store_scaled aborts).
			if scaled {
				if t := uint32(out[i]) >> 24; t != 0 && t != 255 {
					return nil, bad("%s %d is not below 16 design sizes in magnitude", name, i)
				}
			}
		}
		return out, nil
	}
	var err error
	if f.width, err = take(nw, data[p:], "width", true); err != nil {
		return nil, err
	}
	p += 4 * nw
	if f.height, err = take(nh, data[p:], "height", true); err != nil {
		return nil, err
	}
	p += 4 * nh
	if f.depth, err = take(nd, data[p:], "depth", true); err != nil {
		return nil, err
	}
	p += 4 * nd
	if f.italic, err = take(ni, data[p:], "italic correction", true); err != nil {
		return nil, err
	}
	p += 4 * ni
	// width[0], height[0], depth[0] and italic[0] must scale to zero; TeX
	// tests the scaled values, so Scale does (tftopl only warns).
	ligB := data[p : p+4*nl]
	p += 4 * nl
	if f.kern, err = take(nk, data[p:], "kern", true); err != nil {
		return nil, err
	}
	p += 4 * nk
	extB := data[p : p+4*ne]
	p += 4 * ne
	// Parameters: the first (slant) is a pure number and is not range-checked.
	f.param = fixes[k : k+np : k+np]
	for i := range f.param {
		f.param[i] = fixAt(data[p+4*i:])
		if t := uint32(f.param[i]) >> 24; i > 0 && t != 0 && t != 255 {
			return nil, bad("parameter %d is not below 16 design sizes in magnitude", i+1)
		}
	}

	// Character data (tex.web §570), including the charlist cycle check.
	for i := range chars {
		w := charB[4*i : 4*i+4]
		c := charInfo{wi: w[0], hi: w[1] >> 4, di: w[1] & 15, ii: w[2] >> 2, tag: Tag(w[2] & 3), rem: w[3]}
		if int(c.wi) >= nw || int(c.hi) >= nh || int(c.di) >= nd || int(c.ii) >= ni {
			return nil, bad("character %d has a dimension index out of range", bc+i)
		}
		switch c.tag {
		case LigTag:
			if int(c.rem) >= nl {
				return nil, bad("character %d lig/kern start %d is beyond the program", bc+i, c.rem)
			}
		case ExtTag:
			if int(c.rem) >= ne {
				return nil, bad("character %d extensible recipe %d does not exist", bc+i, c.rem)
			}
		}
		chars[i] = c
	}
	for i, c := range chars {
		if c.tag != ListTag {
			continue
		}
		cur := bc + i
		d := int(c.rem)
		for d < cur {
			if d < bc || d > ec {
				return nil, bad("charlist of character %d leaves the font", cur)
			}
			q := chars[d-bc]
			if q.tag != ListTag {
				break
			}
			d = int(q.rem)
		}
		if d < bc || d > ec {
			return nil, bad("charlist of character %d leaves the font", cur)
		}
		if d == cur {
			return nil, bad("cycle in the charlist of character %d", cur)
		}
	}

	// Lig/kern program (tex.web §573).
	if nl > 0 {
		f.lig = make([]LigKern, nl)
		bchar := 256
		var a, b, c, d int
		for i := range f.lig {
			a, b, c, d = int(ligB[4*i]), int(ligB[4*i+1]), int(ligB[4*i+2]), int(ligB[4*i+3])
			f.lig[i] = LigKern{uint8(a), uint8(b), uint8(c), uint8(d)}
			if a > 128 {
				if 256*c+d >= nl {
					return nil, bad("lig/kern step %d jumps beyond the program", i)
				}
				if a == 255 && i == 0 {
					bchar = b
				}
				continue
			}
			if b != bchar && !f.Exists(b) {
				return nil, bad("lig/kern step %d names nonexistent character %d", i, b)
			}
			if c < 128 {
				if !f.Exists(d) {
					return nil, bad("lig/kern step %d produces nonexistent character %d", i, d)
				}
			} else if 256*(c-128)+d >= nk {
				return nil, bad("lig/kern step %d kern index is beyond the kern table", i)
			}
			if a < 128 && i+a+1 >= nl {
				return nil, bad("lig/kern step %d skips too far", i)
			}
		}
		if bchar < 256 {
			f.BoundaryChar = bchar
		}
		if a == 255 {
			if l := 256*c + d; l < nl {
				f.LeftBoundaryStart = l
			}
		}
	}

	// Extensible recipes (tex.web §574).
	if ne > 0 {
		f.exten = make([]Extensible, ne)
		for i := range f.exten {
			e := Extensible{extB[4*i], extB[4*i+1], extB[4*i+2], extB[4*i+3]}
			for j, v := range [4]uint8{e.Top, e.Mid, e.Bot, e.Rep} {
				if (v != 0 || j == 3) && !f.Exists(int(v)) {
					return nil, bad("extensible recipe %d involves nonexistent character %d", i, v)
				}
			}
			f.exten[i] = e
		}
	}
	return f, nil
}

// Exists reports whether character c is in the font: between BC and EC with
// a nonzero width index (tftopl.web §"nonexistent").
func (f *Font) Exists(c int) bool {
	return c >= f.BC && c <= f.EC && c-f.BC < len(f.chars) && f.chars[c-f.BC].wi != 0
}

// CharMetrics are the four dimensions of a character, in Fix units.
type CharMetrics struct{ Width, Height, Depth, Italic Fix }

// Char returns the dimensions of character c.
func (f *Font) Char(c int) (CharMetrics, bool) {
	if !f.Exists(c) {
		return CharMetrics{}, false
	}
	ci := f.chars[c-f.BC]
	return CharMetrics{f.width[ci.wi], f.height[ci.hi], f.depth[ci.di], f.italic[ci.ii]}, true
}

// Tag returns the tag of character c, or NoTag when it does not exist.
func (f *Font) Tag(c int) Tag {
	if !f.Exists(c) {
		return NoTag
	}
	return f.chars[c-f.BC].tag
}

// NextLarger returns the next character of the charlist c belongs to.
func (f *Font) NextLarger(c int) (int, bool) {
	if f.Tag(c) != ListTag {
		return 0, false
	}
	return int(f.chars[c-f.BC].rem), true
}

// Extensible returns the extensible recipe of character c.
func (f *Font) Extensible(c int) (Extensible, bool) {
	if f.Tag(c) != ExtTag {
		return Extensible{}, false
	}
	return f.exten[f.chars[c-f.BC].rem], true
}

// LigKernStart returns the index of the first lig/kern instruction of
// character c, following the indirection of a first step whose skip byte is
// above 128 (tftopl.web §15).
func (f *Font) LigKernStart(c int) (int, bool) {
	if f.Tag(c) != LigTag {
		return 0, false
	}
	i := int(f.chars[c-f.BC].rem)
	if s := f.lig[i]; s.SkipByte > 128 {
		i = 256*int(s.OpByte) + int(s.Remainder)
	}
	return i, true
}

// LigKernProgram returns the lig/kern table.
func (f *Font) LigKernProgram() []LigKern { return f.lig }

// KernTable returns the kern table in Fix units.
func (f *Font) KernTable() []Fix { return f.kern }

// Kern returns the kern between c and next, if the lig/kern program of c
// reaches a kern step for next before any ligature step for it.
func (f *Font) Kern(c, next int) (Fix, bool) {
	i, ok := f.kernIndex(c, next)
	if !ok {
		return 0, false
	}
	return f.kern[i], true
}

// kernIndex is the kern-table index Kern reads.
func (f *Font) kernIndex(c, next int) (int, bool) {
	i, ok := f.LigKernStart(c)
	if !ok {
		return 0, false
	}
	for {
		s := f.lig[i]
		// A jump step (skip byte above 128) is never a kern and has skip >= 128,
		// so it ends the search through the two tests below.
		if int(s.NextChar) == next {
			if s.IsKern() {
				return s.KernIndex(), true
			}
			return 0, false
		}
		if s.SkipByte >= 128 {
			return 0, false
		}
		i += int(s.SkipByte) + 1
	}
}

// NumParams is np, the number of parameter words.
func (f *Font) NumParams() int { return len(f.param) }

// Param returns parameter i (1-based) in Fix units; 0 beyond NumParams.
// Parameter 1, the slant, is a pure number.
func (f *Font) Param(i int) Fix {
	if i < 1 || i > len(f.param) {
		return 0
	}
	return f.param[i-1]
}
