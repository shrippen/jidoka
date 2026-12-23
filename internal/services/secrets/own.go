package secrets

import "jidoka/internal/model"

// Names of the secrets Jidoka reads for itself (Z5).
const (
	AppriseKey   = "APPRISE_KEY"
	SMTPPassword = "SMTP_PASSWORD"
	HeartbeatURL = "HEARTBEAT_URL"
	AndonHookURL = "ANDON_HOOK_URL"
)

// Use tells which part of Jidoka itself uses a secret.
type Use string

const (
	UseNone      Use = ""
	UseApprise   Use = "apprise"
	UseMail      Use = "mail"
	UseHeartbeat Use = "heartbeat"
	UseAndon     Use = "andon"
)

// Own is a secret of Jidoka itself.
type Own struct {
	Name string
	Use  Use
	// Needed reports whether the settings call for it: then it counts as
	// missing while it is not set.
	Needed func(model.Settings) bool
	// OnSettings: the settings page asks for it.
	OnSettings bool
}

// OwnSecrets lists every secret of Jidoka itself, in the order of the
// settings page. ANDON_HOOK_URL is optional, so it is never missing.
func OwnSecrets() []Own {
	return []Own{
		{AppriseKey, UseApprise, func(s model.Settings) bool { return s.Apprise != nil }, true},
		{SMTPPassword, UseMail, func(s model.Settings) bool { return s.Mail != nil && s.Mail.User != "" }, true},
		{HeartbeatURL, UseHeartbeat, func(s model.Settings) bool { return s.Heartbeat > 0 }, true},
		{AndonHookURL, UseAndon, func(model.Settings) bool { return false }, false},
	}
}
