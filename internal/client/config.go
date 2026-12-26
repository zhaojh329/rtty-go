/* SPDX-License-Identifier: MIT */

package client

type Config struct {
	Group           string
	ID              string
	Host            string
	BindAddress     string
	Port            uint16
	Description     string
	Token           string
	Heartbeat       uint8
	HTTPBindAddress string
	HTTPTimeout     int
	HTTPCACerts     []string
	Username        string
	Reconnect       bool
	EnableCommand   bool
	SSL             bool
	CACert          string
	SSLCert         string
	SSLKey          string
}
