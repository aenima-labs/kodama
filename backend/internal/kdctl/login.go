package kdctl

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"time"
)

func (a *app) login(args []string) error {
	fs := a.flags("login")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() != 0 {
		return fail(ExitUsage, "login takes no arguments")
	}
	state, err := randomState()
	if err != nil {
		return fail(ExitFailure, "could not start sign-in")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(ExitFailure, "could not listen on 127.0.0.1")
	}
	port := ln.Addr().(*net.TCPAddr).Port
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	type result struct {
		code string
		err  error
	}
	done := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			done <- result{err: errors.New("state mismatch")}
			return
		}
		code := r.URL.Query().Get("code")
		fmt.Fprint(w, "Signed in. You can close this window.\n")
		done <- result{code: code}
	})
	srv := &http.Server{
		Handler:           mux,
		ErrorLog:          log.New(nopWrite{}, "", 0),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	start := a.client.Platform + "/auth/cli/start?redirect_uri=" + url.QueryEscape(redirect) + "&state=" + url.QueryEscape(state)
	if err := a.open(start); err != nil {
		fmt.Fprintf(a.io.Err, "Open this URL to sign in:\n%s\n", start)
	}

	var code string
	select {
	case <-a.ctx.Done():
		return fail(ExitFailure, "sign-in cancelled")
	case <-time.After(5 * time.Minute):
		return fail(ExitFailure, "timed out waiting for Google sign-in")
	case res := <-done:
		if res.err != nil {
			return fail(ExitFailure, "sign-in failed")
		}
		code = res.code
	}
	if code == "" {
		return fail(ExitFailure, "google sign-in did not return a code")
	}

	var issued struct {
		Token     string    `json:"token"`
		Email     string    `json:"email"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/auth/cli/exchange", map[string]string{
		"code": code, "state": state,
	}, &issued); err != nil {
		return err
	}
	if issued.Token == "" || issued.Email == "" {
		return fail(ExitFailure, "sign-in did not return an operator")
	}
	if a.store == nil {
		return fail(ExitFailure, "could not store the sign-in")
	}
	if err := a.store.Save(a.env, issued.Token); err != nil {
		if !errors.Is(err, errKeychainFallback) {
			return fail(ExitFailure, "could not store the sign-in")
		}
		where := a.configDir
		if where == "" {
			where = "the kdctl config directory"
		}
		fmt.Fprintf(a.io.Err, "keychain unavailable; stored the sign-in in %s\n", where)
	}
	when := issued.ExpiresAt.UTC().Format(time.RFC3339)
	return a.emit(map[string]string{"email": issued.Email, "expires_at": when}, fmt.Sprintf("signed in as %s until %s", issued.Email, when))
}

func (a *app) logout(args []string) error {
	fs := a.flags("logout")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if a.store != nil {
		if err := a.store.Delete(a.env); err != nil {
			return fail(ExitFailure, "could not forget the sign-in")
		}
	}
	return a.emit(map[string]string{"env": a.env}, "signed out of "+a.env)
}

func (a *app) whoami(args []string) error {
	fs := a.flags("whoami")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	var op struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/me", nil, &op); err != nil {
		return err
	}
	text := op.Email
	if op.Name != "" {
		text = op.Name + " <" + op.Email + ">"
	}
	return a.emit(op, text)
}

func randomState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func openBrowser(raw string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", raw).Run()
	}
	return errors.New("no browser launcher")
}

type nopWrite struct{}

func (nopWrite) Write(p []byte) (int, error) { return len(p), nil }
