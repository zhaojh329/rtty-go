/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/valyala/bytebufferpool"
)

// Proxy trust is independent of main-server roots and client credentials.
func newHTTPTLSConfig(cacerts []string) (*tls.Config, error) {
	config := &tls.Config{}
	if len(cacerts) == 0 {
		return config, nil // nil RootCAs selects the system trust store.
	}
	roots := x509.NewCertPool()
	loaded := 0
	for _, cacert := range cacerts {
		if cacert == "" {
			continue
		}
		data, err := os.ReadFile(cacert)
		if err != nil {
			return nil, fmt.Errorf("load http-cacert %q: %w", cacert, err)
		}
		if !roots.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("load http-cacert %q: no valid PEM certificates", cacert)
		}
		loaded++
	}
	if loaded > 0 {
		config.RootCAs = roots
	}
	return config, nil
}

type RttyHttpConn struct {
	active      atomic.Int64
	idleTimeout time.Duration
	conn        net.Conn
	data        chan *bytebufferpool.ByteBuffer
	ctx         context.Context
	cancel      context.CancelFunc
}

var httpBufPool = sync.Pool{
	New: func() any {
		return &HttpBuf{
			buf: make([]byte, 1024*32),
		}
	},
}

type HttpBuf struct {
	buf []byte
}

func handleHttpMsg(cli *RttyClient, data []byte) error {
	var saddr [18]byte

	isHttps := data[0] == 1

	copy(saddr[:], data[1:19])

	data = data[19:]

	daddr := net.IPv4(data[0], data[1], data[2], data[3]).String()
	dport := binary.BigEndian.Uint16(data[4:])
	data = data[6:]

	conn := &RttyHttpConn{
		data: make(chan *bytebufferpool.ByteBuffer, 100),
	}

	conn.ctx, conn.cancel = context.WithCancel(context.Background())

	var bb *bytebufferpool.ByteBuffer

	if len(data) > 0 {
		bb = bytebufferpool.Get()
		bb.Write(data)
	}

	if v, loaded := cli.httpCons.LoadOrStore(saddr, conn); loaded {
		conn := v.(*RttyHttpConn)
		if bb == nil {
			conn.cancel()
			return nil
		}
		select {
		case conn.data <- bb:
		case <-conn.ctx.Done():
			bytebufferpool.Put(bb)
		}
		return nil
	}

	if bb != nil {
		conn.data <- bb
		go conn.run(cli, isHttps, saddr, daddr, dport)
	}

	return nil
}

func (c *RttyHttpConn) run(cli *RttyClient, isHttps bool, saddr [18]byte, daddr string, dport uint16) {
	var conn net.Conn
	var err error
	if isHttps {
		err = cli.httpTLSErr
	}

	addr := net.JoinHostPort(daddr, fmt.Sprintf("%d", dport))

	dialer := &net.Dialer{
		Timeout: 3 * time.Second,
	}

	if cli.cfg.HTTPBindAddress != "" {
		ip, parseErr := netip.ParseAddr(cli.cfg.HTTPBindAddress)
		if parseErr != nil || !ip.Is4() {
			err = fmt.Errorf("invalid http-bind-address %q: expected an IPv4 address", cli.cfg.HTTPBindAddress)
		} else {
			dialer.LocalAddr = &net.TCPAddr{IP: net.IP(ip.AsSlice())}
		}
	}

	if err == nil {
		if isHttps {
			dialer := &tls.Dialer{
				NetDialer: dialer,
				Config:    cli.httpTLSConfig,
			}
			conn, err = dialer.DialContext(c.ctx, "tcp", addr)
		} else {
			conn, err = dialer.DialContext(c.ctx, "tcp", addr)
		}
	}
	if err != nil {
		c.cancel()
		cli.httpCons.CompareAndDelete(saddr, c)
		c.drain()

		log.Error().Err(err).Msg("Failed to connect to target address")
		cli.SendHttpMsg(saddr, nil)
		return
	}

	c.conn = conn
	c.idleTimeout = time.Duration(cli.cfg.HTTPTimeout) * time.Second

	defer func() {
		cli.httpCons.Delete(saddr)
		c.cancel()
	}()

	go c.loop()

	hb := httpBufPool.Get().(*HttpBuf)
	defer httpBufPool.Put(hb)

	for {
		n, _ := conn.Read(hb.buf)
		err := cli.SendHttpMsg(saddr, hb.buf[:n])
		if err != nil {
			log.Error().Err(err).Msg("send http msg fail")
			return
		}
		if n == 0 {
			return
		}
		c.active.Store(time.Now().Add(c.idleTimeout).Unix())
	}
}

func (c *RttyHttpConn) Write(data []byte) (int, error) {
	c.active.Store(time.Now().Add(c.idleTimeout).Unix())
	return c.conn.Write(data)
}

func (c *RttyHttpConn) loop() {
	tick := time.NewTicker(5 * time.Second)
	defer func() {
		tick.Stop()
		c.conn.Close()
		c.drain()
	}()

	for {
		select {
		case bb := <-c.data:
			_, err := c.Write(bb.B)
			bytebufferpool.Put(bb)
			if err != nil {
				return
			}
		case <-tick.C:
			if time.Now().Unix() > c.active.Load() {
				return
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *RttyHttpConn) drain() {
	for len(c.data) > 0 {
		bytebufferpool.Put(<-c.data)
	}
}
