package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"

	"github.com/abjelosevic88/pocket-homelab-remote/internal/store"
)

// ---- saved commands ----
//
// A person saves shell commands on their computers (Machines → Commands) and
// runs them from here over SSH with the computer's own sign-in. Another
// Pocket app linked with remote:run (a Smart button in Pocket Devices) may
// list them by name and run one, never anything else: it cannot send a
// command of its own, read the text or see the output.
//
// A run lives on its own (up to the command's time limit) whoever started
// it; the caller waits as long as it likes (wait_ms) and is told "still
// running" when it stops waiting first. The same command does not run twice
// at once.

const (
	commandOutputMax  = 16 << 10 // kept from a run, the start of it
	commandStoredMax  = 4 << 10  // kept on the command as its last output
	commandWaitMax    = 60_000
	commandTimeoutMax = 3600
)

// commandResult is the outcome of one run.
type commandResult struct {
	OK      bool   `json:"ok"`
	Done    bool   `json:"done"`
	Exit    int    `json:"exit"`
	Output  string `json:"output,omitempty"`
	TookMS  int64  `json:"took_ms"`
	Message string `json:"message"`
}

// runningCommands is the set of commands running now.
type runningCommands struct {
	mu  sync.Mutex
	ids map[int64]bool
}

func (rc *runningCommands) start(id int64) bool {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.ids == nil {
		rc.ids = map[int64]bool{}
	}
	if rc.ids[id] {
		return false
	}
	rc.ids[id] = true
	return true
}

func (rc *runningCommands) end(id int64) {
	rc.mu.Lock()
	delete(rc.ids, id)
	rc.mu.Unlock()
}

// commandView is a command as the caller may see it: a linked app gets the
// name and the computer, not the text or the output.
func commandView(ctx context.Context, c store.Command) any {
	if linkApp(ctx) == "" {
		return c
	}
	return map[string]any{"id": c.ID, "machine_id": c.MachineID, "machine_name": c.MachineName, "name": c.Name,
		"last_run_at": c.LastRunAt, "last_ok": c.LastOK}
}

func (s *Server) handleListCommands(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cs, err := s.store.ListCommands(ctx, actorID(ctx), int64(queryInt(r, "machine_id")))
	if err != nil {
		s.fail(w, err, "commands")
		return
	}
	out := make([]any, 0, len(cs))
	for _, c := range cs {
		out = append(out, commandView(ctx, c))
	}
	writeJSON(w, http.StatusOK, out)
}

type commandIn struct {
	MachineID int64  `json:"machine_id"`
	Name      string `json:"name"`
	Command   string `json:"command"`
	TimeoutS  int    `json:"timeout_s"`
	Sort      int    `json:"sort"`
}

func (in *commandIn) check() string {
	in.Name = strings.TrimSpace(in.Name)
	in.Command = strings.TrimSpace(strings.ReplaceAll(in.Command, "\r\n", "\n"))
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 80:
		return "give the command a name (up to 80 characters)"
	case in.Command == "":
		return "write the command to run"
	case len(in.Command) > 4000:
		return "the command is at most 4000 characters (put a longer one in a script on the computer)"
	}
	if in.TimeoutS == 0 {
		in.TimeoutS = 60
	}
	if in.TimeoutS < 1 || in.TimeoutS > commandTimeoutMax {
		return "let it run 1 to 3600 seconds"
	}
	return ""
}

func (s *Server) handleCreateCommand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	var in commandIn
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if msg := in.check(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if _, err := s.store.GetMachine(ctx, uid, in.MachineID); err != nil {
		writeErr(w, http.StatusBadRequest, "pick one of your computers")
		return
	}
	c := store.Command{MachineID: in.MachineID, Name: in.Name, Command: in.Command, TimeoutS: in.TimeoutS, Sort: in.Sort}
	if err := s.store.CreateCommand(ctx, uid, &c); err != nil {
		s.fail(w, err, "save command")
		return
	}
	got, err := s.store.GetCommand(ctx, uid, c.ID)
	if err != nil {
		s.fail(w, err, "command")
		return
	}
	writeJSON(w, http.StatusCreated, got)
}

func (s *Server) handleUpdateCommand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	cur, err := s.store.GetCommand(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "command")
		return
	}
	in := commandIn{MachineID: cur.MachineID, Name: cur.Name, Command: cur.Command, TimeoutS: cur.TimeoutS, Sort: cur.Sort}
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if msg := in.check(); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	cur.Name, cur.Command, cur.TimeoutS, cur.Sort = in.Name, in.Command, in.TimeoutS, in.Sort
	if err := s.store.UpdateCommand(ctx, uid, &cur); err != nil {
		s.fail(w, err, "save command")
		return
	}
	got, err := s.store.GetCommand(ctx, uid, cur.ID)
	if err != nil {
		s.fail(w, err, "command")
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) handleDeleteCommand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := s.store.DeleteCommand(ctx, actorID(ctx), idParam(r, "id")); err != nil {
		s.fail(w, err, "delete command")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRunCommand: POST /commands/{id}/run {"wait_ms"} runs a saved command
// and waits up to wait_ms (default 30 s, at most 60 s) for it to finish.
func (s *Server) handleRunCommand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actorID(ctx)
	c, err := s.store.GetCommand(ctx, uid, idParam(r, "id"))
	if err != nil {
		s.fail(w, err, "command")
		return
	}
	var in struct {
		WaitMS *int `json:"wait_ms"`
	}
	if r.ContentLength != 0 {
		_ = decode(r, &in)
	}
	wait := 30_000
	if in.WaitMS != nil {
		wait = min(max(*in.WaitMS, 0), commandWaitMax)
	}
	m, err := s.store.GetMachine(ctx, uid, c.MachineID)
	if err != nil {
		writeJSON(w, http.StatusOK, commandResult{Done: true, Exit: -1, Message: "the computer of this command is gone"})
		return
	}
	if !s.running.start(c.ID) {
		writeJSON(w, http.StatusOK, commandResult{Done: false, Exit: -1, Message: c.Name + " is still running from the last time"})
		return
	}
	by := firstNonEmpty(linkApp(ctx), "remote")
	done := make(chan commandResult, 1)
	go func() {
		defer s.running.end(c.ID)
		res := s.runCommand(context.WithoutCancel(ctx), uid, m, c)
		_ = s.store.CommandRan(context.Background(), uid, c.ID, store.Now(), res.OK, res.Exit, clip(res.Output, commandStoredMax), by)
		s.publish(context.Background(), uid, "remote.command_run", m.Name, map[string]any{"command_id": c.ID, "command": c.Name,
			"machine_id": m.ID, "machine": m.Name, "ok": res.OK, "exit": res.Exit, "took_ms": res.TookMS, "via": by})
		done <- res
	}()
	timer := time.NewTimer(time.Duration(wait) * time.Millisecond)
	defer timer.Stop()
	select {
	case res := <-done:
		if linkApp(ctx) != "" {
			res.Output = "" // a linked app is told how it went, not what it printed
		}
		writeJSON(w, http.StatusOK, res)
	case <-timer.C:
		writeJSON(w, http.StatusOK, commandResult{OK: true, Done: false, Message: c.Name + " started on " + m.Name})
	case <-ctx.Done():
	}
}

// runCommand signs in to the machine and runs the command, at most its time limit.
func (s *Server) runCommand(ctx context.Context, uid int64, m store.Machine, c store.Command) commandResult {
	start := time.Now()
	res := func(ok bool, exit int, out, msg string) commandResult {
		return commandResult{OK: ok, Done: true, Exit: exit, Output: out, TookMS: time.Since(start).Milliseconds(), Message: msg}
	}
	if isDemoHost(m.Host) {
		return res(true, 0, "demo: "+c.Command+"\n", "Ran "+c.Name+" on "+m.Name+" (a demo, nothing ran)")
	}
	timeout := time.Duration(c.TimeoutS) * time.Second
	if c.TimeoutS <= 0 || c.TimeoutS > commandTimeoutMax {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	sc, release, err := s.sshFor(ctx, uid, m)
	if err != nil {
		return res(false, -1, "", err.Error())
	}
	defer release()
	defer sc.Close()
	sess, err := sc.NewSession()
	if err != nil {
		return res(false, -1, "", m.Name+" did not open a shell: "+err.Error())
	}
	defer sess.Close()
	var out limitedBuffer
	out.max = commandOutputMax
	sess.Stdout, sess.Stderr = &out, &out
	errc := make(chan error, 1)
	go func() { errc <- sess.Run(c.Command) }()
	select {
	case err = <-errc:
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		sc.Close()
		return res(false, -1, out.String(), fmt.Sprintf("%s was stopped after %s (its time limit)", c.Name, timeout))
	}
	var ee *ssh.ExitError
	switch {
	case err == nil:
		return res(true, 0, out.String(), "Ran "+c.Name+" on "+m.Name)
	case errors.As(err, &ee):
		return res(false, ee.ExitStatus(), out.String(), fmt.Sprintf("%s ended with exit code %d", c.Name, ee.ExitStatus()))
	}
	return res(false, -1, out.String(), c.Name+" on "+m.Name+": "+err.Error())
}

// sshFor signs in to a machine over SSH: through Pocket Wave for an agent
// computer, else with its saved sign-in (straight or through another one).
func (s *Server) sshFor(ctx context.Context, uid int64, m store.Machine) (*ssh.Client, func(), error) {
	if m.AgentID == 0 {
		return s.sshClient(ctx, uid, m, "to run a command")
	}
	nc, pass, err := s.agentSSH(ctx, m)
	if err != nil {
		return nil, nil, err
	}
	hostKey := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if m.HostKey != "" && strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))) != m.HostKey {
			return errHostKeyChanged
		}
		return nil
	}
	cfg := &ssh.ClientConfig{User: s.agentLogin(m), Auth: []ssh.AuthMethod{ssh.Password(pass)}, HostKeyCallback: hostKey, Timeout: 15 * time.Second}
	cc, chans, reqs, err := ssh.NewClientConn(nc, "agent", cfg)
	if err != nil {
		nc.Close()
		return nil, nil, fmt.Errorf("Pocket Wave on %s: %w", m.Name, err)
	}
	return ssh.NewClient(cc, chans, reqs), func() {}, nil
}

// limitedBuffer keeps the first max bytes written to it.
type limitedBuffer struct {
	mu   sync.Mutex
	b    bytes.Buffer
	max  int
	more bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	room := max(l.max-l.b.Len(), 0)
	if len(p) > room {
		l.more = true
	}
	l.b.Write(p[:min(room, len(p))])
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := strings.ToValidUTF8(l.b.String(), "")
	if l.more {
		s += "\n… (more output not kept)"
	}
	return s
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "\n…"
}
