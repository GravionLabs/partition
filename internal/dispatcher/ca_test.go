package dispatcher

import (
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func parseCert(t *testing.T, data []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatal("no PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

// connect serves the pair on loopback and connects as a client that trusts
// only the CA and asks for name.
func connect(t *testing.T, caPEM, certPEM, keyPEM []byte, name string) error {
	t.Helper()
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		if conn, err := ln.Accept(); err == nil {
			_ = conn.(*tls.Conn).Handshake()
			conn.Close()
		}
	}()
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("no CA in the PEM")
	}
	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{RootCAs: roots, ServerName: name})
	if err == nil {
		conn.Close()
	}
	<-done
	return err
}

// opensslAccepts verifies the chain with openssl, which curl and others use
// and which reads name constraints more strictly than Go. It is skipped
// without openssl.
func opensslAccepts(t *testing.T, host string, caPEM, certPEM []byte) {
	t.Helper()
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		return
	}
	dir := t.TempDir()
	caPath, certPath := filepath.Join(dir, "ca.crt"), filepath.Join(dir, "server.crt")
	if err := errors.Join(os.WriteFile(caPath, caPEM, 0o600), os.WriteFile(certPath, certPEM, 0o600)); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(openssl, "verify", "-purpose", "sslserver", "-CAfile", caPath, certPath).CombinedOutput()
	if err != nil {
		t.Errorf("%s: openssl verify: %v\n%s", host, err, out)
	}
}

// forge signs a certificate for any name with the key of the CA, as somebody
// who holds it could.
func forge(t *testing.T, caPEM, caKeyPEM []byte, name string, now time.Time) (certPEM, keyPEM []byte) {
	t.Helper()
	pair, err := tls.X509KeyPair(caPEM, caKeyPEM)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		Subject:     pkix.Name{CommonName: name},
		NotBefore:   now.Add(-time.Hour),
		NotAfter:    now.Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(name); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{name}
	}
	certPEM, keyPEM, err = sign(template, parseCert(t, caPEM), pair.PrivateKey.(crypto.Signer))
	if err != nil {
		t.Fatal(err)
	}
	return certPEM, keyPEM
}

func TestAClientThatTrustsTheCAConnectsByItsNameOnly(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		host   string
		others []string
	}{
		{"server.lan", []string{"other.lan", "lan", "serverxlan", "192.168.1.10", "2001:db8::1"}},
		{"server", []string{"other", "server.example.com", "10.0.0.1"}},
		{"192.168.1.10", []string{"192.168.1.11", "2001:db8::1", "server.lan", "example.com"}},
		{"2001:db8::10", []string{"2001:db8::11", "192.168.1.10", "example.com"}},
	} {
		caPEM, caKeyPEM, err := GenerateCA(tc.host, now)
		if err != nil {
			t.Fatal(err)
		}
		certPEM, keyPEM, err := GenerateServerCert(caPEM, caKeyPEM, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := connect(t, caPEM, certPEM, keyPEM, tc.host); err != nil {
			t.Errorf("%s: %v", tc.host, err)
		}
		opensslAccepts(t, tc.host, caPEM, certPEM)
		for _, other := range tc.others {
			// The certificate of the server is not one for another name.
			if err := connect(t, caPEM, certPEM, keyPEM, other); err == nil {
				t.Errorf("%s: accepted as %s", tc.host, other)
			}
			// And the CA cannot make one that a client accepts.
			forged, forgedKey := forge(t, caPEM, caKeyPEM, other, now)
			err := connect(t, caPEM, forged, forgedKey, other)
			var invalid x509.CertificateInvalidError
			if !errors.As(err, &invalid) || invalid.Reason != x509.CANotAuthorizedForThisName {
				t.Errorf("%s: a certificate for %s: %v, want it refused by the name constraints", tc.host, other, err)
			}
		}
	}
}

func TestTheCAAndItsCertificates(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 2, 10, 0, 0, 0, time.UTC)
	caPEM, caKeyPEM, err := GenerateCA("Server.LAN", now)
	if err != nil {
		t.Fatal(err)
	}
	ca := parseCert(t, caPEM)
	if !ca.IsCA || !ca.MaxPathLenZero || ca.KeyUsage != x509.KeyUsageCertSign || !ca.PermittedDNSDomainsCritical {
		t.Errorf("CA: IsCA %v, path length zero %v, usage %v, critical %v",
			ca.IsCA, ca.MaxPathLenZero, ca.KeyUsage, ca.PermittedDNSDomainsCritical)
	}
	if ca.Subject.CommonName != "partition CA server.lan" {
		t.Errorf("CA name = %q", ca.Subject.CommonName)
	}
	if want := now.AddDate(5, 0, 0); !ca.NotAfter.Equal(want) {
		t.Errorf("CA ends %v, want %v", ca.NotAfter, want)
	}
	for _, at := range []time.Time{now, now.AddDate(2, 0, 0), ca.NotAfter.AddDate(0, -1, 0)} {
		certPEM, _, err := GenerateServerCert(caPEM, caKeyPEM, at)
		if err != nil {
			t.Fatal(err)
		}
		cert := parseCert(t, certPEM)
		if cert.IsCA || cert.NotAfter.Sub(cert.NotBefore) > 365*24*time.Hour || cert.NotAfter.After(ca.NotAfter) {
			t.Errorf("at %v: IsCA %v, valid %v to %v", at, cert.IsCA, cert.NotBefore, cert.NotAfter)
		}
		if err := cert.CheckSignatureFrom(ca); err != nil {
			t.Errorf("at %v: %v", at, err)
		}
	}
	if _, _, err := GenerateServerCert(caPEM, caKeyPEM, ca.NotAfter); err == nil {
		t.Error("an ended CA signed a certificate")
	}
	for _, host := range []string{"", ".lan", "server.", "*.lan", "server:8443", "my server", "https://server"} {
		if _, _, err := GenerateCA(host, now); err == nil {
			t.Errorf("a CA for %q was made", host)
		}
	}
	// The self-signed certificate of the worker listener is no CA.
	certPEM, keyPEM, err := GenerateCert("server.lan", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := GenerateServerCert(certPEM, keyPEM, now); err == nil {
		t.Error("the certificate of the workers signed a certificate")
	}
}

func TestRenewingKeepsTheCAAndNeverOverwrites(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	read := func(name string) []byte {
		data, err := os.ReadFile(path(name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	now := time.Now()
	if _, err := WriteCA("server.lan", path("ca.crt"), path("ca.key"), now); err != nil {
		t.Fatal(err)
	}
	caPEM, caKeyPEM := read("ca.crt"), read("ca.key")
	write := func(name string, at time.Time) (string, error) {
		return WriteServerCert(path("ca.crt"), path("ca.key"), path(name+".crt"), path(name+".key"), at)
	}
	first, err := write("first", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := write("second", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("renewing made the same certificate")
	}
	// A device that has only the CA trusts the old and the new certificate.
	for _, name := range []string{"first", "second"} {
		if err := connect(t, caPEM, read(name+".crt"), read(name+".key"), "server.lan"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"ca.key", "first.key", "second.key"} {
		info, err := os.Stat(path(name))
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("%s: mode = %o, want 600", name, mode)
		}
	}

	kept := read("first.crt")
	if _, err := write("first", now); err == nil {
		t.Error("a server certificate was overwritten")
	}
	if _, err := WriteCA("server.lan", path("ca.crt"), path("ca.key"), now); err == nil {
		t.Error("the CA was overwritten")
	}
	if _, err := WriteCA("server.lan", path("ca.crt"), path("new.key"), now); err == nil {
		t.Error("the certificate of the CA was overwritten")
	}
	if _, err := os.Stat(path("new.key")); !os.IsNotExist(err) {
		t.Error("a failed write left a key behind")
	}
	for name, want := range map[string][]byte{"ca.crt": caPEM, "ca.key": caKeyPEM, "first.crt": kept} {
		if string(read(name)) != string(want) {
			t.Errorf("%s changed", name)
		}
	}
}
