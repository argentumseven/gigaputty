package ssh

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"hash"

	"golang.org/x/crypto/ripemd160"
)

// Additional MACs. UMAC is considered secure; the rest are legacy.
const (
	UMAC128ETM               = "umac-128-etm@openssh.com"
	UMAC128                  = "umac-128@openssh.com"
	UMAC64ETM                = "umac-64-etm@openssh.com"
	UMAC64                   = "umac-64@openssh.com"
	HMACSHA1ETM              = "hmac-sha1-etm@openssh.com"
	InsecureHMACSHA196ETM    = "hmac-sha1-96-etm@openssh.com"
	InsecureHMACMD5          = "hmac-md5"
	InsecureHMACMD596        = "hmac-md5-96"
	InsecureHMACMD5ETM       = "hmac-md5-etm@openssh.com"
	InsecureHMACMD596ETM     = "hmac-md5-96-etm@openssh.com"
	InsecureHMACRIPEMD160    = "hmac-ripemd160"
	InsecureHMACRIPEMD160Old = "hmac-ripemd160@openssh.com"
	InsecureHMACRIPEMD160ETM = "hmac-ripemd160-etm@openssh.com"
)

func registerMACsExt() {
	hm := func(h func() hash.Hash) func([]byte) hash.Hash {
		return func(key []byte) hash.Hash { return hmac.New(h, key) }
	}
	trunc := func(h func() hash.Hash) func([]byte) hash.Hash {
		return func(key []byte) hash.Hash { return truncatingMAC{12, hmac.New(h, key)} }
	}
	umac := func(size int) func([]byte) hash.Hash {
		return func(key []byte) hash.Hash { return newUMAC(key, size) }
	}
	for name, m := range map[string]*macMode{
		UMAC128ETM:               {16, true, umac(16)},
		UMAC128:                  {16, false, umac(16)},
		UMAC64ETM:                {16, true, umac(8)},
		UMAC64:                   {16, false, umac(8)},
		HMACSHA1ETM:              {20, true, hm(sha1.New)},
		InsecureHMACSHA196ETM:    {20, true, trunc(sha1.New)},
		InsecureHMACMD5:          {16, false, hm(md5.New)},
		InsecureHMACMD596:        {16, false, trunc(md5.New)},
		InsecureHMACMD5ETM:       {16, true, hm(md5.New)},
		InsecureHMACMD596ETM:     {16, true, trunc(md5.New)},
		InsecureHMACRIPEMD160:    {20, false, hm(ripemd160.New)},
		InsecureHMACRIPEMD160Old: {20, false, hm(ripemd160.New)},
		InsecureHMACRIPEMD160ETM: {20, true, hm(ripemd160.New)},
	} {
		macModes[name] = m
	}
}
