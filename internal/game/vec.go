package game

import "math"

// V3 is a minimal 3D vector. Plain struct so it copies cheaply and json-encodes
// through Arr().
type V3 struct{ X, Y, Z float64 }

func (a V3) Add(b V3) V3      { return V3{a.X + b.X, a.Y + b.Y, a.Z + b.Z} }
func (a V3) Sub(b V3) V3      { return V3{a.X - b.X, a.Y - b.Y, a.Z - b.Z} }
func (a V3) Mul(s float64) V3 { return V3{a.X * s, a.Y * s, a.Z * s} }
func (a V3) Dot(b V3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func (a V3) Len() float64     { return math.Sqrt(a.Dot(a)) }
func (a V3) Arr() [3]float64  { return [3]float64{r3(a.X), r3(a.Y), r3(a.Z)} }

func (a V3) Cross(b V3) V3 {
	return V3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}

func (a V3) Norm() V3 {
	if l := a.Len(); l > 1e-9 {
		return a.Mul(1 / l)
	}
	return V3{}
}

// Rej drops the part of a that points along n (n must be unit length).
func (a V3) Rej(n V3) V3 { return a.Sub(n.Mul(a.Dot(n))) }

func (a V3) ClampLen(max float64) V3 {
	if l := a.Len(); l > max {
		return a.Mul(max / l)
	}
	return a
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func r3(v float64) float64 { return math.Round(v*1000) / 1000 }
