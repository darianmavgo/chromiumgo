package browser

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
)

func TestFillSavedCredentialAndSubmit(t *testing.T) {
	var gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/session" && r.Method == http.MethodPost {
			_ = r.ParseForm()
			gotUser = r.FormValue("login")
			gotPass = r.FormValue("password")
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Signed In</title></head><body>Welcome</body></html>`))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Sign in</title></head><body>
			<form action="/session" method="post">
				<input id="login_field" name="login" type="text">
				<input id="password" name="password" type="password">
				<input type="submit" value="Sign in">
			</form>
		</body></html>`))
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "vault.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetSecretsMasterKey(bytes.Repeat([]byte{0x7a}, 32)); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveSecret(context.Background(), srv.URL, "octocat", "gh-test-secret-pw"); err != nil {
		t.Fatal(err)
	}

	s := NewSession(context.Background(), fetch.New(), st, 800, 600, 1)
	s.Go = func(fn func()) { fn() }
	s.NewTab(srv.URL+"/login", true)
	res := <-s.Loads()
	s.Finish(res)

	user, err := s.FillSavedCredential("", true)
	if err != nil {
		t.Fatalf("FillSavedCredential: %v", err)
	}
	if user != "octocat" {
		t.Fatalf("user = %q, want octocat", user)
	}
	res2 := <-s.Loads()
	s.Finish(res2)

	if gotUser != "octocat" || gotPass != "gh-test-secret-pw" {
		t.Fatalf("server got (%q, %q), want (octocat, gh-test-secret-pw)", gotUser, gotPass)
	}
	if s.ActiveTab().Page.Title != "Signed In" {
		t.Fatalf("expected post-login title 'Signed In', got %q", s.ActiveTab().Page.Title)
	}
}
