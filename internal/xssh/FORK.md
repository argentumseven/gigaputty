# xssh

A fork of `golang.org/x/crypto/ssh` v0.62.0 (BSD-3-Clause, see `LICENSE`).
Upstream deliberately drops old algorithms; a terminal client has to be able to
reach equipment that will never be upgraded. Everything added here is **off by
default** unless it is considered secure today.

Added files (all end in `_ext.go` so upstream merges stay simple):

| File | Adds |
| --- | --- |
| `algos_ext.go` | algorithm registration, Config extras, the offer of the server in negotiation errors |
| `kex_ext.go`, `kex_groups_ext.go` | DH groups 15/17/18, curve448, hybrid ML-KEM/NIST and sntrup761 |
| `sntrup761_ext.go` | Streamlined NTRU Prime 761 KEM |
| `ciphers_ext.go` | AES-192/256-CBC, 3DES-CTR, Blowfish, CAST-128, Twofish, DES |
| `macs_ext.go`, `umac_ext.go` | MD5, RIPEMD-160, SHA-1 EtM and UMAC |
| `keys_ext.go` | `ssh-dss` and `ssh-ed448` |
| `x509_ext.go` | keys inside X.509 certificates (RFC 6187) |
| `sk_ext.go` | files of keys on FIDO security keys, signers that can be skipped |
| `disconnect_ext.go` | why the other side ended the connection |

Edits to upstream files are marked with a `GP:` comment.
