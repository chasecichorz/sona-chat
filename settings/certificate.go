package settings

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// EnsureCertificate returns the person's own certificate: their identity on
// Mumble servers, which lets a server remember them and register their name.
// It is made once, in Go (no openssl), and kept next to the settings as
// sona-chat-certificate.pem, the certificate and its private key together.
func (s *Settings) EnsureCertificate() (tls.Certificate, error) {
	s.mu.Lock()
	path := s.Certificate
	name := s.Username
	s.mu.Unlock()
	if path == "" {
		dir, err := Dir()
		if err != nil {
			return tls.Certificate{}, err
		}
		path = filepath.Join(dir, "sona-chat-certificate.pem")
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := WriteNewCertificate(path, name); err != nil {
			return tls.Certificate{}, err
		}
	}
	cert, err := tls.LoadX509KeyPair(path, path)
	if err != nil {
		return tls.Certificate{}, err
	}
	if s.Certificate != path {
		_ = s.Update(func(s *Settings) { s.Certificate = path })
	}
	return cert, nil
}

// WriteNewCertificate makes a self-signed RSA certificate the way Mumble's
// own clients do, valid for 20 years, and writes it with its key to path.
// It refuses to replace a file that is already there.
func WriteNewCertificate(path, commonName string) error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return err
	}
	if commonName == "" {
		commonName = "Sona Chat user"
	}
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(20, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err := pem.Encode(file, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		file.Close()
		os.Remove(path)
		return err
	}
	if err := pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}); err != nil {
		file.Close()
		os.Remove(path)
		return err
	}
	return file.Close()
}
