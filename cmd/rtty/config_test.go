package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
	"github.com/zhaojh329/rtty-go/internal/client"
)

func TestParseConfig(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "rtty.conf")
	if err := os.WriteFile(conf, []byte("id: configured\nhost: example.net\nport: 7000\n"), 0600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		args    []string
		wantID  string
		wantErr string
	}{
		{name: "missing ID", args: []string{"rtty"}, wantErr: "you must specify an id"},
		{name: "invalid group", args: []string{"rtty", "--id", "device", "--group", "bad group"}, wantID: "device", wantErr: "invalid group"},
		{name: "flag overrides config", args: []string{"rtty", "--conf", conf, "--id", "bad id"}, wantID: "bad id", wantErr: "invalid device id"},
		{name: "invalid bind address", args: []string{"rtty", "--id", "device", "--bind-address", "not-an-ip"}, wantID: "device", wantErr: "invalid bind address"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cfg client.Config
			var parseErr error
			cmd := &cli.Command{
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "conf"},
					&cli.StringFlag{Name: "id"},
					&cli.StringFlag{Name: "group"},
					&cli.StringFlag{Name: "host"},
					&cli.StringFlag{Name: "bind-address", Aliases: []string{"b"}},
					&cli.Uint16Flag{Name: "port"},
				},
				Action: func(_ context.Context, c *cli.Command) error {
					cfg, parseErr = parseConfig(c)
					return nil
				},
			}

			if err := cmd.Run(context.Background(), tt.args); err != nil {
				t.Fatal(err)
			}

			if parseErr == nil || !strings.Contains(parseErr.Error(), tt.wantErr) {
				t.Fatalf("parseConfig() error = %v, want %q", parseErr, tt.wantErr)
			}
			if cfg.ID != tt.wantID {
				t.Errorf("ID = %q, want %q", cfg.ID, tt.wantID)
			}
			if tt.name == "missing ID" && (cfg.Host != "localhost" || cfg.Port != 5912 || cfg.Heartbeat != 30) {
				t.Errorf("defaults changed: Host = %q, Port = %d, Heartbeat = %d", cfg.Host, cfg.Port, cfg.Heartbeat)
			}
			if tt.name == "flag overrides config" && (cfg.Host != "example.net" || cfg.Port != 7000) {
				t.Errorf("config file values lost: Host = %q, Port = %d", cfg.Host, cfg.Port)
			}
		})
	}
}

func TestHTTPTimeoutConfig(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		args []string
		want int
	}{
		{name: "default", want: 30},
		{name: "flag", args: []string{"--http-timeout", "60"}, want: 60},
		{name: "minimum", args: []string{"--http-timeout", "5"}, want: 5},
		{name: "maximum", args: []string{"--http-timeout", "255"}, want: 255},
		{name: "negative", args: []string{"--http-timeout", "-1"}, want: 5},
		{name: "zero", args: []string{"--http-timeout", "0"}, want: 5},
		{name: "too large", args: []string{"--http-timeout", "256"}, want: 255},
		{name: "yaml", yaml: "http-timeout: 45\n", want: 45},
		{name: "yaml too small", yaml: "http-timeout: 4\n", want: 5},
		{name: "yaml too large", yaml: "http-timeout: 256\n", want: 255},
		{name: "flag overrides yaml", yaml: "http-timeout: 45\n", args: []string{"--http-timeout", "90"}, want: 90},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := filepath.Join(t.TempDir(), "rtty.conf")
			if err := os.WriteFile(conf, []byte("id: device\n"+tt.yaml), 0600); err != nil {
				t.Fatal(err)
			}

			cmd := &cli.Command{
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "conf"},
					&cli.IntFlag{Name: "http-timeout"},
				},
				Action: func(_ context.Context, c *cli.Command) error {
					cfg, err := parseConfig(c)
					if err != nil {
						return err
					}

					if cfg.HTTPTimeout != tt.want {
						t.Errorf("HTTPTimeout = %d, want %d", cfg.HTTPTimeout, tt.want)
					}

					return nil
				},
			}

			args := append([]string{"rtty", "--conf", conf}, tt.args...)
			if err := cmd.Run(context.Background(), args); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestEnableCommandConfig(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		args []string
		want bool
	}{
		{name: "default"},
		{name: "flag", args: []string{"--enable-command"}, want: true},
		{name: "yaml enabled", yaml: "enable-command: true\n", want: true},
		{name: "yaml disabled", yaml: "enable-command: false\n"},
		{name: "flag enables over yaml", yaml: "enable-command: false\n", args: []string{"--enable-command"}, want: true},
		{name: "flag disables over yaml", yaml: "enable-command: true\n", args: []string{"--enable-command=false"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{"rtty", "--id", "device"}
			if tt.yaml != "" {
				conf := filepath.Join(t.TempDir(), "rtty.conf")
				if err := os.WriteFile(conf, []byte(tt.yaml), 0600); err != nil {
					t.Fatal(err)
				}

				args = append(args, "--conf", conf)
			}

			cmd := &cli.Command{
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "id"},
					&cli.StringFlag{Name: "conf"},
					&cli.BoolFlag{Name: "enable-command"},
				},
				Action: func(_ context.Context, c *cli.Command) error {
					cfg, err := parseConfig(c)
					if err != nil {
						return err
					}

					if cfg.EnableCommand != tt.want {
						t.Errorf("EnableCommand = %t, want %t", cfg.EnableCommand, tt.want)
					}

					return nil
				},
			}

			if err := cmd.Run(context.Background(), append(args, tt.args...)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHTTPCACertConfig(t *testing.T) {
	for _, tt := range []struct {
		name, yaml string
		want       []string
		args       []string
	}{
		{name: "default"},
		{name: "yaml", yaml: "http-cacert: proxy.pem\n", want: []string{"proxy.pem"}},
		{name: "flag", args: []string{"--http-cacert", "flag.pem"}, want: []string{"flag.pem"}},
		{name: "override", yaml: "http-cacert: proxy.pem\n", args: []string{"--http-cacert", "flag.pem"}, want: []string{"flag.pem"}},
		{name: "multiple flags", args: []string{"--http-cacert", "first.pem", "--http-cacert", "last.pem"}, want: []string{"first.pem", "last.pem"}},
		{name: "empty uses system", yaml: "http-cacert: proxy.pem\n", args: []string{"--http-cacert="}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conf := filepath.Join(t.TempDir(), "rtty.conf")
			if err := os.WriteFile(conf, []byte("id: device\ncacert: main.pem\n"+tt.yaml), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := &cli.Command{
				Flags: []cli.Flag{&cli.StringFlag{Name: "conf"}, &cli.StringSliceFlag{Name: "http-cacert"}},
				Action: func(_ context.Context, c *cli.Command) error {
					cfg, err := parseConfig(c)
					if err != nil {
						return err
					}
					if !reflect.DeepEqual(cfg.HTTPCACerts, tt.want) || cfg.CACert != "main.pem" {
						t.Errorf("proxy CA=%q main CA=%q", cfg.HTTPCACerts, cfg.CACert)
					}
					return nil
				},
			}
			args := append([]string{"rtty", "--conf", conf}, tt.args...)
			if err := cmd.Run(context.Background(), args); err != nil {
				t.Fatal(err)
			}
		})
	}
}
