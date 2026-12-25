package appvpn

import (
	"crypto"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"slices"
	"strings"
)

// The certificates and the keys of a .ovpn file: decoded, checked and encoded
// again.

const (
	staticKeyBegin = "-----BEGIN OpenVPN Static key V1-----"
	staticKeyEnd   = "-----END OpenVPN Static key V1-----"
	staticKeySize  = 256
	staticKeyLine  = 16
	tlsCryptV2Type = "OpenVPN tls-crypt-v2 client key"
)

// certificates decodes a block of 1 to most certificates and encodes it again.
func certificates(text string, most int) ([]*x509.Certificate, string, error) {
	var list []*x509.Certificate
	var out strings.Builder
	for rest := []byte(text); ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			break
		}
		if len(list) == most || b.Type != "CERTIFICATE" && b.Type != "X509 CERTIFICATE" || len(b.Bytes) > maxDER {
			return nil, "", errOpenVPNBadCert
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, "", errOpenVPNBadCert
		}
		list = append(list, c)
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
	}
	if len(list) == 0 {
		return nil, "", errOpenVPNBadCert
	}
	return list, out.String(), nil
}

func readAuthorities(r *openVPNReader, text string) (err error) {
	r.authorities, r.conf.ca, err = certificates(text, maxAuthorities)
	return err
}

func readChain(r *openVPNReader, text string) (err error) {
	r.chain, r.conf.cert, err = certificates(text, maxChain)
	return err
}

func readPrivateKey(r *openVPNReader, text string) error {
	b, rest := pem.Decode([]byte(text))
	if b != nil && b.Type == "EC PARAMETERS" { // openssl writes it before the key
		b, _ = pem.Decode(rest)
	}
	if b == nil || len(b.Bytes) > maxDER {
		return errOpenVPNBadKey
	}
	if b.Type == "ENCRYPTED PRIVATE KEY" || b.Headers["DEK-Info"] != "" {
		return errOpenVPNEncrypted
	}
	var key any
	var err error
	switch b.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		return errOpenVPNBadKey
	}
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok {
		return errOpenVPNBadKey
	}
	r.private = signer
	r.conf.key = string(pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes}))
	return nil
}

// staticKey reads a static key and writes it again, 16 bytes a line.
func staticKey(text string) (string, error) {
	_, text, ok := strings.Cut(text, staticKeyBegin)
	text, _, end := strings.Cut(text, staticKeyEnd)
	key, err := hex.DecodeString(strings.Join(strings.Fields(text), ""))
	if !ok || !end || err != nil || len(key) != staticKeySize {
		return "", errOpenVPNBadKey
	}
	var out strings.Builder
	out.WriteString(staticKeyBegin + "\n")
	for line := range slices.Chunk(key, staticKeyLine) {
		out.WriteString(hex.EncodeToString(line) + "\n")
	}
	out.WriteString(staticKeyEnd + "\n")
	return out.String(), nil
}

// readTLSCryptV2: a key of 256 bytes, then the same wrapped by the server with
// its data, up to 1 KB.
func readTLSCryptV2(r *openVPNReader, text string) error {
	b, _ := pem.Decode([]byte(text))
	if b == nil || b.Type != tlsCryptV2Type || len(b.Bytes) <= 2*staticKeySize || len(b.Bytes) > staticKeySize+1<<10 {
		return errOpenVPNBadKey
	}
	r.conf.tlsCryptV2 = string(pem.EncodeToMemory(&pem.Block{Type: tlsCryptV2Type, Bytes: b.Bytes}))
	return nil
}
