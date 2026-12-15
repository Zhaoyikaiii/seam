// SPDX-License-Identifier: GPL-2.0-only

package transport

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"
)

type Pins map[[sha256.Size]byte]struct{}

func ParsePins(value string) (Pins, error) {
	pins := make(Pins)
	if value == "" {
		return pins, nil
	}
	for _, item := range strings.Split(value, ",") {
		raw, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(item), ":", ""))
		if err != nil || len(raw) != sha256.Size {
			return nil, fmt.Errorf("invalid SHA-256 fingerprint %q", item)
		}
		pins[[sha256.Size]byte(raw)] = struct{}{}
	}
	return pins, nil
}

func (pins Pins) verify(state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errors.New("peer did not provide a certificate")
	}
	cert := state.PeerCertificates[0]
	sum := sha256.Sum256(cert.Raw)
	if _, ok := pins[sum]; !ok {
		return fmt.Errorf("untrusted certificate SHA-256 %X", sum)
	}
	now := time.Now()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return errors.New("peer certificate is outside its validity period")
	}
	return nil
}

func CertConfig(cert, key string) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if cert == "" && key == "" {
		return config, nil
	}
	if cert == "" || key == "" {
		return nil, errors.New("supply both -cert and -key")
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	config.Certificates = []tls.Certificate{pair}
	return config, nil
}

func ServerConfig(cert, key string, pins Pins, allowUnverified bool) (*tls.Config, error) {
	if cert == "" || key == "" {
		return nil, errors.New("TLS server requires -cert and -key")
	}
	if len(pins) == 0 && !allowUnverified {
		return nil, errors.New("TLS server requires -trust-client or -allow-unverified-clients")
	}
	if len(pins) > 0 && allowUnverified {
		return nil, errors.New("choose -trust-client or -allow-unverified-clients")
	}
	config, err := CertConfig(cert, key)
	if err != nil {
		return nil, err
	}
	if len(pins) > 0 {
		config.ClientAuth = tls.RequireAnyClientCert
		config.VerifyConnection = pins.verify
	}
	return config, nil
}

func ClientConfig(cert, key string, pins Pins) (*tls.Config, error) {
	if len(pins) == 0 {
		return nil, errors.New("TLS client requires -trust-server")
	}
	config, err := CertConfig(cert, key)
	if err != nil {
		return nil, err
	}
	// The configured certificate fingerprint is the trust anchor.
	config.InsecureSkipVerify = true
	config.VerifyConnection = pins.verify
	return config, nil
}

func Fingerprint(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for len(data) > 0 {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			cert, err := x509.ParseCertificate(block.Bytes)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("%X", sha256.Sum256(cert.Raw)), nil
		}
	}
	return "", errors.New("no PEM certificate found")
}

func Generate(certPath, keyPath, name string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	serial.SetBit(serial, 0, 1)
	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.AddDate(3, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeNewPEM(keyPath, "PRIVATE KEY", keyDER, 0600); err != nil {
		return err
	}
	if err := writeNewPEM(certPath, "CERTIFICATE", der, 0644); err != nil {
		return errors.Join(err, os.Remove(keyPath))
	}
	return nil
}

func writeNewPEM(path, kind string, der []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if err := errors.Join(pem.Encode(file, &pem.Block{Type: kind, Bytes: der}), file.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
