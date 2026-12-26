/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package main

import (
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/kylelemons/go-gypsy/yaml"
	"github.com/rs/zerolog/log"
	"github.com/urfave/cli/v3"
	"github.com/zhaojh329/rtty-go/internal/client"
	"github.com/zhaojh329/rtty-go/proto"
)

func parseConfig(c *cli.Command) (client.Config, error) {
	cfg := client.Config{Host: "localhost", Heartbeat: 30, HTTPTimeout: 30, Port: 5912}
	var yamlCfg *yaml.File
	var err error

	conf := c.String("conf")
	if conf != "" {
		yamlCfg, err = yaml.ReadFile(conf)
		if err != nil {
			return cfg, fmt.Errorf(`read config file: %s`, err.Error())
		}
	}

	fields := map[string]any{
		"group":             &cfg.Group,
		"id":                &cfg.ID,
		"host":              &cfg.Host,
		"bind-address":      &cfg.BindAddress,
		"port":              &cfg.Port,
		"description":       &cfg.Description,
		"token":             &cfg.Token,
		"heartbeat":         &cfg.Heartbeat,
		"http-timeout":      &cfg.HTTPTimeout,
		"http-bind-address": &cfg.HTTPBindAddress,
		"username":          &cfg.Username,
		"reconnect":         &cfg.Reconnect,
		"enable-command":    &cfg.EnableCommand,
		"ssl":               &cfg.SSL,
		"cacert":            &cfg.CACert,
		"http-cacert":       &cfg.HTTPCACerts,
		"cert":              &cfg.SSLCert,
		"key":               &cfg.SSLKey,
	}

	for name, opt := range fields {
		if yamlCfg != nil {
			if err := getConfigOpt(yamlCfg, name, opt); err != nil {
				return cfg, err
			}
		}
		getFlagOpt(c, name, opt)
	}

	getFlagOpt(c, "f", &cfg.Username)
	getFlagOpt(c, "a", &cfg.Reconnect)

	if cfg.ID == "" {
		return cfg, fmt.Errorf("you must specify an id for your device")
	}

	if cfg.HTTPBindAddress != "" {
		ip, err := netip.ParseAddr(cfg.HTTPBindAddress)
		if err != nil || !ip.Is4() {
			return cfg, fmt.Errorf("invalid http-bind-address %q: expected an IPv4 address", cfg.HTTPBindAddress)
		}
	}

	if cfg.BindAddress != "" && net.ParseIP(cfg.BindAddress) == nil {
		return cfg, fmt.Errorf("invalid bind address %q", cfg.BindAddress)
	}

	if strings.ContainsAny(cfg.ID, " ") || len(cfg.ID) > proto.MaximumDevIDLen {
		return cfg, fmt.Errorf("invalid device id: must be 1-32 characters and cannot contain spaces")
	}

	if strings.ContainsAny(cfg.Group, " ") || len(cfg.Group) > proto.MaximumGroupLen {
		return cfg, fmt.Errorf("invalid group: must be 1-16 characters and cannot contain spaces")
	}

	if len(cfg.Description) > proto.MaximumDescLen {
		return cfg, fmt.Errorf("description too long: must be 1-126 characters")
	}

	if cfg.Heartbeat < 5 {
		cfg.Heartbeat = 5
		log.Warn().Msgf("heartbeat interval too low, setting to minimum 5 seconds")
	}

	if cfg.HTTPTimeout < 5 {
		cfg.HTTPTimeout = 5
		log.Warn().Msg("HTTP timeout too short, set to 5s")
	}

	if cfg.HTTPTimeout > 255 {
		cfg.HTTPTimeout = 255
		log.Warn().Msg("HTTP timeout too long, set to 255s")
	}

	return cfg, nil
}

func getConfigOpt(yamlCfg *yaml.File, name string, opt any) error {
	var num int64
	var err error

	switch opt := opt.(type) {
	case *[]string:
		var val string
		val, err = yamlCfg.Get(name)
		if err == nil && val != "" {
			for _, item := range strings.Split(val, ",") {
				item = strings.TrimSpace(item)
				if item != "" {
					*opt = append(*opt, item)
				}
			}
		}
	case *string:
		var val string
		val, err = yamlCfg.Get(name)
		if err == nil {
			*opt = val
		}
	case *bool:
		var val bool
		val, err = yamlCfg.GetBool(name)
		if err == nil {
			*opt = val
		}
	case *int, *uint, *uint8, *uint16:
		num, err = yamlCfg.GetInt(name)
		if err == nil {
			switch opt := opt.(type) {
			case *int:
				*opt = int(num)
			case *uint:
				*opt = uint(num)
			case *uint8:
				*opt = uint8(num)
			case *uint16:
				*opt = uint16(num)
			}
		}
	default:
		return fmt.Errorf("unsupported type for option %s", name)
	}

	if err != nil {
		if _, ok := err.(*yaml.NodeNotFound); ok {
			return nil
		}
		return fmt.Errorf(`invalud "%s": %w`, name, err)
	}

	return nil
}

func getFlagOpt(c *cli.Command, name string, opt any) {
	if !c.IsSet(name) {
		return
	}

	switch opt := opt.(type) {
	case *[]string:
		values := c.StringSlice(name)
		*opt = nil
		for _, value := range values {
			if value != "" {
				*opt = append(*opt, value)
			}
		}
	case *string:
		*opt = c.String(name)
	case *int:
		*opt = c.Int(name)
	case *uint:
		*opt = c.Uint(name)
	case *uint8:
		*opt = c.Uint8(name)
	case *uint16:
		*opt = c.Uint16(name)
	case *bool:
		*opt = c.Bool(name)
	}
}
