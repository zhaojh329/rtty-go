/* SPDX-License-Identifier: MIT */

package client

import (
	"crypto/x509"
	"fmt"
	"os"
)

func loadCACertFile(roots *x509.CertPool, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if roots.AppendCertsFromPEM(data) {
		return nil
	}
	cert, err := x509.ParseCertificate(data)
	if err != nil {
		return fmt.Errorf("no valid PEM or DER certificate: %w", err)
	}
	roots.AddCert(cert)
	return nil
}
