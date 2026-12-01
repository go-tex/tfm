package tfm

import "strings"

// Parameter numbers of a math symbols font (family 2, TeXbook Appendix G
// sigma_1..sigma_22; tftopl.web §"Output the name of parameter i").
const (
	ParamSlant        = 1  // sigma1
	ParamSpace        = 2  // sigma2
	ParamSpaceStretch = 3  // sigma3
	ParamSpaceShrink  = 4  // sigma4
	ParamXHeight      = 5  // sigma5
	ParamQuad         = 6  // sigma6
	ParamExtraSpace   = 7  // sigma7
	ParamNum1         = 8  // sigma8
	ParamNum2         = 9  // sigma9
	ParamNum3         = 10 // sigma10
	ParamDenom1       = 11 // sigma11
	ParamDenom2       = 12 // sigma12
	ParamSup1         = 13 // sigma13
	ParamSup2         = 14 // sigma14
	ParamSup3         = 15 // sigma15
	ParamSub1         = 16 // sigma16
	ParamSub2         = 17 // sigma17
	ParamSupDrop      = 18 // sigma18
	ParamSubDrop      = 19 // sigma19
	ParamDelim1       = 20 // sigma20
	ParamDelim2       = 21 // sigma21
	ParamAxisHeight   = 22 // sigma22
)

// Parameter numbers of a math extension font (family 3, xi_8..xi_13).
const (
	ParamDefaultRuleThickness = 8  // xi8
	ParamBigOpSpacing1        = 9  // xi9
	ParamBigOpSpacing2        = 10 // xi10
	ParamBigOpSpacing3        = 11 // xi11
	ParamBigOpSpacing4        = 12 // xi12
	ParamBigOpSpacing5        = 13 // xi13
)

// Parameter counts TeX demands of a math font (tex.web §1195, total_mathsy_params
// and total_mathex_params).
const (
	MathSymbolsParams   = 22
	MathExtensionParams = 13
)

func (f *Font) scheme(suffix string) bool {
	return strings.HasPrefix(strings.ToUpper(f.CodingScheme), "TEX MATH "+suffix)
}

// IsMathSymbols reports whether the coding scheme is "TeX math symbols"
// (tftopl.web §"Set the true font_type").
func (f *Font) IsMathSymbols() bool { return f.scheme("SY") }

// IsMathExtension reports whether the coding scheme is "TeX math extension".
func (f *Font) IsMathExtension() bool { return f.scheme("EX") }

// HasMathSymbolsParams reports whether the font has the 22 parameters TeX
// requires of family 2.
func (f *Font) HasMathSymbolsParams() bool { return len(f.param) >= MathSymbolsParams }

// HasMathExtensionParams reports whether the font has the 13 parameters TeX
// requires of family 3.
func (f *Font) HasMathExtensionParams() bool { return len(f.param) >= MathExtensionParams }

// Sigma returns TeXbook parameter sigma_n, 1 <= n <= 22, of a family 2 font,
// in sp. It is 0 outside that range or beyond the font's parameters.
func (s *Sized) Sigma(n int) Sp {
	if n < 1 || n > MathSymbolsParams {
		return 0
	}
	return s.Param(n)
}

// Xi returns TeXbook parameter xi_n, 8 <= n <= 13, of a family 3 font, in
// sp. It is 0 outside that range or beyond the font's parameters.
func (s *Sized) Xi(n int) Sp {
	if n < ParamDefaultRuleThickness || n > MathExtensionParams {
		return 0
	}
	return s.Param(n)
}

// The general text parameters (all fonts).

func (s *Sized) Slant() Sp        { return s.Param(ParamSlant) }
func (s *Sized) Space() Sp        { return s.Param(ParamSpace) }
func (s *Sized) SpaceStretch() Sp { return s.Param(ParamSpaceStretch) }
func (s *Sized) SpaceShrink() Sp  { return s.Param(ParamSpaceShrink) }
func (s *Sized) XHeight() Sp      { return s.Param(ParamXHeight) }
func (s *Sized) Quad() Sp         { return s.Param(ParamQuad) }
func (s *Sized) ExtraSpace() Sp   { return s.Param(ParamExtraSpace) }

// The family 2 parameters sigma_8..sigma_22.

func (s *Sized) Num1() Sp       { return s.Param(ParamNum1) }
func (s *Sized) Num2() Sp       { return s.Param(ParamNum2) }
func (s *Sized) Num3() Sp       { return s.Param(ParamNum3) }
func (s *Sized) Denom1() Sp     { return s.Param(ParamDenom1) }
func (s *Sized) Denom2() Sp     { return s.Param(ParamDenom2) }
func (s *Sized) Sup1() Sp       { return s.Param(ParamSup1) }
func (s *Sized) Sup2() Sp       { return s.Param(ParamSup2) }
func (s *Sized) Sup3() Sp       { return s.Param(ParamSup3) }
func (s *Sized) Sub1() Sp       { return s.Param(ParamSub1) }
func (s *Sized) Sub2() Sp       { return s.Param(ParamSub2) }
func (s *Sized) SupDrop() Sp    { return s.Param(ParamSupDrop) }
func (s *Sized) SubDrop() Sp    { return s.Param(ParamSubDrop) }
func (s *Sized) Delim1() Sp     { return s.Param(ParamDelim1) }
func (s *Sized) Delim2() Sp     { return s.Param(ParamDelim2) }
func (s *Sized) AxisHeight() Sp { return s.Param(ParamAxisHeight) }

// The family 3 parameters xi_8..xi_13.

func (s *Sized) DefaultRuleThickness() Sp { return s.Param(ParamDefaultRuleThickness) }
func (s *Sized) BigOpSpacing1() Sp        { return s.Param(ParamBigOpSpacing1) }
func (s *Sized) BigOpSpacing2() Sp        { return s.Param(ParamBigOpSpacing2) }
func (s *Sized) BigOpSpacing3() Sp        { return s.Param(ParamBigOpSpacing3) }
func (s *Sized) BigOpSpacing4() Sp        { return s.Param(ParamBigOpSpacing4) }
func (s *Sized) BigOpSpacing5() Sp        { return s.Param(ParamBigOpSpacing5) }
