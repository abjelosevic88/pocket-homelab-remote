package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/abjelosevic88/pocket-homelab-remote/internal/store"
)

// fakeSSH is an SSH server that answers exec requests: "echo X" prints X,
// "exit N" ends with N, "sleep" waits until it is killed.
func fakeSSH(t *testing.T) int {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if c.User() == "me" && string(p) == "pw" {
			return nil, nil
		}
		return nil, fmt.Errorf("no")
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, creqs, err := nch.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						for req := range creqs {
							if req.Type != "exec" {
								_ = req.Reply(false, nil)
								continue
							}
							_ = req.Reply(true, nil)
							cmd := string(req.Payload[4:])
							code := 0
							switch {
							case strings.HasPrefix(cmd, "echo "):
								fmt.Fprintln(ch, strings.TrimPrefix(cmd, "echo "))
							case strings.HasPrefix(cmd, "exit "):
								code, _ = strconv.Atoi(strings.TrimPrefix(cmd, "exit "))
								fmt.Fprintln(ch.Stderr(), "failing")
							case cmd == "sleep":
								time.Sleep(3 * time.Second)
							}
							st := make([]byte, 4)
							binary.BigEndian.PutUint32(st, uint32(code))
							_, _ = ch.SendRequest("exit-status", false, st)
							return
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestSavedCommands(t *testing.T) {
	a := newTestApp(t, "")
	port := fakeSSH(t)
	mid := a.addMachine(a.alice, map[string]any{"name": "Server", "kind": "linux", "host": "127.0.0.1", "ssh_port": port, "username": "me", "password": "pw", "terminal_enabled": true})

	add := func(name, cmd string, timeout int) int64 {
		t.Helper()
		code, m, raw := a.do(a.alice, "POST", "/api/v1/commands", map[string]any{"machine_id": mid, "name": name, "command": cmd, "timeout_s": timeout})
		if code != http.StatusCreated {
			t.Fatalf("add command: %d %s", code, raw)
		}
		return int64(m["id"].(float64))
	}
	hello, fail, slow := add("Hello", "echo hello there", 0), add("Fail", "exit 3", 0), add("Slow", "sleep", 1)

	run := func(id int64, body any) map[string]any {
		t.Helper()
		code, m, raw := a.do(a.alice, "POST", fmt.Sprintf("/api/v1/commands/%d/run", id), body)
		if code != 200 {
			t.Fatalf("run: %d %s", code, raw)
		}
		return m
	}
	if m := run(hello, nil); m["ok"] != true || m["done"] != true || m["output"] != "hello there\n" {
		t.Errorf("hello = %v", m)
	}
	if m := run(fail, nil); m["ok"] != false || m["exit"] != float64(3) || !strings.Contains(m["output"].(string), "failing") {
		t.Errorf("fail = %v", m)
	}
	if m := run(slow, nil); m["ok"] != false || !strings.Contains(m["message"].(string), "time limit") {
		t.Errorf("slow = %v", m)
	}
	// a caller that stops waiting is told it started; the run goes on and is recorded
	if m := run(hello, map[string]any{"wait_ms": 0}); m["ok"] != true || m["done"] != false {
		t.Errorf("no wait = %v", m)
	}
	time.Sleep(300 * time.Millisecond)
	cs, _ := a.st.ListCommands(context.Background(), 1, mid)
	if len(cs) != 3 || cs[1].Name != "Hello" || !cs[1].LastOK || cs[1].LastOutput != "hello there\n" {
		t.Errorf("recorded = %+v", cs)
	}

	// validation, and Bob reaches none of it
	if code, _, _ := a.do(a.alice, "POST", "/api/v1/commands", map[string]any{"machine_id": mid, "name": "", "command": "x"}); code != 400 {
		t.Errorf("no name = %d", code)
	}
	if code, _, _ := a.do(a.bob, "POST", "/api/v1/commands", map[string]any{"machine_id": mid, "name": "x", "command": "x"}); code != 400 {
		t.Errorf("bob on alice's machine = %d", code)
	}
	for _, c := range []struct{ method, path string }{
		{"PUT", fmt.Sprintf("/api/v1/commands/%d", hello)}, {"DELETE", fmt.Sprintf("/api/v1/commands/%d", hello)}, {"POST", fmt.Sprintf("/api/v1/commands/%d/run", hello)},
	} {
		if code, _, raw := a.do(a.bob, c.method, c.path, map[string]any{"name": "x"}); code != 404 {
			t.Errorf("bob %s %s = %d %s", c.method, c.path, code, raw)
		}
	}
	// deleting the machine deletes its commands
	if code, _, _ := a.do(a.alice, "DELETE", fmt.Sprintf("/api/v1/machines/%d", mid), nil); code != 204 {
		t.Fatalf("delete machine = %d", code)
	}
	if cs, _ := a.st.ListCommands(context.Background(), 1, 0); len(cs) != 0 {
		t.Errorf("commands outlived their machine: %v", cs)
	}
}

// A linked app sees names, never the text or the output.
func TestCommandViewForLink(t *testing.T) {
	ctx := context.WithValue(context.Background(), linkAppKey, "devices")
	v := commandView(ctx, storeCommandSample())
	m := v.(map[string]any)
	if _, ok := m["command"]; ok {
		t.Errorf("link sees the command text: %v", m)
	}
	if _, ok := m["last_output"]; ok {
		t.Errorf("link sees the output: %v", m)
	}
	for _, c := range []struct {
		scope, method, path string
		want                bool
	}{
		{"remote:run", "GET", "/api/v1/commands", true},
		{"remote:run", "POST", "/api/v1/commands/4/run", true},
		{"remote:read remote:wake", "POST", "/api/v1/commands/4/run", false},
		{"remote:run", "POST", "/api/v1/commands", false},
		{"remote:run", "PUT", "/api/v1/commands/4", false},
		{"remote:run", "DELETE", "/api/v1/commands/4", false},
	} {
		if got := linkAllows(strings.Fields(c.scope), httptest.NewRequest(c.method, c.path, nil)); got != c.want {
			t.Errorf("%q %s %s = %v, want %v", c.scope, c.method, c.path, got, c.want)
		}
	}
}

func TestLimitedBuffer(t *testing.T) {
	b := limitedBuffer{max: 5}
	_, _ = b.Write([]byte("abc"))
	_, _ = b.Write([]byte("defg"))
	if got := b.String(); !strings.HasPrefix(got, "abcde\n") || !strings.Contains(got, "not kept") {
		t.Errorf("got %q", got)
	}
}

func storeCommandSample() store.Command {
	return store.Command{ID: 4, MachineID: 1, MachineName: "Server", Name: "Restart", Command: "sudo systemctl restart x", LastOutput: "secret"}
}
