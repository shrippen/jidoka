package alerts

import (
	"errors"
	"slices"
	"strings"

	"jidoka/internal/model"
)

// Reload says which jobs a reload changed (ids); empty at start.
type Reload struct {
	Added, Changed, Removed []string
}

// Reloaded takes the set of a start or reload:
//
//	files that did not load ──► "invalid"
//	removed jobs            ──► their trouble closes silently
//	files that work again   ──► recover
//	changed jobs            ──► one reload message per rule (M2)
//
// Call it also with nothing changed: a repaired jobs repo or a changed
// profile changes no job but ends a disturbance.
func (e *Engine) Reloaded(r Reload, set model.Set) error {
	// The store keeps one disturbance per job, so repeats stay silent.
	var errs []error
	if set.RepoErr != nil {
		errs = append(errs, e.Invalid(*set.RepoErr))
	}
	for _, le := range set.Invalid {
		errs = append(errs, e.Invalid(le))
	}
	errs = append(errs, e.apply(set, r, fixed(set), known(set)))

	return errors.Join(errs...)
}

// fixed lists the ids whose load error is gone: every loaded job, the
// folder and the repo if they work. apply closes only what is open.
func fixed(set model.Set) []string {
	ids := make([]string, 0, len(set.Jobs)+1)
	for id := range set.Jobs {
		ids = append(ids, id)
	}
	if !set.FolderUnreadable() {
		ids = append(ids, KeyGlobal)
	}
	if set.RepoErr == nil {
		ids = append(ids, KeyRepo)
	}

	return ids
}

// known lists the job ids trouble may stay open for; trouble of any other
// id belongs to a removed job. nil when the folder could not be read: it
// then tells nothing about which jobs exist.
func known(set model.Set) []string {
	if set.FolderUnreadable() {
		return nil
	}

	return set.KnownIDs()
}

// apply ends the trouble that is over and reports the changed jobs. The
// "invalid" disturbance (file trouble) of a fixed id ends with a recover
// message; KeyGlobal and KeyRepo are never closed as gone.
func (e *Engine) apply(set model.Set, r Reload, fixed, known []string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.closeGone(known); err != nil {
		return err
	}

	for _, id := range fixed {
		sub := subjectOf(set, id, id)
		if id != KeyGlobal && id != KeyRepo {
			sub.key = FileKey(id)
		}
		if err := e.recoverOf(set, sub, e.cfg.Now(), nil); err != nil {
			return err
		}
	}

	if len(r.Added)+len(r.Changed)+len(r.Removed) == 0 {
		return nil
	}

	sub := subject{name: globalName}
	it := e.baseItem(set, sub, model.EvReload, e.cfg.Now())
	it.Detail = reloadDetail(r)

	return e.fire(set, sub, it, nil)
}

// closeGone ends, without a message, the trouble of every job id not in
// known: the job was removed. nil known does nothing.
func (e *Engine) closeGone(known []string) error {
	if known == nil {
		return nil
	}

	ds, err := e.cfg.Store.Disturbances()
	if err != nil {
		return err
	}

	for _, d := range ds {
		if d.Job == KeyGlobal || d.Job == KeyRepo || slices.Contains(known, jobOfKey(d.Job)) {
			continue
		}
		if err := e.cfg.Store.CloseDisturbance(d.Job); err != nil {
			return err
		}
		// Ack and mute-until-recovery go with the job; a mute for a
		// period and the pause stay (ResetFlags leaves them).
		if err := e.endFlags(jobOfKey(d.Job)); err != nil {
			return err
		}
	}
	return nil
}

func reloadDetail(r Reload) string {
	var parts []string
	for _, g := range []struct {
		sign string
		ids  []string
	}{{"+", r.Added}, {"~", r.Changed}, {"-", r.Removed}} {
		for _, id := range g.ids {
			parts = append(parts, g.sign+id)
		}
	}
	return strings.Join(parts, " ")
}
