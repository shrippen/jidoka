package conf

import (
	"time"

	"jidoka/internal/i18n"
	"jidoka/internal/model"
)

// tailDefault is Rule.Tail when tail is not set (-1 = default, M8).
const tailDefault = -1

// DefaultTail is how many output lines a message has for that default.
const DefaultTail = 20

// RulesOf gives the notification rules in force for job and the profile
// they come from, "" for the job's own. Own rules replace the profile,
// never merge (M3, M4); an empty non-nil list means none. A nil job (global
// or removed) has the standard profile.
func RulesOf(s model.Settings, job *model.Job) ([]model.Rule, string) {
	if job != nil && job.Rules != nil {
		return job.Rules, ""
	}

	name := StandardProfile
	if job != nil && job.Profile != "" {
		name = job.Profile
	}

	return s.Profiles[name], name
}

// rawRule is one [[notify]] or [[profiles.<name>]] table.
type rawRule struct {
	On           []string `toml:"on,omitempty" yaml:"on,omitempty"`
	Channels     []string `toml:"channels,omitempty" yaml:"channels,omitempty"`
	To           []string `toml:"to,omitempty" yaml:"to,omitempty"`
	After        int      `toml:"after,omitempty" yaml:"after,omitempty"`
	Remind       string   `toml:"remind,omitempty" yaml:"remind,omitempty"`
	Urgent       bool     `toml:"urgent,omitempty" yaml:"urgent,omitempty"`
	Tail         *int     `toml:"tail,omitempty" yaml:"tail,omitempty"`
	Digest       string   `toml:"digest,omitempty" yaml:"digest,omitempty"`
	AttachOutput bool     `toml:"attach_output,omitempty" yaml:"attach_output,omitempty"`
}

// buildRules validates the tables of one section (e.g. "notify").
func buildRules(is *issues, sect string, raws []rawRule, tags map[string]string, check Check) []model.Rule {
	var out []model.Rule

	for i, r := range raws {
		out = append(out, buildRule(is, sect, i, r, tags, check))
	}

	return out
}

func buildRule(is *issues, sect string, i int, r rawRule, tags map[string]string, check Check) model.Rule {
	rule := model.Rule{
		Channels: r.Channels,
		To:       r.To,
		After:    r.After,
		Urgent:   r.Urgent,
		Tail:     tailDefault,
		Digest:   r.Digest,
		Attach:   r.AttachOutput,
	}

	if len(r.On) == 0 {
		is.at(sect, i, "on", i18n.M("conf.on_required"))
	}
	allDigestable := true
	for _, name := range r.On {
		ev := model.Event(name)
		if !knownEvents[ev] {
			is.at(sect, i, "on", i18n.M("conf.event_unknown", "name", name))
			continue
		}
		rule.On = append(rule.On, ev)
		allDigestable = allDigestable && ev.Digestable()
	}

	if len(r.Channels) == 0 {
		is.at(sect, i, "channels", i18n.M("conf.channels_required"))
	}
	for _, ch := range r.Channels {
		if err := checkChannel(ch, tags, check); err != nil {
			is.atErr(sect, i, "channels", err)
		}
	}

	if r.After < 0 {
		is.at(sect, i, "after", i18n.M("conf.after_negative"))
	}

	if r.Tail != nil {
		rule.Tail = *r.Tail
		if rule.Tail < 0 {
			is.at(sect, i, "tail", i18n.M("conf.tail_negative"))
		}
	}

	rule.Remind = ruleRemind(is, sect, i, r.Remind)

	if r.Digest == "" {
		return rule
	}
	if err := checkDigest(r.Digest); err != nil {
		is.atErr(sect, i, "digest", err)
	}
	// Only success and recover wait in a digest (M7).
	if !allDigestable {
		is.at(sect, i, "digest", i18n.M("conf.digest_events"))
	}

	return rule
}

func ruleRemind(is *issues, sect string, i int, text string) time.Duration {
	// Not set and "never" both mean no reminder.
	if text == "" || text == remindNever {
		return 0
	}

	d, err := parseDur(text)
	if err != nil {
		is.atErr(sect, i, "remind", err)
		return 0
	}
	if d == 0 {
		is.at(sect, i, "remind", i18n.M("conf.remind_positive"))
	}

	return d
}
