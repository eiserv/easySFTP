// Package uploader implements the SFTP upload logic of easySFTP:
// connecting, planning uploads, syncing files and optional remote cleanup.
//
// The package is split by concern: planner.go builds the local transfer plan,
// transfer.go performs the uploads, retry.go wraps a single upload in the
// retry/reconnect loop, remote.go holds the remote-path and remote-directory
// helpers, connection.go dials the server (optionally through a jump host),
// hostkeys.go verifies host keys, session.go owns the run's connections and
// their reconnects, sync.go implements the sync strategy and its manifest, and
// stall.go the stall watchdog. This file ties them together: Run and the
// per-strategy dispatch.
package uploader

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eiserv/easySFTP/v3/internal/autocache"
	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/internal/metrics"
)

// Logger is the minimal logging interface the uploader needs.
type Logger interface {
	Infof(format string, args ...any)
	Warningf(format string, args ...any)
	Group(name string)
	EndGroup()
}

// Stats summarizes what a run did (or, in dry-run mode, would do).
type Stats struct {
	FilesUploaded int
	FilesDeleted  int
	// DirsDeleted counts remote directories removed by the clean mode's sweep
	// and the sync mode's prune. They are reported apart from FilesDeleted so
	// the existing files-deleted output keeps meaning files, but they are
	// charged to the same safety.max_deletes budget; see deleteBudget.
	DirsDeleted   int
	FilesSkipped  int // unchanged files skipped (sync, or overlay with skip-unchanged)
	BytesUploaded int64
	Duration      time.Duration

	// Deployments breaks the totals above down per deployment, in plan order.
	Deployments []DeploymentStats
}

// DeploymentStats summarizes what a run did (or would do) for a single
// deployment, so the job summary can break a deploy down per deployment.
type DeploymentStats struct {
	Name          string // deployment name from the config file; "" inline
	Local         string
	Remote        string
	Strategy      config.Strategy
	FilesUploaded int
	FilesDeleted  int
	// DirsDeleted counts remote directories removed by the clean mode's sweep
	// and the sync mode's prune, mirroring the run totals' own field so the
	// per-deployment rows add up to what the run reports (issue #287).
	DirsDeleted   int
	FilesSkipped  int
	BytesUploaded int64
	Duration      time.Duration
}

// Run executes the configured upload and returns transfer statistics.
func Run(ctx context.Context, cfg *config.Config, log Logger) (*Stats, error) {
	start := time.Now()
	stats := &Stats{}
	defer func() { stats.Duration = time.Since(start) }()
	if len(cfg.Algorithms.Insecure) > 0 {
		log.Warningf("connection.algorithms explicitly enables insecure SSH algorithm(s): %s; use these only when a server cannot negotiate modern algorithms", strings.Join(cfg.Algorithms.Insecure, ", "))
	}
	for _, warning := range cfg.TargetOverlapWarnings() {
		log.Warningf("%s", warning)
	}

	// One budget for the whole run: safety.max_deletes lives under a run-wide
	// safety: section and is enforced like one (issue #237).
	budget := newDeleteBudget(cfg)

	// Everything the configuration left at "auto" is this value's to decide;
	// see internal/autotune and docs/tuning.md. The benchmark reads the
	// decision back out of the metrics file to score the policy against the
	// grid it was measured next to; a normal run collects nothing.
	tune := newTuning(cfg)
	defer tune.report()

	// What an earlier run measured against this server, if the configuration
	// named a file to keep it in. Read before anything else so a broken cache
	// file is reported next to the run's other setup problems, and applied
	// only much later, once the link probe has confirmed it still describes
	// this path (issue #212).
	cache := openAutoCache(cfg, log)

	// Build the full local plan first so config/path errors surface before
	// we touch the network.
	endScan := metrics.Phase("local_scan")
	plans := make([]plan, 0, len(cfg.Uploads))
	for _, pair := range cfg.Uploads {
		st := effectiveStrategy(pair)
		lines := append(append([]string{}, cfg.IgnoreLines...), pair.Ignore...)
		matcher, err := compileGitignore(lines)
		if err != nil {
			endScan()
			return stats, err
		}
		// verbose is nil unless log-level is debug; buildPlan then explains
		// every exclude decision.
		var verbose Logger
		if cfg.Debug() {
			verbose = log
		}
		p, err := buildPlan(pair, st, planOptions{
			matcher:      matcher,
			pruneDirs:    !hasNegation(lines),
			verbose:      verbose,
			manifestName: cfg.SyncManifestName(),
		})
		if err != nil {
			endScan()
			return stats, err
		}
		if len(p.nonRegular) > 0 {
			log.Warningf("skipped %d non-regular file(s) (symlinks, sockets, …) under %s: SFTP uploads regular files only",
				len(p.nonRegular), pair.Local)
		}
		plans = append(plans, p)
	}
	endScan()

	// Stage 1 of the policy, run-wide: request_concurrency is baked into every
	// SFTP client when it is created and the connection pool is one slice, so
	// both are sized here, against every deployment's plan, before the first
	// handshake. Stage 2 (the link) happens inside newSession, stage 3 during
	// each transfer.
	runWork := runWorkload(plans)
	tune.resolveRunWide(runWork)

	// The gates a cached record can face before the network is touched. The
	// run-wide plan is both what a lookup is judged against and what a
	// write-back stores as the anchor, so the two are the same kind of number.
	cache.lookup(autocache.WorkloadOf(runWork))

	endConnect := metrics.Phase("connect")
	sess, err := newSession(ctx, cfg, tune, log)
	endConnect()
	if err != nil {
		return stats, err
	}
	defer func() {
		defer metrics.Phase("cleanup")()
		sess.close()
	}()

	// Stage 2 has just measured this link, so the record can now be checked
	// against it and, if it survives, handed to the policy before any
	// deployment is planned. Everything this run learns goes back at the end,
	// including from a run that fails: a refused connection is evidence about
	// the server whether or not the deploy finished.
	tune.applyCache(cache.confirm(tune.currentLink().RTT, log, cfg.Debug()))
	defer func() {
		granted, refused := sess.granted()
		cache.report()
		// A dry run reads and validates the record, so its preview shows the
		// decision the real run will take, but it writes nothing back: it moved
		// no bytes, so it has no measurement to add, and counting it would
		// spend the record's reuse and ceiling-carry budgets on previews
		// (issue #358).
		if !cfg.DryRun {
			cache.save(tune.cacheObservation(runWork, granted, refused), log, cfg.Debug())
		}
	}()

	keepaliveCtx, stopKeepalives := context.WithCancel(ctx)
	defer stopKeepalives()
	go sendKeepalives(keepaliveCtx, sess.liveSSH, keepaliveInterval)

	var watch *stallWatchdog
	if cfg.StallTimeout > 0 {
		watch = startStallWatchdog(cfg.StallTimeout, sess.closeSSH, log)
		defer watch.stop()
	}

	for _, p := range plans {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		before := *stats
		planStart := time.Now()
		err := executePlan(ctx, cfg, sess, p, stats, budget, watch, log)
		// Recorded from the before/after delta (not threaded through
		// executePlan) so a deployment's partial progress on failure is
		// still captured, matching the totals' own partial-progress
		// behavior.
		ds := DeploymentStats{
			Name:          p.pair.Name,
			Local:         p.pair.Local,
			Remote:        p.pair.Remote,
			Strategy:      p.strategy,
			FilesUploaded: stats.FilesUploaded - before.FilesUploaded,
			FilesDeleted:  stats.FilesDeleted - before.FilesDeleted,
			DirsDeleted:   stats.DirsDeleted - before.DirsDeleted,
			FilesSkipped:  stats.FilesSkipped - before.FilesSkipped,
			BytesUploaded: stats.BytesUploaded - before.BytesUploaded,
			Duration:      time.Since(planStart),
		}
		stats.Deployments = append(stats.Deployments, ds)
		if err == nil {
			logDeploymentSummary(cfg, p.pair, ds, log)
		}
		if err != nil {
			if watch != nil && watch.fired.Load() {
				return stats, fmt.Errorf("transfer stalled: no progress for %s, connection closed (stall-timeout): %w", cfg.StallTimeout, err)
			}
			return stats, err
		}
	}

	return stats, nil
}

// logDeploymentSummary logs the compact one-line result of a completed
// deployment, the core of the default (non-verbose) log output.
func logDeploymentSummary(cfg *config.Config, pair config.UploadPair, ds DeploymentStats, log Logger) {
	if cfg.DryRun {
		// The directories a clean would remove are named here too, like in
		// the real run's line below: the preview's job summary counts them,
		// and its log line should not disagree with it (issue #358).
		if ds.DirsDeleted > 0 {
			log.Infof("deployment %s: %d file(s) to upload (%s), %d to delete, %d director(y/ies) to remove, %d unchanged (dry-run)",
				pair.Label(), ds.FilesUploaded, HumanSize(ds.BytesUploaded), ds.FilesDeleted, ds.DirsDeleted, ds.FilesSkipped)
			return
		}
		log.Infof("deployment %s: %d file(s) to upload (%s), %d to delete, %d unchanged (dry-run)",
			pair.Label(), ds.FilesUploaded, HumanSize(ds.BytesUploaded), ds.FilesDeleted, ds.FilesSkipped)
		return
	}
	// The deleted count is files only, like the run summary; removed
	// directories are named when there were any, so a clean deployment that
	// only removed directories no longer reads as "deleted 0" (issue #287).
	if ds.DirsDeleted > 0 {
		log.Infof("deployment %s: uploaded %d file(s) (%s), deleted %d, removed %d director(y/ies), skipped %d unchanged, took %s",
			pair.Label(), ds.FilesUploaded, HumanSize(ds.BytesUploaded), ds.FilesDeleted, ds.DirsDeleted, ds.FilesSkipped,
			ds.Duration.Round(time.Millisecond))
		return
	}
	log.Infof("deployment %s: uploaded %d file(s) (%s), deleted %d, skipped %d unchanged, took %s",
		pair.Label(), ds.FilesUploaded, HumanSize(ds.BytesUploaded), ds.FilesDeleted, ds.FilesSkipped,
		ds.Duration.Round(time.Millisecond))
}

// executePlan performs (or previews) one plan according to its strategy.
func executePlan(ctx context.Context, cfg *config.Config, sess *session, p plan, stats *Stats, budget *deleteBudget, watch *stallWatchdog, log Logger) error {
	header := fmt.Sprintf("%s => %s [%s] (%d local files)", p.pair.Local, p.pair.Remote, p.strategy, len(p.files))
	if p.pair.Name != "" {
		header = fmt.Sprintf("%s: %s", p.pair.Name, header)
	}
	log.Group(header)
	defer log.EndGroup()

	if cfg.SkipUnchanged && p.strategy != config.StrategyOverlay {
		log.Warningf("advanced.skip_unchanged only applies to the overlay mode; ignoring it for this %s deployment", p.strategy)
	}

	if p.strategy == config.StrategySync {
		return executeSync(ctx, cfg, sess, p, stats, budget, watch, log)
	}
	return executeOverlayOrClean(ctx, cfg, sess, p, stats, budget, watch, log)
}

// executeOverlayOrClean uploads the plan, first wiping the remote target when
// the strategy is clean.
func executeOverlayOrClean(ctx context.Context, cfg *config.Config, sess *session, p plan, stats *Stats, budget *deleteBudget, watch *stallWatchdog, log Logger) error {
	verb := planVerb(cfg)
	base := normalizeRemote(p.pair.Remote)

	if p.strategy == config.StrategyClean {
		if err := checkRemoteRoot(p.pair.Remote); err != nil {
			return err
		}
		// An empty plan under clean means the sweep is about to remove the
		// whole target and upload nothing. That is usually not what anyone
		// meant: a build step that produced an empty dist/ (misconfigured
		// output path, a framework that moved it, an exclude that matches
		// everything) reads as a green run while it wipes production. The
		// (0 local files) in the group header is too quiet, so say it as a
		// warning with the count before anything is deleted (issue #317,
		// the line #279 item 3 proposed).
		if len(p.files) == 0 {
			log.Warningf("deployment %s planned 0 files from %s; mode: clean will remove remote entries under %s and upload nothing",
				p.pair.Label(), p.pair.Local, base)
		}
		endRemoteScan := metrics.Phase("remote_scan")
		files, dirs, err := listRemoteContents(ctx, sess, base, watch, log)
		endRemoteScan()
		if err != nil {
			return fmt.Errorf("scanning remote directory %q: %w", p.pair.Remote, err)
		}
		// Files and directories together: everything this sweep is about to
		// remove is known now, so a run that would go over the limit is refused
		// before it removes anything (issue #237).
		if err := budget.reserve(len(files) + len(dirs)); err != nil {
			return err
		}
		endSweep := metrics.Phase("delete_sweep")
		deleted, err := deleteRemoteFiles(ctx, cfg, sess, files, watch, log)
		stats.FilesDeleted += countDeleted(deleted)
		if err != nil {
			endSweep()
			return err
		}
		// Best effort, but parallel within a depth: siblings are independent;
		// parents still wait for every child level to finish.
		stats.DirsDeleted += removeRemoteDirs(ctx, cfg, sess, watch, dirs, nil)
		endSweep()
	}

	skipUnchanged := cfg.SkipUnchanged && p.strategy == config.StrategyOverlay
	// Overlay and clean upload the whole plan, so the uploaded set and the
	// planned set are the same slice. Clean skips the stale-temp sweep: the
	// delete sweep above already removed every file in the target, its debris
	// included (see staleSweep and issue #356).
	var sweep *staleSweep
	if p.strategy != config.StrategyClean {
		sweep = &staleSweep{dirs: p.remoteDirs, planned: p.files}
	}
	_, err := uploadFiles(ctx, cfg, sess, p.files, p.remoteDirs, sweep, base, stats, verb, watch, skipUnchanged, log)
	return err
}

// planVerb returns the log prefix that distinguishes a dry run from a real one.
func planVerb(cfg *config.Config) string {
	if cfg.DryRun {
		return "[dry-run] would "
	}
	return ""
}

// HumanSize renders a byte count in IEC units, e.g. "70.0 MiB". Exported so
// the job summary in cmd/easysftp formats sizes exactly like the per-file log
// lines do (issue #16).
func HumanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
