package tfm

// Sized is a Font at one size, with every dimension in scaled points. The
// values are computed by tex.web's store_scaled (§571-§572) and are
// bit-identical to the sp TeX stores for the same font at the same size.
type Sized struct {
	// Font is the parsed file.
	Font *Font
	// Size is the font size in sp (TeX's z, "at" size).
	Size Sp

	width, height, depth, italic []Sp
	kern                         []Sp
	param                        []Sp // param[0] is parameter 1
}

// Scale loads the font at the given size, as `\font\f=name at <size>`
// does. The size must be positive and below 2048pt (tex.web §1259).
func (f *Font) Scale(at Sp) (*Sized, error) {
	if at <= 0 || at >= MaxAtSize {
		return nil, bad("size %d sp is not in (0, 2048pt)", at)
	}
	// One slab holds every scaled table.
	n := len(f.width) + len(f.height) + len(f.depth) + len(f.italic) + len(f.kern) + len(f.param)
	slab := make([]Sp, n)
	s := &Sized{Font: f, Size: at}
	carve := func(src []Fix) []Sp {
		dst := slab[:len(src):len(src)]
		slab = slab[len(src):]
		return dst
	}
	s.width, s.height, s.depth, s.italic = carve(f.width), carve(f.height), carve(f.depth), carve(f.italic)
	s.kern, s.param = carve(f.kern), carve(f.param)

	// "Replace z by z' and compute alpha, beta" (tex.web §572).
	z := int64(at)
	alpha := int64(16)
	for z >= 1<<23 {
		z /= 2
		alpha += alpha
	}
	beta := 256 / alpha
	alpha *= z
	scale := func(dst []Sp, src []Fix) {
		for i, x := range src {
			dst[i] = storeScaled(x, z, alpha, beta)
		}
	}
	scale(s.width, f.width)
	scale(s.height, f.height)
	scale(s.depth, f.depth)
	scale(s.italic, f.italic)
	scale(s.kern, f.kern)
	if len(s.width) == 0 || len(s.height) == 0 || len(s.depth) == 0 || len(s.italic) == 0 {
		return nil, bad("font has no dimension tables (not made by Parse)")
	}
	if s.width[0] != 0 || s.height[0] != 0 || s.depth[0] != 0 || s.italic[0] != 0 {
		return nil, bad("width[0], height[0], depth[0] and italic[0] must scale to zero")
	}
	for i, x := range f.param {
		if i == 0 {
			// The slant is a pure number (tex.web §575): its fix_word
			// shifted right by 4, with the sign kept.
			s.param[0] = Sp(int32(x) >> 4)
			continue
		}
		s.param[i] = storeScaled(x, z, alpha, beta)
	}
	return s, nil
}

// ScaleDesign loads the font at its design size.
func (f *Font) ScaleDesign() (*Sized, error) { return f.Scale(f.DesignSize) }

// ScaleMag loads the font as `scaled <mag>` does: the design size times
// mag/1000, by tex.web's xn_over_d (§107). mag must be in 1..32768.
func (f *Font) ScaleMag(mag int) (*Sized, error) {
	if mag <= 0 || mag > 32768 {
		return nil, bad("magnification %d is not in 1..32768", mag)
	}
	z, ok := xnOverD(int64(f.DesignSize), int64(mag), 1000)
	if !ok {
		return nil, bad("design size times %d/1000 overflows", mag)
	}
	return f.Scale(Sp(z))
}

// xnOverD is tex.web §107 for x >= 0; ok is false where TeX sets arith_error.
func xnOverD(x, n, d int64) (int64, bool) {
	t := (x % 32768) * n
	u := (x/32768)*n + t/32768
	v := (u%d)*32768 + t%32768
	if u/d >= 32768 {
		return 0, false
	}
	return 32768*(u/d) + v/d, true
}

// storeScaled is the body of store_scaled (tex.web §571) for a fix_word whose
// first byte, 0 or 255, Parse has already validated.
func storeScaled(x Fix, z, alpha, beta int64) Sp {
	u := uint32(x)
	a, b, c, d := int64(u>>24), int64(u>>16&255), int64(u>>8&255), int64(u&255)
	sw := (((((d * z) / 256) + (c * z)) / 256) + (b * z)) / beta
	if a == 255 {
		sw -= alpha
	}
	return Sp(sw)
}

// Char returns the scaled dimensions of character c.
func (s *Sized) Char(c int) (width, height, depth, italic Sp, ok bool) {
	if !s.Font.Exists(c) {
		return 0, 0, 0, 0, false
	}
	ci := s.Font.chars[c-s.Font.BC]
	return s.width[ci.wi], s.height[ci.hi], s.depth[ci.di], s.italic[ci.ii], true
}

// Width, Height, Depth and Italic return one dimension of character c, or 0
// if the character does not exist.
func (s *Sized) Width(c int) Sp  { w, _, _, _, _ := s.Char(c); return w }
func (s *Sized) Height(c int) Sp { _, h, _, _, _ := s.Char(c); return h }
func (s *Sized) Depth(c int) Sp  { _, _, d, _, _ := s.Char(c); return d }
func (s *Sized) Italic(c int) Sp { _, _, _, i, _ := s.Char(c); return i }

// Kern returns the scaled kern between c and next.
func (s *Sized) Kern(c, next int) (Sp, bool) {
	i, ok := s.Font.kernIndex(c, next)
	if !ok {
		return 0, false
	}
	return s.kern[i], true
}

// KernTable returns the scaled kern table.
func (s *Sized) KernTable() []Sp { return s.kern }

// Param returns \fontdimen i (1-based) in sp. Like TeX it reads 0 for the
// parameters 2..7 a short font lacks; beyond that it also reads 0.
func (s *Sized) Param(i int) Sp {
	if i < 1 || i > len(s.param) {
		return 0
	}
	return s.param[i-1]
}
