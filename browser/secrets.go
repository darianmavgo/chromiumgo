package browser

import (
	"errors"
	"fmt"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/store"
)

// FillSavedCredential decrypts the matching origin secret from SQLite and populates
// the login form's username and password inputs on the active tab. If submit is true,
// it submits the form immediately. Never logs or returns the plaintext password.
func (s *Session) FillSavedCredential(username string, submit bool) (string, error) {
	if s == nil || s.store == nil {
		return "", errors.New("secrets store unavailable")
	}
	t := s.ActiveTab()
	if t == nil || t.Page == nil || t.Page.Doc == nil {
		return "", errors.New("no active page")
	}
	creds, err := s.store.GetSecretsForOrigin(s.ctx, t.Page.URL)
	if err != nil {
		return "", err
	}
	if len(creds) == 0 {
		return "", errors.New("no saved secret for current origin")
	}
	var chosen *store.SecretCredential
	wantUser := strings.TrimSpace(username)
	if wantUser == "" {
		chosen = &creds[0]
	} else {
		for i := range creds {
			if strings.EqualFold(creds[i].Username, wantUser) {
				chosen = &creds[i]
				break
			}
		}
	}
	if chosen == nil {
		return "", errors.New("no saved secret for requested username")
	}

	userInp, passInp, form := findLoginInputs(t.Page.Doc)
	if passInp == nil {
		return "", errors.New("no password input found on page")
	}
	if userInp != nil {
		s.setFormInputValue(t, userInp, chosen.Username)
	}
	s.setFormInputValue(t, passInp, chosen.Password)
	t.Focused = passInp
	s.refreshTabLayout(t)

	if submit && form != nil {
		s.submitNativeForm(t, form, nil)
	}
	return chosen.Username, nil
}

func (s *Session) setFormInputValue(t *Tab, inp *dom.Node, val string) {
	if inp == nil || t == nil || t.Page == nil {
		return
	}
	inp.SetAttr("value", val)
	t.Page.Changed()
	if t.Page.Runtime != nil && t.Page.JSDOM != nil {
		id := t.Page.JSDOM.ID(inp)
		// Eval directly on the VM (bypassing DevTools console logging) so secrets never appear in console history.
		_, _ = t.Page.Runtime.VM().Eval(fmt.Sprintf(`(function(){
			const el = __wrap(%d);
			if (!el) return;
			el.value = %q;
			el.dispatchEvent(new Event("input", { bubbles: true }));
			el.dispatchEvent(new Event("change", { bubbles: true }));
		})();`, id, val), 0)
	}
}

func findLoginInputs(doc *dom.Node) (userInp, passInp, form *dom.Node) {
	if doc == nil {
		return nil, nil, nil
	}
	var allInputs []*dom.Node
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.TypeElement && n.Tag == "input" {
			allInputs = append(allInputs, n)
		}
	})
	for _, n := range allInputs {
		if strings.EqualFold(strings.TrimSpace(n.Get("type")), "password") {
			passInp = n
			break
		}
	}
	if passInp == nil {
		return nil, nil, nil
	}
	form = closestForm(passInp)
	// Prefer a text/email/tel input inside the same <form> preceding passInp.
	var candidates []*dom.Node
	for _, n := range allInputs {
		if n == passInp {
			break
		}
		if form != nil && closestForm(n) != form {
			continue
		}
		tp := strings.ToLower(strings.TrimSpace(n.Get("type")))
		if tp == "" || tp == "text" || tp == "email" || tp == "tel" {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) > 0 {
		userInp = candidates[len(candidates)-1]
	}
	return userInp, passInp, form
}
