// Package model holds Jidoka's domain types. No I/O, no logic beyond
// small helpers; every layer speaks these types.
//
//	/jobs + Settings ──conf──► Set{Settings, Jobs, Invalid}
//	                      │
//	          plan ──► Run ──► runs (exec) ──► Run{State, Output}
//	                      │
//	          watch ──► JobState ──► alerts ──► Delivery
package model

import (
	"slices"
	"time"
)

// Kind tells a scripted job from an external watch (watch.toml).
type Kind string

const (
	KindJob   Kind = "job"
	KindWatch Kind = "watch"
)

// RunState is the outcome of one run (or ping).
type RunState string

const (
	RunRunning RunState = "running"
	RunOK      RunState = "ok"
	RunFail    RunState = "fail"
	RunTimeout RunState = "timeout"
	// RunAborted: container stop or crash; never reported as a failure (J23).
	RunAborted RunState = "aborted"
	// RunSkipped: the slot fell into a running run or waited too long (J5, B4).
	RunSkipped RunState = "skipped"
)

// Done reports whether the run has ended.
func (s RunState) Done() bool { return s != RunRunning }

// Broken reports whether the run counts as a disturbance.
func (s RunState) Broken() bool { return s == RunFail || s == RunTimeout }

// JobState is the state a run with this result gives its job, for the board
// and Andon; "" for aborted and skipped runs, which are no result (J23, J5).
func (s RunState) JobState() JobState {
	switch s {
	case RunRunning:
		return JobRunning
	case RunOK:
		return JobOK
	case RunFail:
		return JobFail
	case RunTimeout:
		return JobTimeout
	}

	return ""
}

// JobState is what the board shows for a job.
type JobState string

const (
	JobNever    JobState = "never"
	JobRunning  JobState = "running"
	JobOK       JobState = "ok"
	JobFail     JobState = "fail"
	JobTimeout  JobState = "timeout"
	JobMissed   JobState = "missed"
	JobPaused   JobState = "paused"
	JobDisabled JobState = "disabled"
	JobInvalid  JobState = "invalid"
)

// Bad reports whether the state is a fault: the job or its file failed.
// A missed job is not bad, it only did not report.
func (s JobState) Bad() bool {
	return s == JobFail || s == JobTimeout || s == JobInvalid
}

// Broken reports whether the state needs the owner: bad or missed.
func (s JobState) Broken() bool { return s.Bad() || s == JobMissed }

// Trigger says why a run started; it reaches the script as JIDOKA_TRIGGER.
type Trigger string

const (
	TrigSchedule Trigger = "schedule"
	TrigManual   Trigger = "manual"
	TrigCatchup  Trigger = "catchup"
	TrigRetry    Trigger = "retry"
	TrigDry      Trigger = "dry"
	TrigPing     Trigger = "ping"
)

// Event triggers a notification rule (M2).
type Event string

const (
	EvFail    Event = "fail"
	EvTimeout Event = "timeout"
	EvMissed  Event = "missed"
	EvRecover Event = "recover"
	EvSuccess Event = "success"
	EvInvalid Event = "invalid"
	EvReload  Event = "reload"
	EvChange  Event = "change"
	EvStart   Event = "start"
	EvSlow    Event = "slow"
	// EvTest: a test message from the UI (M11).
	EvTest Event = "test"
)

// Disturbing reports whether the event opens or continues a disturbance.
// Disturbances never go into a digest (M7).
func (e Event) Disturbing() bool {
	return e == EvFail || e == EvTimeout || e == EvMissed || e == EvInvalid
}

// Digestable reports whether the event may wait for a digest (M7): only
// good news. A change or reload goes out at once (Z6).
func (e Event) Digestable() bool {
	return e == EvSuccess || e == EvRecover
}

// Window is a daily time span in a zone, e.g. quiet hours 22:00-07:00.
// Start > End wraps past midnight.
type Window struct {
	Start, End time.Duration // since midnight
	Zone       *time.Location
}

// Rule is one [[notify]] entry (M3).
type Rule struct {
	On       []Event
	Channels []string      // "apprise", "apprise:handy", "mail"
	To       []string      // mail recipients, overrides the channel default
	After    int           // from the n-th slot in a row with disturbance; 0 and 1 mean at once
	Remind   time.Duration // 0 = never (also when not set)
	Urgent   bool          // breaks quiet hours
	Tail     int           // last lines of output; -1 = default (20)
	Digest   string        // "daily 08:00", "weekly Mon 08:00"; "" = at once
	Attach   bool          // attach_output: whole output as mail attachment
}

// Hears reports whether the rule listens to ev.
func (r Rule) Hears(ev Event) bool { return slices.Contains(r.On, ev) }

// Threshold is how many slots in a row it takes until the rule speaks of
// ev; after counts slots, so it only holds back fail and timeout.
func (r Rule) Threshold(ev Event) int {
	if ev != EvFail && ev != EvTimeout {
		return 1
	}

	return max(r.After, 1)
}

// Job is one folder under /jobs, scripted (job.toml) or watched (watch.toml).
type Job struct {
	ID          string // folder name, [a-z0-9-]+
	Kind        Kind
	Name        string
	Description string
	Link        string
	Tags        []string
	Dir         string // absolute folder
	File        string // job.toml or watch.toml, relative to /jobs
	Hash        string // content hash of the folder's files, to tell a change on reload

	Run      string
	Args     []string
	Schedule string // cron, 5 fields; for watches optional
	Zone     *time.Location
	Jitter   time.Duration
	Timeout  time.Duration
	Slow     time.Duration
	Retries  int
	RetryGap time.Duration
	Catchup  bool
	Lock     string
	Expect   time.Duration // W1; 0 = no watch
	Keep     time.Duration // J18; 0 = default
	Quiet    *Window
	Secrets  []string
	Env      map[string]string
	Enabled  bool

	Rules   []Rule // [[notify]]; nil = profile
	Profile string // notify_profile; "" = "standard"

	// Watch only (W2).
	Period time.Duration
	Grace  time.Duration
}

// Apprise is the Apprise API channel (M1).
type Apprise struct {
	URL  string            // e.g. http://apprise:8000/notify; the key is the secret APPRISE_KEY
	Tags map[string]string // sub channel → Apprise tag
}

// MailSecurity is how Jidoka secures the link to the SMTP server.
type MailSecurity string

const (
	// MailAuto is the zero value: port 465 means TLS, any other STARTTLS.
	MailAuto MailSecurity = ""
	// MailSTARTTLS connects in plain text and upgrades when offered.
	MailSTARTTLS MailSecurity = "starttls"
	// MailTLS is implicit TLS from the first byte (SMTPS, RFC 8314).
	MailTLS MailSecurity = "tls"
)

// Valid reports whether s is one of the three values.
func (s MailSecurity) Valid() bool {
	return s == MailAuto || s == MailSTARTTLS || s == MailTLS
}

// Mail is the SMTP channel (M1).
type Mail struct {
	SMTP     string // host:port
	Security MailSecurity
	User     string // password is the secret SMTP_PASSWORD
	From     string
	To       []string
}

// Settings are the global settings, kept in the database and edited on
// the settings page.
type Settings struct {
	Zone        *time.Location
	Quiet       *Window
	Heartbeat   time.Duration // B7; URL is the secret HEARTBEAT_URL
	MaxParallel int           // B4, default 2
	Keep        time.Duration // J12, default 180 days
	KeepRuns    int           // J12, default 500 per job
	Apprise     *Apprise
	Mail        *Mail
	Profiles    map[string][]Rule
	Locale      string // "de" or "en": language of alert messages
	AndonURL    string // I7: link in the header
	BaseURL     string // links in messages
}

// LoadError is a file Jidoka could not load (O9).
type LoadError struct {
	Job  string // "" for the settings
	File string // relative to /jobs
	Line int    // 0 = unknown
	// Field is the settings key the error is about, e.g. "channels.mail.smtp";
	// "" for anything else.
	Field string
	// Key and Params are the catalog text of the error, for the UI and
	// alerts in the reader's language; Msg is the same in English, for the
	// CLI and logs. Key is "" for an error made without the catalog.
	Key    string
	Params map[string]any
	Msg    string
}

// RepoFile is LoadError.File of a failed fetch of the jobs repo (J1).
const RepoFile = "JOBS_REPO"

// DirFile is LoadError.File when the jobs folder itself could not be read.
const DirFile = "."

// Set is the settings and everything loaded from /jobs at one moment.
type Set struct {
	Settings Settings
	// RepoErr: the jobs repo could not be fetched; the last checkout
	// is in use (J1). Nil without JOBS_REPO.
	RepoErr  *LoadError
	Jobs     map[string]*Job
	Invalid  []LoadError
	Commit   string // from /jobs/.git/HEAD
	LoadedAt time.Time
}

// FolderUnreadable reports that the jobs folder itself failed (an error
// without a job): the set then tells nothing about which jobs exist.
func (s Set) FolderUnreadable() bool {
	return slices.ContainsFunc(s.Invalid, func(e LoadError) bool { return e.Job == "" })
}

// Knows reports whether id is a job that is loaded or has a load error.
func (s Set) Knows(id string) bool {
	if id == "" {
		return false
	}
	if s.Jobs[id] != nil {
		return true
	}

	return slices.ContainsFunc(s.Invalid, func(e LoadError) bool { return e.Job == id })
}

// KnownIDs lists every id Knows, each once, in no order; never nil.
func (s Set) KnownIDs() []string {
	ids := make([]string, 0, len(s.Jobs)+len(s.Invalid))
	for id := range s.Jobs {
		ids = append(ids, id)
	}
	for _, e := range s.Invalid {
		if e.Job != "" && !slices.Contains(ids, e.Job) {
			ids = append(ids, e.Job)
		}
	}

	return ids
}

// Run is one execution of a job, or one ping of a watch.
type Run struct {
	ID      int64
	Job     string
	Trigger Trigger
	State   RunState
	Slot    time.Time // the scheduled time this run belongs to; retries share it (J13)
	Attempt int       // 1 = first try
	Started time.Time
	Ended   time.Time // zero while running
	Exit    *int
	Summary string // JIDOKA_SUMMARY
	Message string // JIDOKA_NOTIFY
	Output  string // redacted, capped (J6)
	Error   RunError
	Commit  string // jobs commit the run used
	Dry     bool
}

// RunError is Jidoka's own reason for a run that failed or did not happen,
// e.g. a missing secret; the zero value is none.
type RunError struct {
	Text string // English or as the system gave it; for logs, API and CLI
	// Key is the catalog text for the UI and messages (i18n.RunErrorText);
	// "" for an error of the system.
	Key   string
	Names string // the secrets it is about: "A, B"
}

// Duration is the run's length; for a running run up to now.
func (r Run) Duration(now time.Time) time.Duration {
	if r.Ended.IsZero() {
		return now.Sub(r.Started)
	}
	return r.Ended.Sub(r.Started)
}

// Flags are what the UI sets on a job; they survive restarts and reloads (J21).
type Flags struct {
	Job         string
	PausedAt    *time.Time
	PausedBy    string
	AckedAt     *time.Time // M10: no reminders until recovery
	MutedUntil  *time.Time
	MuteRecover bool // muted until the job recovers
}

// Delivery is one message sent (or tried) over one channel.
type Delivery struct {
	ID      int64
	Job     string
	RunID   *int64
	Event   Event
	Channel string
	At      time.Time
	OK      bool
	Error   string
	// Note is the catalog key of the state word that replaces the event
	// word, e.g. a recover of a repaired file while the job still fails.
	Note string
}
