package ssh

// Streamlined NTRU Prime 761, ported from the public domain reference
// implementation by Daniel J. Bernstein, Chitchanok Chuengsatiansup,
// Tanja Lange and Christine van Vredendaal (SUPERCOP crypto_kem/sntrup761/ref).

import (
	"crypto/sha512"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"slices"
)

const (
	sntrupP            = 761
	sntrupQ            = 4591
	sntrupW            = 286
	sntrupQ12          = (sntrupQ - 1) / 2
	sntrupRoundedBytes = 1007
	sntrupRqBytes      = 1158
	sntrupSmallBytes   = (sntrupP + 3) / 4

	sntrupPublicKeySize  = sntrupRqBytes
	sntrupCiphertextSize = sntrupRoundedBytes + 32
	sntrupSharedKeySize  = 32
)

func sntrupDivmod(x uint32, m uint16) (q uint32, r uint16) {
	v := uint32(0x80000000) / uint32(m)
	part := uint32((uint64(x) * uint64(v)) >> 31)
	x -= part * uint32(m)
	q += part
	part = uint32((uint64(x) * uint64(v)) >> 31)
	x -= part * uint32(m)
	q += part
	x -= uint32(m)
	q++
	mask := -(x >> 31)
	x += mask & uint32(m)
	q += mask
	return q, uint16(x)
}

func sntrupModSigned(x int32, m uint16) uint16 {
	_, r := sntrupDivmod(0x80000000+uint32(x), m)
	_, r2 := sntrupDivmod(0x80000000, m)
	r -= r2
	mask := -uint32(r >> 15)
	r += uint16(mask & uint32(m))
	return r
}

func f3Freeze(x int16) int8  { return int8(sntrupModSigned(int32(x)+1, 3)) - 1 }
func fqFreeze(x int32) int16 { return int16(sntrupModSigned(x+sntrupQ12, sntrupQ)) - sntrupQ12 }

func fqRecip(a int16) int16 {
	ai := a
	for i := 1; i < sntrupQ-2; i++ {
		ai = fqFreeze(int32(a) * int32(ai))
	}
	return ai
}

// nonzeroMask returns -1 if x != 0, else 0.
func nonzeroMask(x int16) int {
	v := -uint32(uint16(x))
	return -int(v >> 31)
}

// negativeMask returns -1 if x < 0, else 0.
func negativeMask(x int16) int { return -int(uint16(x) >> 15) }

func sntrupDecode(out []uint16, s []byte, m []uint16) {
	n := len(m)
	if n == 1 {
		switch {
		case m[0] == 1:
			out[0] = 0
		case m[0] <= 256:
			_, out[0] = sntrupDivmod(uint32(s[0]), m[0])
		default:
			_, out[0] = sntrupDivmod(uint32(s[0])+uint32(s[1])<<8, m[0])
		}
		return
	}
	r2 := make([]uint16, (n+1)/2)
	m2 := make([]uint16, (n+1)/2)
	bottomR := make([]uint16, n/2)
	bottomT := make([]uint32, n/2)
	i := 0
	for ; i < n-1; i += 2 {
		mm := uint32(m[i]) * uint32(m[i+1])
		switch {
		case mm > 256*16383:
			bottomT[i/2] = 256 * 256
			bottomR[i/2] = uint16(s[0]) + 256*uint16(s[1])
			s = s[2:]
			m2[i/2] = uint16((((mm + 255) >> 8) + 255) >> 8)
		case mm >= 16384:
			bottomT[i/2] = 256
			bottomR[i/2] = uint16(s[0])
			s = s[1:]
			m2[i/2] = uint16((mm + 255) >> 8)
		default:
			bottomT[i/2] = 1
			m2[i/2] = uint16(mm)
		}
	}
	if i < n {
		m2[i/2] = m[i]
	}
	sntrupDecode(r2, s, m2)
	for i = 0; i < n-1; i += 2 {
		r := uint32(bottomR[i/2]) + bottomT[i/2]*uint32(r2[i/2])
		r1, r0 := sntrupDivmod(r, m[i])
		_, r1m := sntrupDivmod(r1, m[i+1]) // only needed for invalid inputs
		out[i] = r0
		out[i+1] = r1m
	}
	if i < n {
		out[i] = r2[i/2]
	}
}

func sntrupEncode(out []byte, r, m []uint16) []byte {
	n := len(m)
	if n == 1 {
		rr, mm := r[0], uint32(m[0])
		for mm > 1 {
			out = append(out, byte(rr))
			rr >>= 8
			mm = (mm + 255) >> 8
		}
		return out
	}
	r2 := make([]uint16, (n+1)/2)
	m2 := make([]uint16, (n+1)/2)
	i := 0
	for ; i < n-1; i += 2 {
		m0 := uint32(m[i])
		rr := uint32(r[i]) + uint32(r[i+1])*m0
		mm := uint32(m[i+1]) * m0
		for mm >= 16384 {
			out = append(out, byte(rr))
			rr >>= 8
			mm = (mm + 255) >> 8
		}
		r2[i/2] = uint16(rr)
		m2[i/2] = uint16(mm)
	}
	if i < n {
		r2[i/2] = r[i]
		m2[i/2] = m[i]
	}
	return sntrupEncode(out, r2, m2)
}

type (
	sntrupSmall [sntrupP]int8
	sntrupFq    [sntrupP]int16
)

func r3Mult(h, f, g *sntrupSmall) {
	var fg [2*sntrupP - 1]int32
	for i, a := range f {
		for j, b := range g {
			fg[i+j] += int32(a) * int32(b)
		}
	}
	var t [2*sntrupP - 1]int8
	for i, v := range fg {
		t[i] = int8(sntrupModSigned(v+1, 3)) - 1
	}
	for i := 2*sntrupP - 2; i >= sntrupP; i-- {
		t[i-sntrupP] = f3Freeze(int16(t[i-sntrupP]) + int16(t[i]))
		t[i-sntrupP+1] = f3Freeze(int16(t[i-sntrupP+1]) + int16(t[i]))
	}
	copy(h[:], t[:sntrupP])
}

func r3Recip(out, in *sntrupSmall) bool {
	const n = sntrupP + 1
	var f, g, v, r [n]int8
	r[0] = 1
	f[0], f[sntrupP-1], f[sntrupP] = 1, -1, -1
	for i := range in {
		g[sntrupP-1-i] = in[i]
	}
	delta := 1
	for loop := 0; loop < 2*sntrupP-1; loop++ {
		copy(v[1:], v[:n-1])
		v[0] = 0
		sign := -int16(g[0]) * int16(f[0])
		swap := negativeMask(int16(-delta)) & nonzeroMask(int16(g[0]))
		delta ^= swap & (delta ^ -delta)
		delta++
		sm := int8(swap)
		for i := 0; i < n; i++ {
			t := sm & (f[i] ^ g[i])
			f[i] ^= t
			g[i] ^= t
			t = sm & (v[i] ^ r[i])
			v[i] ^= t
			r[i] ^= t
		}
		for i := 0; i < n; i++ {
			g[i] = f3Freeze(int16(g[i]) + sign*int16(f[i]))
			r[i] = f3Freeze(int16(r[i]) + sign*int16(v[i]))
		}
		copy(g[:], g[1:])
		g[sntrupP] = 0
	}
	sign := f[0]
	for i := range out {
		out[i] = sign * v[sntrupP-1-i]
	}
	return nonzeroMask(int16(delta)) == 0
}

func rqMultSmall(h, f *sntrupFq, g *sntrupSmall) {
	// |f| <= 2295 and |g| <= 1, so 761 terms stay far below 2^31.
	var fg [2*sntrupP - 1]int32
	for i, a := range f {
		for j, b := range g {
			fg[i+j] += int32(a) * int32(b)
		}
	}
	var t [2*sntrupP - 1]int16
	for i, v := range fg {
		t[i] = fqFreeze(v)
	}
	for i := 2*sntrupP - 2; i >= sntrupP; i-- {
		t[i-sntrupP] = fqFreeze(int32(t[i-sntrupP]) + int32(t[i]))
		t[i-sntrupP+1] = fqFreeze(int32(t[i-sntrupP+1]) + int32(t[i]))
	}
	copy(h[:], t[:sntrupP])
}

// rqRecip3 sets out = 1/(3*in) in Rq.
func rqRecip3(out *sntrupFq, in *sntrupSmall) bool {
	const n = sntrupP + 1
	var f, g, v, r [n]int16
	r[0] = fqRecip(3)
	f[0], f[sntrupP-1], f[sntrupP] = 1, -1, -1
	for i := range in {
		g[sntrupP-1-i] = int16(in[i])
	}
	delta := 1
	for loop := 0; loop < 2*sntrupP-1; loop++ {
		copy(v[1:], v[:n-1])
		v[0] = 0
		swap := negativeMask(int16(-delta)) & nonzeroMask(g[0])
		delta ^= swap & (delta ^ -delta)
		delta++
		sm := int16(swap)
		for i := 0; i < n; i++ {
			t := sm & (f[i] ^ g[i])
			f[i] ^= t
			g[i] ^= t
			t = sm & (v[i] ^ r[i])
			v[i] ^= t
			r[i] ^= t
		}
		f0, g0 := int32(f[0]), int32(g[0])
		for i := 0; i < n; i++ {
			g[i] = fqFreeze(f0*int32(g[i]) - g0*int32(f[i]))
			r[i] = fqFreeze(f0*int32(r[i]) - g0*int32(v[i]))
		}
		copy(g[:], g[1:])
		g[sntrupP] = 0
	}
	scale := fqRecip(f[0])
	for i := range out {
		out[i] = fqFreeze(int32(scale) * int32(v[sntrupP-1-i]))
	}
	return nonzeroMask(int16(delta)) == 0
}

func shortRandom(rand io.Reader) (out sntrupSmall, err error) {
	var buf [4 * sntrupP]byte
	if _, err = io.ReadFull(rand, buf[:]); err != nil {
		return out, err
	}
	l := make([]uint32, sntrupP)
	for i := range l {
		l[i] = binary.LittleEndian.Uint32(buf[4*i:])
		if i < sntrupW {
			l[i] &^= 1
		} else {
			l[i] = l[i]&^2 | 1
		}
	}
	slices.Sort(l)
	for i := range out {
		out[i] = int8(l[i]&3) - 1
	}
	return out, nil
}

func smallRandom(rand io.Reader) (out sntrupSmall, err error) {
	var buf [4 * sntrupP]byte
	if _, err = io.ReadFull(rand, buf[:]); err != nil {
		return out, err
	}
	for i := range out {
		out[i] = int8(((binary.LittleEndian.Uint32(buf[4*i:])&0x3fffffff)*3)>>30) - 1
	}
	return out, nil
}

func smallEncode(f *sntrupSmall) []byte {
	s := make([]byte, sntrupSmallBytes)
	for i, v := range f {
		s[i/4] |= byte(v+1) << (2 * (i % 4))
	}
	return s
}

func rqEncode(r *sntrupFq) []byte {
	var rr, m [sntrupP]uint16
	for i, v := range r {
		rr[i] = uint16(v + sntrupQ12)
		m[i] = sntrupQ
	}
	return sntrupEncode(make([]byte, 0, sntrupRqBytes), rr[:], m[:])
}

func rqDecode(s []byte) (r sntrupFq) {
	var rr, m [sntrupP]uint16
	for i := range m {
		m[i] = sntrupQ
	}
	sntrupDecode(rr[:], s, m[:])
	for i, v := range rr {
		r[i] = int16(v) - sntrupQ12
	}
	return r
}

func roundedEncode(r *sntrupFq) []byte {
	var rr, m [sntrupP]uint16
	for i, v := range r {
		rr[i] = uint16((int32(v+sntrupQ12) * 10923) >> 15)
		m[i] = (sntrupQ + 2) / 3
	}
	return sntrupEncode(make([]byte, 0, sntrupRoundedBytes), rr[:], m[:])
}

func roundedDecode(s []byte) (r sntrupFq) {
	var rr, m [sntrupP]uint16
	for i := range m {
		m[i] = (sntrupQ + 2) / 3
	}
	sntrupDecode(rr[:], s, m[:])
	for i, v := range rr {
		r[i] = int16(v)*3 - sntrupQ12
	}
	return r
}

func sntrupHash(prefix byte, parts ...[]byte) []byte {
	h := sha512.New()
	h.Write([]byte{prefix})
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)[:32]
}

type sntrupPrivateKey struct {
	f, ginv sntrupSmall
	pk, rho []byte
	cache   []byte
}

func sntrupGenerateKey(rand io.Reader) (*sntrupPrivateKey, error) {
	sk := &sntrupPrivateKey{rho: make([]byte, sntrupSmallBytes)}
	var g sntrupSmall
	var err error
	for {
		if g, err = smallRandom(rand); err != nil {
			return nil, err
		}
		if r3Recip(&sk.ginv, &g) {
			break
		}
	}
	if sk.f, err = shortRandom(rand); err != nil {
		return nil, err
	}
	var finv, h sntrupFq
	rqRecip3(&finv, &sk.f)
	rqMultSmall(&h, &finv, &g)
	if _, err = io.ReadFull(rand, sk.rho); err != nil {
		return nil, err
	}
	sk.pk = rqEncode(&h)
	sk.cache = sntrupHash(4, sk.pk)
	return sk, nil
}

func (sk *sntrupPrivateKey) publicKey() []byte { return sk.pk }

// sntrupHide encrypts r to pk and appends the confirmation hash.
func sntrupHide(r *sntrupSmall, pk, cache []byte) (c, rEnc []byte) {
	rEnc = smallEncode(r)
	h := rqDecode(pk)
	var hr sntrupFq
	rqMultSmall(&hr, &h, r)
	for i, v := range hr {
		hr[i] = v - int16(f3Freeze(v))
	}
	c = roundedEncode(&hr)
	return append(c, sntrupHash(2, sntrupHash(3, rEnc), cache)...), rEnc
}

func sntrupEncapsulate(rand io.Reader, pk []byte) (c, k []byte, err error) {
	if len(pk) != sntrupPublicKeySize {
		return nil, nil, errors.New("ssh: sntrup761 public key has wrong length")
	}
	r, err := shortRandom(rand)
	if err != nil {
		return nil, nil, err
	}
	c, rEnc := sntrupHide(&r, pk, sntrupHash(4, pk))
	return c, sntrupHash(1, sntrupHash(3, rEnc), c), nil
}

func (sk *sntrupPrivateKey) decapsulate(c []byte) ([]byte, error) {
	if len(c) != sntrupCiphertextSize {
		return nil, errors.New("ssh: sntrup761 ciphertext has wrong length")
	}
	cq := roundedDecode(c[:sntrupRoundedBytes])
	var cf sntrupFq
	rqMultSmall(&cf, &cq, &sk.f)
	var e, ev, r sntrupSmall
	for i, v := range cf {
		e[i] = f3Freeze(fqFreeze(3 * int32(v)))
	}
	r3Mult(&ev, &e, &sk.ginv)

	weight := 0
	for _, v := range ev {
		weight += int(v & 1)
	}
	mask := int8(nonzeroMask(int16(weight - sntrupW))) // 0 if the weight is right
	for i := range r {
		if i < sntrupW {
			r[i] = ((ev[i] ^ 1) &^ mask) ^ 1
		} else {
			r[i] = ev[i] &^ mask
		}
	}
	cNew, rEnc := sntrupHide(&r, sk.pk, sk.cache)
	ok := subtle.ConstantTimeCompare(c, cNew)
	// On mismatch use the secret rho so the result is pseudorandom.
	subtle.ConstantTimeCopy(1-ok, rEnc, sk.rho)
	return sntrupHash(byte(ok), sntrupHash(3, rEnc), c), nil
}
