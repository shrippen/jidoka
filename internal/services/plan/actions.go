package plan

import (
	"database/sql"

	"jidoka/internal/db"
	"jidoka/internal/model"
	"jidoka/internal/repos"
)

// What the owner does to the schedule (J9, J24). It runs under the
// planner's lock, so no tick sees a half-made change.

// Audit actions (O11).
const (
	actionPause  = "pause"
	actionResume = "resume"
	actionRun    = "run"
	actionDry    = "dry"
)

// RunNow starts the job by hand (J9). It refuses a busy job (J5); a full
// parallel limit queues it.
func (p *Planner) RunNow(id, actor string) error {
	return p.manual(id, actor, model.TrigManual, actionRun)
}

// DryRun starts the job with JIDOKA_TRIGGER=dry (J24).
func (p *Planner) DryRun(id, actor string) error {
	return p.manual(id, actor, model.TrigDry, actionDry)
}

func (p *Planner) manual(id, actor string, trig model.Trigger, action string) error {
	p.mu.Lock()
	defer p.unlock()

	e := p.entries[id]
	switch {
	case p.stopped:
		return ErrStopped
	case e == nil:
		return ErrUnknownJob
	case !e.job.Enabled:
		return ErrDisabled
	case p.busy(id):
		return ErrBusy
	}

	now := p.cfg.Now()
	if err := repos.AddAudit(p.cfg.DB, actor, action, id, now); err != nil {
		return err
	}

	p.push(item{job: id, ref: e.job, trig: trig, slot: now, attempt: 1, ready: now})
	p.pump(now)
	return nil
}

// Pause stops the job from firing; the flag survives restarts (J9).
// Waiting items of the job are dropped, a running run finishes.
func (p *Planner) Pause(id, actor string) error {
	p.mu.Lock()
	defer p.unlock()

	e := p.entries[id]
	if e == nil {
		return ErrUnknownJob
	}

	now := p.cfg.Now()
	err := db.WithTx(p.cfg.DB, func(tx *sql.Tx) error {
		if err := repos.SetPaused(tx, id, actor, now); err != nil {
			return err
		}
		return repos.AddAudit(tx, actor, actionPause, id, now)
	})
	if err != nil {
		return err
	}

	e.paused, e.idle = true, true
	p.dropJob(id)
	return nil
}

// Resume lets the job fire again. The paused time is not caught up: last
// slot moves to now.
func (p *Planner) Resume(id, actor string) error {
	p.mu.Lock()
	defer p.unlock()

	e := p.entries[id]
	if e == nil {
		return ErrUnknownJob
	}

	now := p.cfg.Now()
	err := db.WithTx(p.cfg.DB, func(tx *sql.Tx) error {
		if err := repos.ClearPaused(tx, id); err != nil {
			return err
		}
		if err := repos.SetLastSlot(tx, id, now); err != nil {
			return err
		}
		return repos.AddAudit(tx, actor, actionResume, id, now)
	})
	if err != nil {
		return err
	}

	e.paused, e.idle, e.boot = false, false, false
	e.last, e.next = now, e.sched.Next(now)
	return nil
}
