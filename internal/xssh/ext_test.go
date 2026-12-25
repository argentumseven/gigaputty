package ssh

import (
	"bytes"
	"cmp"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSNTRUP761RoundTrip(t *testing.T) {
	for i := 0; i < 3; i++ {
		sk, err := sntrupGenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		c, k, err := sntrupEncapsulate(rand.Reader, sk.publicKey())
		if err != nil {
			t.Fatal(err)
		}
		k2, err := sk.decapsulate(c)
		if err != nil || !bytes.Equal(k, k2) {
			t.Fatalf("shared secrets differ (%v)", err)
		}
		c[5] ^= 1
		if k3, _ := sk.decapsulate(c); bytes.Equal(k, k3) {
			t.Fatal("tampered ciphertext produced the same secret")
		}
	}
}

// Vectors from RFC 4418 appendix.
func TestUMACVectors(t *testing.T) {
	for _, tc := range []struct {
		msg      []byte
		t64, t16 string
	}{
		{nil, "6E155FAD26900BE1", "32FEDB100C79AD58F07FF7643CC60465"},
		{bytes.Repeat([]byte("a"), 3), "44B5CB542F220104", "185E4FE905CBA7BD85E4C2DC3D117D8D"},
		{bytes.Repeat([]byte("a"), 1<<10), "26BF2F5D60118BD9", "7A54ABE04AF82D60FB298C3CBD195BCB"},
		{bytes.Repeat([]byte("a"), 1<<15), "27F8EF643B0D118D", "7B136BD911E4B734286EF2BE501F2C3C"},
		{bytes.Repeat([]byte("abc"), 500), "D4CF26DDEFD5C01A", "8824A260C53C66A36C9260A62CB83AA1"},
	} {
		var nonce [8]byte
		copy(nonce[:], "bcdefghi")
		key := []byte("abcdefghijklmnop")
		if got := strings.ToUpper(hex.EncodeToString(newUMAC(key, 8).tag(nonce, tc.msg))); got != tc.t64 {
			t.Errorf("UMAC-64 len %d: got %s want %s", len(tc.msg), got, tc.t64)
		}
		if got := strings.ToUpper(hex.EncodeToString(newUMAC(key, 16).tag(nonce, tc.msg))); got != tc.t16 {
			t.Errorf("UMAC-128 len %d: got %s want %s", len(tc.msg), got, tc.t16)
		}
	}
}

var usedPorts sync.Map

// freePort never returns the same port twice, so parallel tests cannot collide.
func freePort(t *testing.T) string {
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := fmt.Sprint(l.Addr().(*net.TCPAddr).Port)
		l.Close()
		if _, dup := usedPorts.LoadOrStore(port, true); !dup {
			return port
		}
	}
}

func startServer(t *testing.T, addr string, cmd *exec.Cmd) {
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 100; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("server did not start: %s", out.String())
}

// checkEcho pushes data through the connection in both directions and forces a
// rekey, so that every packet path of the negotiated algorithms is used.
func checkEcho(t *testing.T, addr string, cfg *ClientConfig, size int, want func(NegotiatedAlgorithms) string, name string) {
	t.Helper()
	cfg.HostKeyCallback = InsecureIgnoreHostKey()
	cfg.Timeout = 10 * time.Second
	nc, err := net.DialTimeout("tcp", addr, cfg.Timeout)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	limit := 20 * time.Second
	if len(cfg.KeyExchanges) == 1 && strings.Contains(cfg.KeyExchanges[0], "group-exchange") {
		limit = time.Minute // the PuTTY server looks for a new prime each time
	}
	nc.SetDeadline(time.Now().Add(limit))
	conn, chans, reqs, err := NewClientConn(nc, addr, cfg)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	client := NewClient(conn, chans, reqs)
	defer client.Close()
	if got := want(client.Conn.(AlgorithmsConnMetadata).Algorithms()); got != name {
		t.Errorf("negotiated %s, want %s", got, name)
	}
	s, err := client.NewSession()
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	data := make([]byte, size)
	rand.Read(data)
	s.Stdin = bytes.NewReader(data)
	got, err := s.Output("cat")
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("%s: echo mismatch (%d bytes, %v)", name, len(got), err)
	}
}

type interopEnv struct {
	addr   string
	signer Signer
	// start, when set, launches a dedicated server for one connection.
	start func(t *testing.T) string
	size  int // bytes to send, 200 kB when 0
}

func eachAlgorithm(t *testing.T, env interopEnv, algos Algorithms) {
	base := func() *ClientConfig {
		c := &ClientConfig{User: os.Getenv("USER"), Auth: []AuthMethod{PublicKeys(env.signer)}}
		if c.User == "" {
			c.User = "root"
		}
		c.GexMinBits = GexLegacyMinBits
		c.HostKeyAlgorithms = append(SupportedAlgorithms().HostKeys, InsecureAlgorithms().HostKeys...)
		c.MACs = []string{HMACSHA256, HMACSHA1}
		return c
	}
	run := func(kind string, names []string, set func(*ClientConfig, string), get func(NegotiatedAlgorithms) string) {
		for _, n := range names {
			t.Run(kind+"/"+n, func(t *testing.T) {
				t.Parallel()
				cfg := base()
				set(cfg, n)
				addr := env.addr
				if env.start != nil {
					addr = env.start(t)
				}
				checkEcho(t, addr, cfg, cmp.Or(env.size, 200_000), get, n)
			})
		}
	}
	run("kex", algos.KeyExchanges, func(c *ClientConfig, n string) { c.KeyExchanges = []string{n} }, func(a NegotiatedAlgorithms) string { return a.KeyExchange })
	run("cipher", algos.Ciphers, func(c *ClientConfig, n string) { c.Ciphers = []string{n} }, func(a NegotiatedAlgorithms) string { return a.Read.Cipher })
	run("mac", algos.MACs, func(c *ClientConfig, n string) { c.MACs = []string{n}; c.Ciphers = []string{CipherAES256CTR} }, func(a NegotiatedAlgorithms) string { return a.Read.MAC })
	run("hostkey", algos.HostKeys, func(c *ClientConfig, n string) { c.HostKeyAlgorithms = []string{n} }, func(a NegotiatedAlgorithms) string { return a.HostKey })
}

func testKey(t *testing.T, dir string) (Signer, string) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := NewSignerFromKey(priv)
	block, _ := MarshalPrivateKey(priv, "")
	path := filepath.Join(dir, "id")
	os.WriteFile(path, pem.EncodeToMemory(block), 0o600)
	os.WriteFile(path+".pub", MarshalAuthorizedKey(signer.PublicKey()), 0o600)
	return signer, path
}

func TestInteropOpenSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the OpenSSH server of a Unix system")
	}
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("sshd not installed")
	}
	dir := t.TempDir()
	signer, _ := testKey(t, dir)
	var conf strings.Builder
	for typ, bits := range map[string]string{"rsa": "3072", "ecdsa": "256", "ed25519": "256"} {
		k := filepath.Join(dir, "host_"+typ)
		if out, err := exec.Command("ssh-keygen", "-q", "-t", typ, "-b", bits, "-N", "", "-f", k).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %s", out)
		}
		fmt.Fprintf(&conf, "HostKey %s\n", k)
	}
	algos := Algorithms{
		KeyExchanges: []string{KeyExchangeSNTRUP761X25519OpenSSH, KeyExchangeCurve25519, KeyExchangeECDHP256, KeyExchangeECDHP384, KeyExchangeECDHP521,
			KeyExchangeDH14SHA256, KeyExchangeDH16SHA512, KeyExchangeDH18SHA512, KeyExchangeDHGEXSHA256,
			InsecureKeyExchangeDHGEXSHA1, InsecureKeyExchangeDH14SHA1, InsecureKeyExchangeDH1SHA1},
		Ciphers: append(SupportedAlgorithms().Ciphers, InsecureCipherAES128CBC, InsecureCipherAES192CBC, InsecureCipherAES256CBC, InsecureCipherTripleDESCBC),
		MACs: []string{HMACSHA256ETM, HMACSHA512ETM, HMACSHA256, HMACSHA512, HMACSHA1, HMACSHA1ETM, InsecureHMACSHA196, InsecureHMACSHA196ETM,
			InsecureHMACMD5, InsecureHMACMD5ETM, InsecureHMACMD596, InsecureHMACMD596ETM, UMAC64, UMAC64ETM, UMAC128, UMAC128ETM},
		HostKeys: []string{KeyAlgoED25519, KeyAlgoECDSA256, KeyAlgoRSASHA256, KeyAlgoRSASHA512, KeyAlgoRSA},
	}
	fmt.Fprintf(&conf, "KexAlgorithms %s\nCiphers %s\nMACs %s\nHostKeyAlgorithms %s\n",
		strings.Join(algos.KeyExchanges, ","), strings.Join(algos.Ciphers, ","), strings.Join(algos.MACs, ","), strings.Join(algos.HostKeys, ","))
	fmt.Fprintf(&conf, "AuthorizedKeysFile %s/id.pub\nStrictModes no\nUsePAM no\nPidFile none\nMaxStartups 200\nRekeyLimit 64K\n", dir)
	cfgPath := filepath.Join(dir, "sshd_config")
	os.WriteFile(cfgPath, []byte(conf.String()), 0o600)
	if os.Geteuid() == 0 {
		os.MkdirAll("/run/sshd", 0o755)
	}
	port := freePort(t)
	addr := "127.0.0.1:" + port
	startServer(t, addr, exec.Command(sshd, "-D", "-e", "-f", cfgPath, "-p", port, "-o", "ListenAddress=127.0.0.1"))
	eachAlgorithm(t, interopEnv{addr: addr, signer: signer}, algos)
}

// TestInteropPuTTY covers the algorithms OpenSSH has removed. It needs PuTTY's
// own test server: GP_UPPITY points at the uppity binary, puttygen next to it.
func TestInteropPuTTY(t *testing.T) {
	uppity := os.Getenv("GP_UPPITY")
	if uppity == "" {
		t.Skip("GP_UPPITY not set")
	}
	dir := t.TempDir()
	signer, _ := testKey(t, dir)
	args := []string{"--userkey", filepath.Join(dir, "id.pub")}
	os.WriteFile(filepath.Join(dir, "empty"), nil, 0o600)
	for _, typ := range [][]string{{"dsa", "1024"}, {"rsa", "2048"}, {"ed448", ""}, {"ed25519", ""}} {
		k := filepath.Join(dir, "host_"+typ[0])
		ga := []string{"-q", "-t", typ[0], "-O", "private", "-o", k, "--new-passphrase", filepath.Join(dir, "empty"), "--random-device", "/dev/urandom"}
		if typ[1] != "" {
			ga = append(ga, "-b", typ[1])
		}
		if out, err := exec.Command(filepath.Join(filepath.Dir(uppity), "puttygen"), ga...).CombinedOutput(); err != nil {
			t.Fatalf("puttygen: %s", out)
		}
		args = append(args, "--hostkey", k)
	}
	algos := Algorithms{
		KeyExchanges: []string{KeyExchangeSNTRUP761X25519OpenSSH, KeyExchangeCurve448, KeyExchangeCurve25519, KeyExchangeDH14SHA256, KeyExchangeDH15SHA512,
			KeyExchangeDH16SHA512, KeyExchangeDH17SHA512, KeyExchangeDH18SHA512, InsecureKeyExchangeDH14SHA1, InsecureKeyExchangeDH1SHA1,
			InsecureKeyExchangeDHGEXSHA1, KeyExchangeDHGEXSHA256},
		Ciphers: []string{CipherChaCha20Poly1305, CipherAES256GCM, CipherAES256CTR, InsecureCipherAES256CBC, InsecureCipherRijndaelCBC, InsecureCipherAES192CBC, InsecureCipherAES128CBC,
			InsecureCipherTripleDESCTR, InsecureCipherTripleDESCBC, InsecureCipherBlowfishCTR, InsecureCipherBlowfishCBC,
			InsecureCipherRC4256, InsecureCipherRC4128, InsecureCipherDESCBC, InsecureCipherDESCBCSSH},
		MACs:     []string{HMACSHA256, HMACSHA1, HMACSHA1ETM, InsecureHMACSHA196, InsecureHMACMD5},
		HostKeys: []string{InsecureKeyAlgoDSA, KeyAlgoED448, KeyAlgoED25519, KeyAlgoRSA, KeyAlgoRSASHA256},
	}
	// uppity's built-in cipher preferences leave out single DES, so name them all.
	args = append(args, "--kexinit-kex", strings.Join(algos.KeyExchanges, ","),
		"--kexinit-cscipher", strings.Join(algos.Ciphers, ","), "--kexinit-sccipher", strings.Join(algos.Ciphers, ","),
		"--kexinit-csmac", strings.Join(algos.MACs, ","), "--kexinit-scmac", strings.Join(algos.MACs, ","))
	// uppity exits when a connection ends badly, so every case gets its own.
	// Release 0.81 also crashes on algorithms PuTTY would warn about unless
	// confirm_weak_crypto_primitive in ssh/transport2.c returns early for servers.
	start := func(t *testing.T) string {
		port := freePort(t)
		cmd := exec.Command(uppity, append(args[:len(args):len(args)], "--verbose", "--listen-once", "--listen", port)...)
		var log bytes.Buffer
		cmd.Stderr = &log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait()
			if t.Failed() {
				t.Logf("server log:\n%s", log.String())
			}
		})
		time.Sleep(300 * time.Millisecond) // probing would use up the one connection
		return "127.0.0.1:" + port
	}
	// uppity has one thread and writes to the command with blocking calls. When
	// both pipes of the command are full it hangs, so send less than one holds.
	eachAlgorithm(t, interopEnv{signer: signer, start: start, size: 60_000}, algos)
}

// TestSelfInterop covers everything registered, including methods that neither
// server above implements, by running both ends of this package.
func TestSelfInterop(t *testing.T) {
	all := func(a, b []string) []string { return append(append([]string{}, a...), b...) }
	s, i := SupportedAlgorithms(), InsecureAlgorithms()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := NewSignerFromKey(priv)
	run := func(name string, kex, cipher, mac string) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg := Config{KeyExchanges: []string{kex}, Ciphers: []string{cipher}, MACs: []string{mac}, GexMinBits: GexLegacyMinBits}
			a, b, err := netPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			defer b.Close()
			go func() {
				sc := &ServerConfig{Config: cfg, NoClientAuth: true}
				sc.AddHostKey(signer)
				_, ch, reqs, err := NewServerConn(a, sc)
				if err != nil {
					return
				}
				go DiscardRequests(reqs)
				for c := range ch {
					c.Reject(Prohibited, "nope")
				}
			}()
			conn, ch, reqs, err := NewClientConn(b, "", &ClientConfig{Config: cfg, User: "x", HostKeyCallback: FixedHostKey(signer.PublicKey())})
			if err != nil {
				t.Fatal(err)
			}
			client := NewClient(conn, ch, reqs)
			if _, _, err := client.SendRequest("ping", true, bytes.Repeat([]byte("x"), 30000)); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, k := range all(s.KeyExchanges, i.KeyExchanges) {
		if k != InsecureKeyExchangeDHGEXSHA1 && k != KeyExchangeDHGEXSHA256 {
			run("kex/"+k, k, CipherAES128CTR, HMACSHA256)
		}
	}
	for _, c := range all(s.Ciphers, i.Ciphers) {
		run("cipher/"+c, KeyExchangeCurve25519, c, HMACSHA256)
	}
	for _, m := range all(s.MACs, i.MACs) {
		run("mac/"+m, KeyExchangeCurve25519, CipherAES128CTR, m)
		run("mac-cbc/"+m, KeyExchangeCurve25519, InsecureCipherTripleDESCBC, m)
	}
}

func netPipe() (net.Conn, net.Conn, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	defer l.Close()
	c1, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		return nil, nil, err
	}
	c2, err := l.Accept()
	return c1, c2, err
}
