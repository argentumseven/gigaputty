package transport

// StoreCertificate is a certificate with a private key in the certificate store
// of Windows. The key can be on a smart card and is never read.
type StoreCertificate struct {
	ID        string `json:"id"` // SHA-256 of the certificate
	Subject   string `json:"subject"`
	Issuer    string `json:"issuer"`
	Until     int64  `json:"until"` // Unix seconds
	Expired   bool   `json:"expired,omitempty"`
	KeyType   string `json:"keyType"`
	PublicKey string `json:"publicKey"` // authorized_keys line
	Card      bool   `json:"card,omitempty"`
	X509      bool   `json:"x509,omitempty"` // servers can be shown the certificate itself
}
