package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"jidoka/internal/crypto"
	"jidoka/internal/db"
	"jidoka/internal/drivers/git"
	"jidoka/internal/model"
	"jidoka/internal/services/alerts"
	"jidoka/internal/services/andon"
	"jidoka/internal/services/beat"
	"jidoka/internal/services/jobs"
	"jidoka/internal/services/ops"
	"jidoka/internal/services/plan"
	"jidoka/internal/services/runs"
	"jidoka/internal/services/secrets"
	"jidoka/internal/services/settings"
	"jidoka/internal/services/status"
	"jidoka/internal/services/watch"
)

// Environment of the server (B2). Everything else is on the settings page
// or a secret.
const (
	envData    = "DATA_DIR"
	envJobs    = "JOBS_DIR"
	envRepo    = "JOBS_REPO"
	envBranch  = "JOBS_BRANCH"
	envRepoTok = "JOBS_REPO_TOKEN"
	envBaseURL = "BASE_URL"
	envKey     = "MASTER_KEY"
	envShim    = "JIDOKA_SHIM"
	envUIDBase = "JIDOKA_UID_BASE"
	envCacheLm = "JIDOKA_CACHE_LIMIT"
	envListen  = "LISTEN"
	defData    = "/data"
	defJobs    = "/jobs"
	defListen  = ":8080"
	dbFile     = "jidoka.db"
	// checkoutDir is the jobs checkout inside DATA_DIR (J1).
	checkoutDir = "jobs"
	tickEvery   = time.Second
	pruneEvery  = time.Hour // runs (J12) and uv caches (J11)
	stopWait    = 30 * time.Second
)

// app holds the wired services of one server process.
//
//	jobs ──Apply──► plan ──Execute──► runs ──OnStart──► alerts.Started
//	  │               └──OnFinal──────────────────────► alerts.RunDone
//	  └──Apply──► watch ──OnMissed / OnPing──────────► alerts
type app struct {
	db      *sql.DB
	secrets *secrets.Service
	jobs    *jobs.Service
	conf    *settings.Service
	runs    *runs.Service
	plan    *plan.Planner
	watch   *watch.Watch
	alerts  *alerts.Engine
	beat    *beat.Sender
	andon   *andon.Notifier
	ops     *ops.Service
	status  *status.Service
	listen  string
}

// serve runs Jidoka until SIGTERM or SIGINT (J23).
func serve() int {
	a, err := build()
	if err != nil {
		slog.Error("start failed", "err", err)
		return exitInvalid
	}
	defer a.db.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	if err := a.start(); err != nil {
		slog.Error("start failed", "err", err)
		return exitInvalid
	}

	go a.plan.Start(ctx)
	go a.loop(ctx)
	webErr := a.startWeb(ctx)

	select {
	case <-ctx.Done():
	case err := <-webErr:
		slog.Error("web server ended", "err", err)
	}

	a.shutdown()
	return exitOK
}

// build opens the database and creates the services. Without MASTER_KEY
// Jidoka still starts; jobs with secrets fail with a clear message (Z7).
func build() (*app, error) {
	dataDir := envOr(envData, defData)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if err := initKey(dataDir); err != nil {
		return nil, err
	}

	d, err := db.Open(filepath.Join(dataDir, dbFile))
	if err != nil {
		return nil, err
	}

	uidBase, err := jobUIDBase()
	if err != nil {
		d.Close()
		return nil, err
	}

	cacheLimit, err := cacheLimitBytes()
	if err != nil {
		d.Close()
		return nil, err
	}

	a := &app{db: d, listen: envOr(envListen, defListen)}
	a.secrets = secrets.New(d)
	a.jobs = newJobs(d, dataDir)
	a.conf = settings.New(settings.Config{
		DB: d, Jobs: a.jobs, Secrets: a.secrets, BaseURLEnv: os.Getenv(envBaseURL),
	})
	a.runs = runs.New(d, a.secrets, runs.Config{
		DataDir: dataDir, Shim: os.Getenv(envShim), UIDBase: uidBase, CacheLimit: cacheLimit,
	})
	a.watch = watch.New(watch.Config{DB: d, Mask: a.secrets.Mask})
	a.alerts = alerts.New(alerts.Config{
		Store:   alerts.NewDBStore(d),
		Set:     a.jobs.Current,
		Secrets: a.secretMap,
		Mask:    a.secrets.Mask,
	})
	a.plan = plan.New(plan.Config{DB: d, Exec: a.runs, OnFinal: a.final})
	a.beat = beat.New(func() string { return a.secrets.Value(secrets.HeartbeatURL) })
	a.andon = andon.New(func() string { return a.secrets.Value(secrets.AndonHookURL) })
	a.ops = ops.New(ops.Deps{DB: d, Jobs: a.jobs, Runs: a.runs, Watch: a.watch, Plan: a.plan})
	a.status = status.New(status.Deps{
		DB: d, Jobs: a.jobs, Plan: a.plan, Runs: a.runs, Watch: a.watch, Alerts: a.alerts,
		Secrets: a.secrets, Version: version,
	})
	a.wire()

	return a, nil
}

// initKey derives the key from MASTER_KEY and the salt next to the
// database; the first start writes the salt (Z7).
func initKey(dataDir string) error {
	secret := os.Getenv(envKey)
	if secret == "" {
		slog.Warn("MASTER_KEY not set: jobs with secrets will fail")
		return nil
	}

	// The salt lives next to the database (db.ReadSalt adds ".salt");
	// none yet means first start.
	path := filepath.Join(dataDir, dbFile)
	salt, err := db.ReadSalt(path)
	if err != nil {
		return fmt.Errorf("salt: %w", err)
	}
	if salt == nil {
		salt = crypto.NewSalt()
		if err := db.WriteSalt(path, salt); err != nil {
			return fmt.Errorf("salt: %w", err)
		}
	}

	crypto.Init(crypto.Derive(secret, salt))
	return nil
}

// jobUIDBase is where the jobs' own uids start (Z3); 0 keeps the server's
// user (development only).
func jobUIDBase() (uint32, error) {
	text := os.Getenv(envUIDBase)
	if text == "" {
		return 0, nil
	}

	n, err := strconv.ParseUint(text, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", envUIDBase, err)
	}
	return uint32(n), nil
}

// cacheLimitBytes is the cap of all uv caches (J11); unset = the default
// (2 GiB, returned as 0).
func cacheLimitBytes() (int64, error) {
	text := os.Getenv(envCacheLm)
	if text == "" {
		return 0, nil
	}

	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s: not a byte count: %q", envCacheLm, text)
	}
	return n, nil
}

// newJobs is the jobs service: with JOBS_REPO it fetches the private repo
// into DATA_DIR/jobs (J1), else it reads JOBS_DIR (development). BASE_URL
// overrides settings.base_url.
func newJobs(d *sql.DB, dataDir string) *jobs.Service {
	repo := os.Getenv(envRepo)
	if repo == "" {
		j := jobs.New(d, envOr(envJobs, defJobs))
		j.SetBaseURL(os.Getenv(envBaseURL))
		return j
	}

	dir := filepath.Join(dataDir, checkoutDir)
	j := jobs.New(d, dir)
	j.UseRepo(git.New(git.Config{
		URL: repo, Branch: os.Getenv(envBranch), Token: os.Getenv(envRepoTok), Dir: dir,
	}))
	j.SetBaseURL(os.Getenv(envBaseURL))

	return j
}

// wire connects the services' hooks (see the drawing at app).
func (a *app) wire() {
	a.runs.OnStart(func(job *model.Job, run model.Run) {
		logErr("alert start", a.alerts.Started(job, run))
	})

	a.watch.OnMissed(func(job *model.Job, since time.Time) {
		logErr("alert missed", a.alerts.Missed(job, since))
		a.andon.Notify(job.ID, model.JobMissed)
	})

	// A ping is a run of a watch: start, then ok or fail.
	a.watch.OnPing(func(job *model.Job, run model.Run) {
		if run.State == model.RunRunning {
			logErr("alert start", a.alerts.Started(job, run))
			return
		}
		logErr("alert ping", a.alerts.RunDone(job, run))
		a.andon.Notify(job.ID, run.State.JobState())
	})

	a.jobs.OnReload(a.reloaded)
}

// final reports the end of a slot (after the last retry, J13).
func (a *app) final(job *model.Job, run model.Run) {
	logErr("alert run", a.alerts.RunDone(job, run))
	a.andon.Notify(job.ID, run.State.JobState())
}

// start loads the jobs and hands them to planner and watch. Runs that
// were running at the last stop end as aborted (J23).
func (a *app) start() error {
	if err := a.runs.Recover(); err != nil {
		return err
	}
	if err := a.jobs.Load(); err != nil {
		return err
	}

	set := a.jobs.Current()
	a.plan.Apply(set)
	a.watch.Apply(set)

	// Nothing changed; what broke before the stop and works now closes.
	logErr("alert reload", a.alerts.Reloaded(alerts.Reload{}, set))

	return nil
}

// reloaded passes a new set on (J20).
func (a *app) reloaded(d jobs.Diff, set model.Set) {
	a.plan.Apply(set)
	a.watch.Apply(set)

	r := alerts.Reload{Added: d.Added, Changed: d.Changed, Removed: d.Removed}
	logErr("alert reload", a.alerts.Reloaded(r, set))
}

// loop drives watch, messages, heartbeat and retention once a second.
func (a *app) loop(ctx context.Context) {
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()

	var pruned time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			a.watch.Tick(now)
			logErr("alerts tick", a.alerts.Tick(ctx, now))

			set := a.jobs.Current()
			a.beat.Tick(ctx, now, set.Settings.Heartbeat)
			go func() { logErr("repo retry", a.jobs.Retry(now)) }()

			if now.Sub(pruned) >= pruneEvery {
				pruned = now
				logErr("prune", a.runs.Prune(set, now))
				logErr("prune uv cache", a.runs.PruneCache())
			}
		}
	}
}

// shutdown ends running jobs as aborted and waits for them (J23).
func (a *app) shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), stopWait)
	defer cancel()

	// Halt the planner first, so no queued run starts after the cancel
	// and misses its SIGTERM.
	a.plan.Halt()
	a.runs.CancelAll()
	logErr("stop planner", a.plan.Stop(ctx))
}

// secretMap gives the alerts engine Jidoka's own secrets (Z5).
func (a *app) secretMap(names ...string) (map[string]string, error) {
	values, _, err := a.secrets.Resolve(names)
	return values, err
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func logErr(what string, err error) {
	if err != nil {
		slog.Error(what, "err", err)
	}
}
