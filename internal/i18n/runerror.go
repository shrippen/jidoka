package i18n

import "jidoka/internal/model"

// Reasons Jidoka itself gives for a run that failed or did not happen.
const (
	RunErrSecret  = "run_error.secret"  // a named secret is not set (J7)
	RunErrNoKey   = "run_error.no_key"  // MASTER_KEY is not set (Z7)
	RunErrSealed  = "run_error.sealed"  // MASTER_KEY does not open a secret (Z7)
	RunErrRunning = "run_error.running" // the slot fell into a running run (J5)
	RunErrQueue   = "run_error.queue"   // waited longer than the next slot is away (B4)
)

// paramNames is the param of RunErrSecret.
const paramNames = "names"

// RunError is the run error of catalog key key; names lists the secrets it
// is about. The text is English, for logs, API and CLI.
func RunError(key, names string) model.RunError {
	e := model.RunError{Key: key, Names: names}
	e.Text = RunErrorText(e, LocaleEN)
	return e
}

// RunErrorText is e in locale; an error without a key keeps its text.
func RunErrorText(e model.RunError, locale Locale) string {
	if e.Key == "" {
		return e.Text
	}
	return T(e.Key, locale, map[string]any{paramNames: e.Names})
}
