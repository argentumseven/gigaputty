package ssh

// UMAC (RFC 4418) with AES-128, as used by the umac-*@openssh.com MACs.

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"math/bits"
)

// umacHash adapts UMAC to hash.Hash. The packet ciphers write the 32-bit
// sequence number first; OpenSSH uses it as the (64-bit big endian) nonce
// instead of hashing it, so the first four bytes written are split off.
type umacHash struct {
	size  int
	pdf   cipher.Block
	l1    []uint32 // 256 + (iters-1)*4 words
	l2    []uint64 // one masked 64-bit key per iteration
	l3a   []uint64 // eight keys mod p36 per iteration
	l3b   []uint32
	nonce []byte
	msg   []byte
}

const (
	umacP36 = 1<<36 - 5
	umacP64 = 1<<64 - 59
)

func umacKDF(b cipher.Block, index byte, n int) []byte {
	out := make([]byte, 0, n+aes.BlockSize)
	for i := uint64(1); len(out) < n; i++ {
		var in, block [aes.BlockSize]byte
		in[7] = index
		binary.BigEndian.PutUint64(in[8:], i)
		b.Encrypt(block[:], in[:])
		out = append(out, block[:]...)
	}
	return out[:n]
}

func newUMAC(key []byte, size int) *umacHash {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err) // the key size is fixed by macModes
	}
	iters := size / 4
	u := &umacHash{size: size}
	u.pdf, _ = aes.NewCipher(umacKDF(b, 0, 16))
	l1 := umacKDF(b, 1, 1024+(iters-1)*16)
	for i := 0; i < len(l1); i += 4 {
		u.l1 = append(u.l1, binary.BigEndian.Uint32(l1[i:]))
	}
	l2 := umacKDF(b, 2, iters*24)
	l3a := umacKDF(b, 3, iters*64)
	l3b := umacKDF(b, 4, iters*4)
	for i := 0; i < iters; i++ {
		u.l2 = append(u.l2, binary.BigEndian.Uint64(l2[i*24:])&0x01ffffff01ffffff)
		for j := 0; j < 8; j++ {
			u.l3a = append(u.l3a, binary.BigEndian.Uint64(l3a[i*64+j*8:])%umacP36)
		}
		u.l3b = append(u.l3b, binary.BigEndian.Uint32(l3b[i*4:]))
	}
	return u
}

func (u *umacHash) Size() int      { return u.size }
func (u *umacHash) BlockSize() int { return 1024 }
func (u *umacHash) Reset()         { u.nonce, u.msg = u.nonce[:0], u.msg[:0] }

func (u *umacHash) Write(p []byte) (int, error) {
	n := len(p)
	if need := 4 - len(u.nonce); need > 0 {
		k := min(need, len(p))
		u.nonce = append(u.nonce, p[:k]...)
		p = p[k:]
	}
	u.msg = append(u.msg, p...)
	return n, nil
}

func (u *umacHash) Sum(in []byte) []byte {
	var nonce [8]byte
	copy(nonce[4:], u.nonce)
	return append(in, u.tag(nonce, u.msg)...)
}

func (u *umacHash) tag(nonce [8]byte, msg []byte) []byte {
	var block, pad [aes.BlockSize]byte
	index := 0
	copy(block[:], nonce[:])
	if u.size == 8 {
		index = int(nonce[7] & 1)
		block[7] &^= 1
	}
	u.pdf.Encrypt(pad[:], block[:])
	out := make([]byte, u.size)
	for i := 0; i < u.size/4; i++ {
		binary.BigEndian.PutUint32(out[i*4:], u.uhash(i, msg))
	}
	for i := range out {
		out[i] ^= pad[index*8+i]
	}
	return out
}

func (u *umacHash) uhash(iter int, msg []byte) uint32 {
	key := u.l1[iter*4 : iter*4+256]
	var y uint64
	if len(msg) <= 1024 {
		y = umacNH(key, msg)
	} else {
		k := u.l2[iter]
		y = 1
		for len(msg) > 0 {
			n := min(1024, len(msg))
			y = umacPolyStep(y, k, umacNH(key, msg[:n]))
			msg = msg[n:]
		}
	}
	// L3: the 128-bit L2 output has a zero top half.
	var acc uint64
	for i := 0; i < 4; i++ {
		word := y >> (48 - 16*i) & 0xffff
		acc = (acc + word*u.l3a[iter*8+4+i]) % umacP36
	}
	return uint32(acc) ^ u.l3b[iter]
}

func umacNH(key []uint32, msg []byte) uint64 {
	total := uint64(len(msg)) * 8
	var pad [32]byte
	for i := 0; ; i += 8 {
		b := msg
		if len(b) < 32 {
			if len(b) == 0 && i > 0 {
				return total
			}
			pad = [32]byte{}
			copy(pad[:], b)
			b = pad[:]
		}
		for j := 0; j < 4; j++ {
			a := binary.LittleEndian.Uint32(b[j*4:]) + key[i+j]
			c := binary.LittleEndian.Uint32(b[j*4+16:]) + key[i+j+4]
			total += uint64(a) * uint64(c)
		}
		if len(msg) <= 32 {
			return total
		}
		msg = msg[32:]
	}
}

func umacMulAdd(y, k, m uint64) uint64 {
	hi, lo := bits.Mul64(y, k)
	lo, carry := bits.Add64(lo, m, 0)
	_, r := bits.Div64((hi+carry)%umacP64, lo, umacP64)
	return r
}

func umacPolyStep(y, k, m uint64) uint64 {
	if m >= 1<<64-1<<32 {
		y = umacMulAdd(y, k, umacP64-1)
		m -= 59
	}
	return umacMulAdd(y, k, m)
}
