package vault

// Box encrypts what has to stay in memory for a while. Its key is random, kept
// like that of an open vault, and never written anywhere. Closing the box wipes
// the key, and nobody can read what was sealed with it any more.
type Box struct{ key *hidden }

// NewBox makes a box with a key of its own.
func NewBox() *Box { return &Box{hide(random())} }

// Seal encrypts and wipes plain.
func (b *Box) Seal(plain []byte) []byte {
	defer clear(plain)
	out, err := seal(b.key.bytes(), plain, []byte("gigaputty memory"))
	if err != nil {
		panic(err) // the size of the key is wrong, which cannot be
	}
	return out
}

// Open decrypts. The caller wipes what it gets.
func (b *Box) Open(data []byte) ([]byte, error) {
	return unseal(b.key.bytes(), data, []byte("gigaputty memory"))
}

// Close wipes the key.
func (b *Box) Close() {
	if b != nil {
		b.key.free()
	}
}
