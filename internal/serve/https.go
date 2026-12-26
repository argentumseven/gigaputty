package serve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Prepare the identity before opening the port. Never serve plain HTTP if
// the requested certificate or key is missing or invalid.
func (s *Server) httpsConfig() (*tls.Config, error) {
	var cert tls.Certificate
	var err error
	switch {
	case s.CertFile == "" && s.KeyFile == "":
		cert, err = temporaryCertificate(s.Host)
	case s.CertFile == "" || s.KeyFile == "":
		return nil, errors.New("choose both the PEM certificate and its private key")
	default:
		if err := outsideShare(s.Dir, s.KeyFile); err != nil {
			return nil, err
		}
		cert, err = tls.LoadX509KeyPair(s.CertFile, s.KeyFile)
	}
	if err != nil {
		return nil, fmt.Errorf("HTTPS certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	if now := time.Now(); now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, errors.New("the HTTPS certificate is expired or not yet valid")
	}
	s.Fingerprint = fmt.Sprintf("%X", sha256.Sum256(leaf.Raw))
	s.Certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}))
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}, nil
}

func outsideShare(dir, key string) error {
	folder, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	path, err := filepath.EvalSymlinks(key)
	if err != nil {
		return err
	}
	folder, err = filepath.Abs(folder)
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(folder, path); err == nil && filepath.IsLocal(rel) {
		return errors.New("keep the HTTPS private key outside the shared folder")
	}
	return nil
}

// A fresh key stays in memory for the life of this server. Clients can trust
// the exported public certificate for the selected address.
func temporaryCertificate(host string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	template := &x509.Certificate{
		Subject:     pkix.Name{CommonName: "GigaPuTTY file server"},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(1, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"},
	}
	if ip := net.ParseIP(host); host == "" || ip.IsUnspecified() {
		template.IPAddresses = []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
		for _, a := range Addresses() {
			template.IPAddresses = append(template.IPAddresses, net.ParseIP(a.IP))
		}
		if name, _ := os.Hostname(); name != "" {
			template.DNSNames = append(template.DNSNames, name)
		}
	} else if ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = append(template.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
