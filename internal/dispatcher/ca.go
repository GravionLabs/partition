package dispatcher

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	// caYears is how long the CA holds that the devices install.
	caYears = 5
	// serverValidity is the longest a certificate of the CA holds. Renewing
	// it touches no device.
	serverValidity = 365 * 24 * time.Hour
	// noDNSName is the only DNS tree the CA of an IP address may sign for:
	// .invalid names exist nowhere (RFC 2606). Without a permitted tree the
	// CA could sign for every DNS name.
	noDNSName = "partition.invalid"
)

var hostLabels = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`)

// GenerateCA makes a CA for server certificates that is limited by name
// constraints to one host name or IP address, and returns its certificate and
// key in PEM. A CA of a DNS name may also sign for names below it, as name
// constraints work; a CA of an IP address signs for that address only.
func GenerateCA(host string, now time.Time) (certPEM, keyPEM []byte, err error) {
	template := &x509.Certificate{
		NotBefore:                   now.Add(-time.Hour),
		NotAfter:                    now.AddDate(caYears, 0, 0),
		KeyUsage:                    x509.KeyUsageCertSign,
		ExtKeyUsage:                 []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid:       true,
		IsCA:                        true,
		MaxPathLenZero:              true,
		PermittedDNSDomainsCritical: true,
	}
	// A constraint limits only its own type of name, so each CA also closes
	// the other type.
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
		template.PermittedIPRanges = []*net.IPNet{singleAddress(ip)}
		template.PermittedDNSDomains = []string{noDNSName}
	} else {
		host = strings.ToLower(host)
		if len(host) > 253 || !hostLabels.MatchString(host) {
			return nil, nil, fmt.Errorf("cert: %q is no host name or IP address", host)
		}
		template.PermittedDNSDomains = []string{host}
		template.ExcludedIPRanges = []*net.IPNet{
			{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)},
			{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)},
		}
	}
	// The common name is what the trust stores list and remove it by.
	template.Subject = pkix.Name{CommonName: "partition CA " + host, Organization: []string{"partition"}}
	return sign(template, nil, nil)
}

func singleAddress(ip net.IP) *net.IPNet {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(8*len(ip), 8*len(ip))}
}

// GenerateServerCert makes a certificate and key in PEM, signed by the CA, for
// the name the CA is limited to. It holds for a year, or until the CA ends.
func GenerateServerCert(caCertPEM, caKeyPEM []byte, now time.Time) (certPEM, keyPEM []byte, err error) {
	pair, err := tls.X509KeyPair(caCertPEM, caKeyPEM)
	if err != nil {
		return nil, nil, fmt.Errorf("cert: CA: %w", err)
	}
	ca, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, fmt.Errorf("cert: CA: %w", err)
	}
	signer, ok := pair.PrivateKey.(crypto.Signer)
	if !ok || !ca.IsCA {
		return nil, nil, errors.New("cert: the certificate is no CA")
	}
	if !now.Before(ca.NotAfter) {
		return nil, nil, fmt.Errorf("cert: the CA ended on %s", ca.NotAfter.Format(time.DateOnly))
	}
	template := &x509.Certificate{
		NotBefore:             now.Add(-time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	template.NotAfter = template.NotBefore.Add(serverValidity)
	if template.NotAfter.After(ca.NotAfter) {
		template.NotAfter = ca.NotAfter
	}
	switch {
	case len(ca.PermittedIPRanges) == 1:
		template.IPAddresses = []net.IP{ca.PermittedIPRanges[0].IP}
	case len(ca.PermittedIPRanges) == 0 && len(ca.PermittedDNSDomains) == 1:
		template.DNSNames = ca.PermittedDNSDomains
	default:
		return nil, nil, errors.New("cert: the CA is not limited to one name; make it with partition cert ca")
	}
	// Not the name itself: OpenSSL reads a common name that looks like a host
	// name as one, and the CA of an IP address permits none.
	template.Subject = pkix.Name{CommonName: "partition server", Organization: []string{"partition"}}
	return sign(template, ca, signer)
}

// sign gives the template a serial number and a new ECDSA P-256 key and signs
// it with the parent, or with its own key when there is none.
func sign(template, parent *x509.Certificate, parentKey crypto.Signer) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	if parent == nil {
		parent, parentKey = template, key
	}
	template.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// WriteCA makes a CA for host, writes it as WriteCert does and returns the
// fingerprint of its certificate. It never overwrites a file.
func WriteCA(host, certPath, keyPath string, now time.Time) (string, error) {
	certPEM, keyPEM, err := GenerateCA(host, now)
	if err != nil {
		return "", err
	}
	return writePair(certPEM, keyPEM, certPath, keyPath)
}

// WriteServerCert makes a certificate signed by the CA of the two files,
// writes it as WriteCert does and returns its fingerprint. It never overwrites
// a file, and it only reads the CA.
func WriteServerCert(caCertPath, caKeyPath, certPath, keyPath string, now time.Time) (string, error) {
	caCertPEM, err := os.ReadFile(caCertPath)
	if err != nil {
		return "", fmt.Errorf("cert: CA: %w", err)
	}
	caKeyPEM, err := os.ReadFile(caKeyPath)
	if err != nil {
		return "", fmt.Errorf("cert: CA: %w", err)
	}
	certPEM, keyPEM, err := GenerateServerCert(caCertPEM, caKeyPEM, now)
	if err != nil {
		return "", err
	}
	return writePair(certPEM, keyPEM, certPath, keyPath)
}
