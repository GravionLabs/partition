package main

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/dispatcher"
)

func TestAWorkerIsToldTheNameOfTheCertificateAndThePortOfTheListener(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]string{
		"server.lan":   "https://server.lan:8443",
		"192.168.1.10": "https://192.168.1.10:8443",
		"fd00::1":      "https://[fd00::1]:8443",
	} {
		certPEM, keyPEM, err := dispatcher.GenerateCert(host, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatal(err)
		}
		got := workerListener(pair, "10.0.0.1:8443")
		if got.URL != want || got.Fingerprint != dispatcher.Fingerprint(pair.Certificate[0]) {
			t.Errorf("%s: %+v", host, got)
		}
	}
}
