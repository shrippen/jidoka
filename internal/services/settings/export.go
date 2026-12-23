package settings

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"jidoka/internal/conf"
	"jidoka/internal/i18n"
	"jidoka/internal/model"
	"jidoka/internal/redact"
	"jidoka/internal/services/secrets"
)

// Errors of an export.
var (
	// ErrBroken: the stored document does not load; the defaults in its
	// place would pass for a backup.
	ErrBroken = errors.New("the stored settings cannot be read")
	// ErrHoldsSecret: the text of a stored secret is somewhere no value can
	// be left out, e.g. in a profile.
	ErrHoldsSecret = errors.New("the settings contain the text of a stored secret")
)

// appriseNotify is where Apprise's address ends; what follows is its key.
const appriseNotify = "/notify/"

// exportFile is the exported YAML document:
//
//	settings:  the settings and the profiles
//	left_out:  fields whose value holds access data
//	secrets:   Jidoka's own secrets that were set, names only
type exportFile struct {
	Settings conf.Draft `yaml:"settings"`
	LeftOut  []string   `yaml:"left_out,omitempty"`
	Secrets  []string   `yaml:"secrets,omitempty"`
}

// openField is a field of the settings that takes any text, so access data
// can end up in it.
type openField struct {
	name string
	// texts is what the field holds, nil when it is empty.
	texts func(conf.Draft) []string
	// login finds access data by the form of a text.
	login func(string) bool
	// take copies the field from one document to another; from an empty
	// document it clears it.
	take func(to *conf.Draft, from conf.Draft)
}

// openFields lists them. All others (zone, durations, rules) are checked
// values or names.
func openFields() []openField {
	return []openField{
		{"andon_url", func(d conf.Draft) []string { return []string{d.AndonURL} }, urlLogin,
			func(to *conf.Draft, from conf.Draft) { to.AndonURL = from.AndonURL }},
		{"base_url", func(d conf.Draft) []string { return []string{d.BaseURL} }, urlLogin,
			func(to *conf.Draft, from conf.Draft) { to.BaseURL = from.BaseURL }},
		{"channels.apprise.url", func(d conf.Draft) []string { return []string{appriseIn(d).URL} }, appriseLogin,
			func(to *conf.Draft, from conf.Draft) {
				a := appriseIn(*to)
				a.URL = appriseIn(from).URL
				to.Channels.Apprise = &a
			}},
		{fieldTags, tagTexts, noLogin,
			func(to *conf.Draft, from conf.Draft) {
				a := appriseIn(*to)
				a.Tags = appriseIn(from).Tags
				to.Channels.Apprise = &a
			}},
		mailField("smtp", hostLogin, func(m *conf.DraftMail) *string { return &m.SMTP }),
		mailField("user", noLogin, func(m *conf.DraftMail) *string { return &m.User }),
		mailField("from", noLogin, func(m *conf.DraftMail) *string { return &m.From }),
		{"channels.mail.to", func(d conf.Draft) []string { return mailIn(d).To }, noLogin,
			func(to *conf.Draft, from conf.Draft) {
				m := mailIn(*to)
				m.To = mailIn(from).To
				to.Channels.Mail = &m
			}},
	}
}

// mailField is a text of the mail channel.
func mailField(key string, login func(string) bool, at func(*conf.DraftMail) *string) openField {
	return openField{
		name: "channels.mail." + key,
		texts: func(d conf.Draft) []string {
			m := mailIn(d)
			return []string{*at(&m)}
		},
		login: login,
		take: func(to *conf.Draft, from conf.Draft) {
			dst, src := mailIn(*to), mailIn(from)
			*at(&dst) = *at(&src)
			to.Channels.Mail = &dst
		},
	}
}

// appriseIn is a copy of the channel; empty without one.
func appriseIn(d conf.Draft) conf.DraftApprise {
	if d.Channels.Apprise == nil {
		return conf.DraftApprise{}
	}
	return *d.Channels.Apprise
}

// mailIn is a copy of the channel; empty without one.
func mailIn(d conf.Draft) conf.DraftMail {
	if d.Channels.Mail == nil {
		return conf.DraftMail{}
	}
	return *d.Channels.Mail
}

func tagTexts(d conf.Draft) []string {
	var out []string
	for name, tag := range appriseIn(d).Tags {
		out = append(out, name, tag)
	}
	return out
}

func noLogin(string) bool { return false }

// urlLogin finds "https://user:pw@host", "?token=…" and "#…".
func urlLogin(text string) bool {
	u, err := url.Parse(text)
	return err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != ""
}

// appriseLogin also finds a key in the address, which belongs in
// APPRISE_KEY: "http://apprise:8000/notify/<key>".
func appriseLogin(text string) bool {
	if urlLogin(text) {
		return true
	}

	_, key, _ := strings.Cut(text, appriseNotify)
	return strings.Trim(key, "/") != ""
}

// hostLogin finds "user:pw@host:587".
func hostLogin(text string) bool {
	return strings.Contains(text, "@")
}

// Export is the settings and profiles as YAML, without any secret: a
// field that holds access data is left out and named, Jidoka's own secrets
// come as names. A secret shorter than redact.MinLen is not recognised.
func (s *Service) Export() ([]byte, error) {
	d, broken, err := s.stored()
	if err != nil {
		return nil, err
	}
	if broken != nil {
		return nil, ErrBroken
	}

	// Every value must be readable: an unknown one could not be found.
	values, err := s.cfg.Secrets.Values()
	if err != nil {
		return nil, err
	}
	mask := redact.New(values)

	file := exportFile{Settings: d}
	for _, f := range openFields() {
		if holdsLogin(f, d, mask) {
			f.take(&file.Settings, conf.Draft{})
			file.LeftOut = append(file.LeftOut, f.name)
		}
	}

	set, err := s.secretSet()
	if err != nil {
		return nil, err
	}
	for _, o := range secrets.OwnSecrets() {
		if set[o.Name] {
			file.Secrets = append(file.Secrets, o.Name)
		}
	}

	return encodeExport(file, mask)
}

// holdsLogin reports whether a field of d holds access data.
func holdsLogin(f openField, d conf.Draft, mask *redact.Masker) bool {
	for _, text := range f.texts(d) {
		if text != "" && (f.login(text) || mask.Holds(text)) {
			return true
		}
	}
	return false
}

// encodeExport writes the document, or nothing when the text of a secret is
// still in one of its names or values.
func encodeExport(file exportFile, mask *redact.Masker) ([]byte, error) {
	var tree yaml.Node
	if err := tree.Encode(file.Settings); err != nil {
		return nil, err
	}
	if treeHolds(&tree, mask) {
		return nil, ErrHoldsSecret
	}

	return yaml.Marshal(file)
}

// treeHolds looks at the texts before YAML quotes them: `a"b` is written
// as "a\"b".
func treeHolds(n *yaml.Node, mask *redact.Masker) bool {
	if mask.Holds(n.Value) {
		return true
	}
	for _, c := range n.Content {
		if treeHolds(c, mask) {
			return true
		}
	}
	return false
}

// Imported is the result of an import.
type Imported struct {
	// Errors by field; with any nothing was stored.
	Errors Errors
	// Unset are Jidoka's own secrets the settings need, or that were set
	// where the file comes from, and that have no value here.
	Unset []string
}

// Import errors about the file itself.
const (
	auditImport  = "import"
	fieldFile    = "file"
	keyLeftOut   = "settings.left_out"
	keyFileKey   = "settings.file_key"
	keyFileValue = "settings.file_value"
	keyFileYAML  = "settings.file_yaml"
)

// yamlErr splits yaml's "line 3: field foo not found in type conf.Draft".
var yamlErr = regexp.MustCompile(`line (\d+): (?:field (\S+) not found)?`)

// fileErr names the line of an error, never the value there: it could be
// access data.
func fileErr(err error) model.LoadError {
	m := yamlErr.FindStringSubmatch(err.Error())

	switch {
	case m == nil:
		return fieldErr(fieldFile, keyFileYAML)
	case m[2] != "":
		return fieldErrM(fieldFile, i18n.M(keyFileKey, "line", m[1], "key", m[2]))
	}
	return fieldErrM(fieldFile, i18n.M(keyFileValue, "line", m[1]))
}

// Import replaces the settings and profiles by those of an exported file.
// The checks are those of the two forms, so nothing gets in that a form
// would refuse. Secrets stay as they are.
//
//	file ─► left out values from here ─► both forms' checks ─► stored, jobs checked again
func (s *Service) Import(src []byte, actor string) (Imported, error) {
	file, lerr := decodeExport(src)
	if lerr != nil {
		return Imported{Errors: Errors{lerr.Field: *lerr}}, nil
	}

	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	here, _, err := s.stored()
	if err != nil {
		return Imported{}, err
	}

	errs := Errors{}
	fillLeftOut(errs, &file, here)
	d := s.checked(errs, file.Settings, here)
	if len(errs) > 0 {
		return Imported{Errors: errs}, nil
	}

	if err := s.put(d, actor, auditImport); err != nil {
		return Imported{}, err
	}
	if _, err := s.cfg.Jobs.Revalidate(); err != nil {
		return Imported{}, err
	}

	unset, err := s.unset(d, file.Secrets)
	return Imported{Unset: unset}, err
}

// decodeExport reads the file strictly: an unknown key is an error, so a
// typo or a secret put into the file is not dropped in silence.
func decodeExport(src []byte) (exportFile, *model.LoadError) {
	var file exportFile
	dec := yaml.NewDecoder(bytes.NewReader(src))
	dec.KnownFields(true)

	if err := dec.Decode(&file); err != nil {
		le := fileErr(err)
		return exportFile{}, &le
	}

	// A second document would be dropped in silence.
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		le := fieldErr(fieldFile, keyFileYAML)
		return exportFile{}, &le
	}

	return file, nil
}

// fillLeftOut takes each left out value from the settings here, unless
// someone wrote it into the file. One that is in neither is an error.
func fillLeftOut(errs Errors, file *exportFile, here conf.Draft) {
	for _, f := range openFields() {
		if !slices.Contains(file.LeftOut, f.name) || filled(f, file.Settings) {
			continue
		}
		if !filled(f, here) {
			errs[f.name] = fieldErr(f.name, keyLeftOut)
			continue
		}
		f.take(&file.Settings, here)
	}
}

func filled(f openField, d conf.Draft) bool {
	return strings.Join(f.texts(d), "") != ""
}

// checked sends d through the checks of both forms and returns what they
// would store. The first error of a field stays.
func (s *Service) checked(errs Errors, d, here conf.Draft) conf.Draft {
	profiles := profileForms(d.Profiles)
	d.Profiles = profilesOf(errs, profiles)
	s.refuseUsed(errs, removedNames(here.Profiles, profiles))

	// BASE_URL in the environment keeps the stored address, as in the form.
	out, formErrs := s.draftOf(conf.Draft{Profiles: d.Profiles, BaseURL: here.BaseURL}, formOf(d))
	_, list := conf.CheckDraft(out)
	for _, le := range formErrs {
		list = append(list, le)
	}
	for _, le := range list {
		if _, dup := errs[le.Field]; !dup {
			errs[le.Field] = le
		}
	}

	return out
}

// unset lists Jidoka's own secrets without a value that d needs or that
// were set where the file comes from.
func (s *Service) unset(d conf.Draft, there []string) ([]string, error) {
	set, err := s.secretSet()
	if err != nil {
		return nil, err
	}

	var out []string
	st, _ := conf.CheckDraft(d)
	for _, o := range secrets.OwnSecrets() {
		if !set[o.Name] && (o.Needed(st) || slices.Contains(there, o.Name)) {
			out = append(out, o.Name)
		}
	}
	return out, nil
}

// List is the errors in the order of their fields.
func (e Errors) List() []model.LoadError {
	out := make([]model.LoadError, 0, len(e))
	for _, le := range e {
		out = append(out, le)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Field < out[b].Field })

	return out
}
