/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

package client

import (
	"encoding/json"
	"net"
	"os/user"
	"path/filepath"
	"testing"
	"time"

	"github.com/zhaojh329/rtty-go/proto"
)

func TestCommandPermission(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}

	for _, enabled := range []bool{false, true} {
		name := "disabled"
		wantErr := rttyCmdErrPermit
		if enabled {
			name = "enabled"
			wantErr = rttyCmdErrNotFound
		}

		t.Run(name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			defer serverConn.Close()

			if err := serverConn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}

			cli := New(Config{EnableCommand: enabled})
			cli.msg = proto.NewMsgReaderWriter(proto.RoleRtty, clientConn)
			reader := proto.NewMsgReaderWriter(proto.RoleRttys, serverConn)
			command := filepath.Join(t.TempDir(), "missing-command")
			data := []byte(u.Username + "\x00" + command + "\x00request-token\x00\x00")
			done := make(chan error, 1)
			go func() { done <- handleCmdMsg(cli, data) }()

			typ, payload, err := reader.Read()
			if err != nil {
				t.Fatal(err)
			}

			if typ != proto.MsgTypeCmd {
				t.Fatalf("message type = %d, want %d", typ, proto.MsgTypeCmd)
			}

			var reply struct {
				Token string `json:"token"`
				Attrs struct {
					Err int `json:"err"`
				} `json:"attrs"`
			}
			if err := json.Unmarshal(payload, &reply); err != nil {
				t.Fatal(err)
			}

			if reply.Token != "request-token" || reply.Attrs.Err != wantErr {
				t.Fatalf("unexpected command reply: %s", payload)
			}

			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
