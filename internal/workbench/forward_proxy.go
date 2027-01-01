package workbench

import (
	"crypto/rand"
	"fmt"
	"strings"

	"pshell/internal/portforward"
)

func (s *State) proxyTargets(raw string) ([]string, string) {
	if strings.TrimSpace(raw) == "" {
		return nil, ""
	}
	entries := strings.Split(raw, ",")
	for i := range entries {
		entries[i] = strings.TrimSpace(entries[i])
	}
	if index := portforward.InvalidTargetEntry(entries); index != 0 {
		return nil, fmt.Sprintf(s.messages.ErrForwardTargetFmt, index)
	}
	return entries, ""
}

func proxySecretName(id string) string { return "forward-proxy:" + id }

func (s *State) proxyCredentials(id string) (string, string, bool) {
	if id == "" || s.secrets.vault == nil {
		return "", "", false
	}
	value, found, err := s.secrets.vault.Get(proxySecretName(id))
	user, password, ok := strings.Cut(value, ":")
	if err != nil || !found || !ok || user == "" || password == "" {
		return "", "", false
	}
	return user, password, true
}

func (s *State) forwardProxyConfig(f forwardRecord) (portforward.Config, string) {
	var config portforward.Config
	if !modeUsesClientDestination(f.Mode) {
		return config, ""
	}
	entries, msg := s.proxyTargets(f.TargetAllowlist)
	if msg != "" {
		return config, msg
	}
	config.TargetAllowlist = entries
	if f.RequireAuth {
		var ok bool
		config.ProxyUsername, config.ProxyPassword, ok = s.proxyCredentials(f.ProxySecretID)
		if !ok {
			return config, s.messages.ErrForwardCredentials
		}
	}
	return config, ""
}

func (s *State) loadProxyCredentials() {
	e := &s.forwardEditor
	if e.secretID == "" {
		f, ok := s.forwardByID(e.forwardID)
		if !e.editing || !ok || !f.RequireAuth {
			s.regenerateProxyCredentials()
			return
		}
	}
	var ok bool
	e.username, e.password, ok = s.proxyCredentials(e.secretID)
	if !ok {
		s.forwardDialogError = s.messages.ErrForwardCredentials
	}
}

func (s *State) storeProxyCredentials(id, user, password string) bool {
	if s.secrets.vault == nil || user == "" || password == "" || s.secrets.vault.Set(proxySecretName(id), user+":"+password) != nil {
		s.forwardDialogError = s.messages.ErrForwardCredentials
		return false
	}
	s.refreshVaultKeyFile()
	return true
}

func (s *State) deleteProxySecret(id string) bool {
	return id == "" || s.secrets.vault != nil && s.secrets.vault.Delete(proxySecretName(id)) == nil
}

// Draft credentials stay in the dialog until submission. Existing credentials
// rotate immediately, even if the user cancels the other edits.
func (s *State) regenerateProxyCredentials() {
	e := &s.forwardEditor
	user, password := rand.Text()[:12], rand.Text()
	if e.secretID != "" {
		f, ok := s.forwardByIDPointer(e.forwardID)
		if !ok || f.ProxySecretID != e.secretID {
			s.forwardDialogError = s.messages.ErrForwardEditMissing
			return
		}
		if !s.storeProxyCredentials(e.secretID, user, password) {
			return
		}
		tunnelID := f.sessionID
		f.stop()
		f.refresh(s.messages, s.forwardHostAvailable(*f))
		s.releaseForwardTunnel(tunnelID)
		s.syncLinkWatch()
	}
	e.username, e.password = user, password
	s.forwardDialogError = ""
}

func (s *State) saveProxyCredentials(previous *forwardRecord) bool {
	e := &s.forwardEditor
	if previous != nil && previous.ProxySecretID != e.secretID {
		s.forwardDialogError = s.messages.ErrForwardEditMissing
		return false
	}
	if !e.usesClientDestination() || !e.requireAuth {
		if !s.deleteProxySecret(e.secretID) {
			s.forwardDialogError = s.messages.ErrForwardCredentials
			return false
		}
		return true
	}
	if e.secretID != "" {
		if _, _, ok := s.proxyCredentials(e.secretID); !ok {
			s.forwardDialogError = s.messages.ErrForwardCredentials
			return false
		}
		return true
	}
	id := rand.Text()
	if !s.storeProxyCredentials(id, e.username, e.password) {
		return false
	}
	e.secretID = id
	return true
}
