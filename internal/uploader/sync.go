package uploader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/eiserv/easySFTP/v3/internal/config"
	"github.com/eiserv/easySFTP/v3/internal/metrics"
	"golang.org/x/text/unicode/norm"
)

// manifestVersion is written to every manifest this version of easySFTP
// produces. Older manifests are still read: v1 (hash only, no size/mtime)
// and v2 (mtime in whole seconds); see readManifest.
const manifestVersion = 3

// maxManifestBytes caps what readManifest will pull into memory. The manifest
// is a remote file, so its size is not this run's to trust: without a cap, a
// server (or anything that can write the deploy target) turns a sync into an
// unbounded allocation. At roughly 120 bytes per entry this still admits about
// half a million files, far past any plausible deployment, and an over-size
// manifest degrades to a first sync exactly like an unreadable one. See
// issue #223.
//
// A var rather than a const only so the size test can lower it instead of
// seeding 64 MiB through the in-process server; no test in this package runs
// in parallel.
var maxManifestBytes int64 = 64 << 20

// manifestEntry records what is known about one file from the last sync.
// Size and MTime enable the size+mtime fast path in hashPlanFiles: an entry
// with MTime 0 never matches and always falls back to a full re-hash.
//
// v3 records MTime in nanoseconds. v2 recorded whole seconds, which made a
// same-size edit landing in the same wall-clock second as the recorded time
// invisible to the fast path, so the file was silently never re-uploaded
// (issue #162). Nanoseconds narrow that window to the filesystem's actual
// timestamp granularity.
//
// Mode is the permission mode the run that wrote the entry requested for the
// file (see requestedMode). It is a pointer so an entry written before the
// field existed reads as "not recorded" rather than as mode 0000. The field is
// optional, so it needs no new manifest version: an older easySFTP ignores it.
type manifestEntry struct {
	Hash  string  `json:"hash"`
	Size  int64   `json:"size"`
	MTime int64   `json:"mtime"` // local modification time at upload, unix nanoseconds
	Mode  *uint32 `json:"mode,omitempty"`
}

// newManifestEntry records f as this run deploys it, mode being the one the
// run requests for it.
func newManifestEntry(f fileItem, mode fs.FileMode) manifestEntry {
	m := uint32(mode.Perm())
	return manifestEntry{Hash: f.hash, Size: f.size, MTime: f.mtime, Mode: &m}
}

// modeMatches reports whether the entry records mode as the one requested.
// An entry without a recorded mode never matches, so the first sync after
// upgrading sets the mode once on every unchanged file.
func (e manifestEntry) modeMatches(mode fs.FileMode) bool {
	return e.Mode != nil && fs.FileMode(*e.Mode) == mode.Perm()
}

// manifest records what the last sync uploaded, keyed by relative path.
type manifest struct {
	Version int                      `json:"version"`
	Files   map[string]manifestEntry `json:"files"`
}

// executeSync reconciles the remote target with the local tree using the
// manifest: it uploads new/changed files, deletes files that the previous sync
// wrote but are now gone locally, prunes empty directories and rewrites the
// manifest. Unchanged files are skipped.
func executeSync(ctx context.Context, cfg *config.Config, sess *session, p plan, stats *Stats, budget *deleteBudget, watch *stallWatchdog, log Logger) error {
	verb := planVerb(cfg)
	base := normalizeRemote(p.pair.Remote)

	// Every remote operation in this function runs through sess.do, so a
	// connection drop during manifest handling or the delete phase redials
	// (within the shared reconnect budget) instead of failing the run, and a
	// hung server trips stall-timeout; see issue #107.
	var old manifest
	endRead := metrics.Phase("manifest_read")
	err := sess.do(ctx, watch, func(client remoteFS) error {
		var err error
		old, err = readManifest(client, base, cfg.SyncManifestName(), watch, log)
		return err
	})
	endRead()
	if err != nil {
		return fmt.Errorf("reading sync manifest in %q: %w", base, err)
	}

	// Hash after reading the manifest (not during buildPlan) so that, with
	// sync-fast-path opted in, unchanged files whose size and mtime still
	// match their manifest entry can reuse the stored hash instead of being
	// re-read from disk. See hashPlanFiles.
	var cached map[string]manifestEntry
	if cfg.SyncFastPath {
		cached = old.Files
	}
	endHash := metrics.Phase("hash")
	// Hashing is local CPU and disk work, so its worker count follows the
	// runner rather than the server-facing upload limit. A user may reduce
	// advanced.concurrency because their SFTP server rejects parallel writes;
	// that must not serialize an unrelated local phase (issue #155).
	err = hashPlanFiles(ctx, p.files, runtime.GOMAXPROCS(0), cached)
	endHash()
	if err != nil {
		return fmt.Errorf("hashing local files under %q: %w", p.pair.Local, err)
	}

	local := make(map[string]manifestEntry, len(p.files))
	var upload []fileItem
	// The chmod happens inside uploadFile, so a file whose content did not
	// change never had a new permissions.files (or file-mode, or local mode
	// bits) applied, which left the files the Windows-runner note tells users
	// to fix with files: "0644" world-writable under sync. The manifest
	// records the requested mode, and an unchanged file whose mode differs
	// gets one chmod (issue #323).
	var rechmod []fileItem
	for _, f := range p.files {
		mode := requestedMode(cfg, f)
		local[f.rel] = newManifestEntry(f, mode)
		e, ok := old.Files[f.rel]
		switch {
		case !ok || e.Hash != f.hash:
			upload = append(upload, f)
		case !e.modeMatches(mode):
			rechmod = append(rechmod, f)
		}
	}

	// The mirror of the clean warning: an empty plan under sync deletes
	// every manifest entry and uploads nothing, on a green run (issue #317).
	if len(p.files) == 0 {
		log.Warningf("deployment %s planned 0 files from %s; mode: sync will delete %d previously synced file(s) under %s and upload nothing",
			p.pair.Label(), p.pair.Local, len(old.Files), base)
	}

	var toDelete []string // paths relative to base, ascending
	var released []string // still local, but no longer deployed: left alone
	for rel := range old.Files {
		if _, ok := local[rel]; ok {
			continue
		}
		// The manifest lives in the deploy target, so its keys are data the
		// server (or anything else that can write that one file) supplies,
		// and every key that survives here becomes an argument to Remove.
		// readManifest already drops keys that would leave the deployment;
		// this re-checks at the point the key becomes a delete target, which
		// is where the property is worth stating. See safeJoin and issue #223.
		if _, err := safeJoin(base, rel); err != nil {
			log.Warningf("ignoring sync manifest entry in %s: %v", base, err)
			continue
		}
		// sync deletes what no longer exists locally. A file the user just
		// added to exclude (to manage it on the server by hand), or one that
		// turned into a symlink, still exists: it is left on the server and
		// drops out of the manifest, so this deployment stops managing it,
		// the way rsync --delete protects excluded files (issue #315).
		if p.stillLocal(rel) {
			released = append(released, rel)
			continue
		}
		toDelete = append(toDelete, rel)
	}
	sort.Strings(released)
	// A released entry that sits where the plan now needs a directory, or
	// below a path the plan turns into a file, would fail the upload every
	// run (issue #280), so it is deleted like any other entry in the way.
	inWay, released := collidingDeletes(released, p.files)
	toDelete = append(toDelete, inWay...)
	sort.Strings(toDelete)
	if len(released) > 0 {
		log.Infof("sync: leaving %d previously synced file(s) under %s on the server and no longer managing them: they still exist locally but are excluded or not regular files (%s)",
			len(released), base, summarizePaths(released, 5))
	}

	// note: manifest is trusted; a file changed on the server out of band
	// is not re-detected until its local content changes. Run clean to reset.
	log.Infof("%ssync: %d to upload, %d to delete, %d unchanged",
		verb, len(upload), len(toDelete), len(p.files)-len(upload))

	if len(toDelete) > 0 {
		if err := checkRemoteRoot(p.pair.Remote); err != nil {
			return err
		}
		if err := budget.reserve(len(toDelete)); err != nil {
			return err
		}
	}

	// A stale entry whose path type now conflicts with the plan (a file where
	// the plan creates a directory, or an entry under a path the plan turns
	// into a file) must go before the upload, or the upload fails on it every
	// run and the delete that would have made room never executes (issue
	// #280). Only those entries move: the rest keep the upload-first order,
	// which is what keeps a site serving old files until the new ones are in
	// place. The removals charge the reservation above, which already
	// counted all of toDelete.
	colliding, toDelete := collidingDeletes(toDelete, p.files)
	var preDeleted []string
	if len(colliding) > 0 {
		collidePaths := make([]string, len(colliding))
		for i, rel := range colliding {
			// Cannot fail: every entry passed safeJoin when toDelete was built.
			collidePaths[i], _ = safeJoin(base, rel)
		}
		endCollide := metrics.Phase("collide_delete")
		results, cerr := deleteRemoteFiles(ctx, cfg, sess, collidePaths, watch, log)
		endCollide()
		for i, ok := range results {
			if ok {
				preDeleted = append(preDeleted, colliding[i])
			}
		}
		stats.FilesDeleted += len(preDeleted)
		// The two failure points below need different manifests. A failed file
		// removal leaves the server exactly matching old minus the entries
		// that did go, so the manifest drops those, like every other
		// failure path. A failed directory removal does not: the colliding
		// files are gone but the directory they emptied is still in the way,
		// and dropping the entries here is what strands the retry -- with no
		// stale child left in the manifest, the next run sees no collision,
		// never re-prunes the leftover directory, and fails the upload on it
		// every run. The colliding entries stay in the manifest instead: the
		// retry's pre-pass counts an already-gone file as deleted, re-enters
		// clearCollideParents, and removes the directory that stayed behind
		// (review of #297).
		recoveryFilesGone := func() {
			writeRecoveryManifest(ctx, cfg, sess, watch, base, mergedManifest(old, upload, make([]bool, len(upload)), preDeleted, cfg), log)
		}
		recoveryCollisionLive := func() {
			writeRecoveryManifest(ctx, cfg, sess, watch, base, mergedManifest(old, upload, make([]bool, len(upload)), nil, cfg), log)
		}
		if cerr != nil {
			recoveryFilesGone()
			return fmt.Errorf("removing the manifest entries the upload must replace: %w", cerr)
		}
		// A collision under a path the plan turns into a file leaves the
		// directory itself in the way: empty ones go now (dry-run counts them
		// as planned, like every other dry-run number), and one that still
		// holds entries this deployment does not own fails with the reason
		// rather than the bare "is a directory" the rename would answer.
		dirs, derr := clearCollideParents(ctx, cfg, sess, watch, base, colliding, p.files, budget)
		stats.DirsDeleted += dirs
		if derr != nil {
			recoveryCollisionLive()
			return derr
		}
	}

	// Directories are derived from the files actually being uploaded, so an
	// unchanged (or barely changed) sync pays no directory round-trips for
	// the untouched parts of the tree. With dir-mode set, the full plan's
	// directory list is kept instead: dir-mode is documented as applying to
	// every remote directory the run creates or touches.
	dirs := dirsForFiles(upload)
	if cfg.DirMode != nil {
		dirs = p.remoteDirs
	}
	// skip-unchanged is always off here: sync already decided what changed
	// from the manifest hashes, which is strictly more precise. The full plan
	// goes along with the changed subset because the stale-temp sweep must not
	// remove an unchanged planned target that happens to be named like a temp
	// file; see staleSweep and issue #186.
	completed, err := uploadFiles(ctx, cfg, sess, upload, dirs, &staleSweep{dirs: p.remoteDirs, planned: p.files}, base, stats, verb, watch, false, log)
	if err != nil {
		writeRecoveryManifest(ctx, cfg, sess, watch, base, mergedManifest(old, upload, completed, preDeleted, cfg), log)
		return err
	}

	deletePaths := make([]string, len(toDelete))
	for i, rel := range toDelete {
		// Cannot fail: every entry of toDelete passed safeJoin above.
		deletePaths[i], _ = safeJoin(base, rel)
	}
	endSweep := metrics.Phase("delete_sweep")
	deleteResults, deleteErr := deleteRemoteFiles(ctx, cfg, sess, deletePaths, watch, log)
	var deleted []string // relative paths actually removed, for the recovery manifest
	for i, ok := range deleteResults {
		if ok {
			deleted = append(deleted, toDelete[i])
		}
	}
	stats.FilesDeleted += len(deleted)
	endSweep()
	if deleteErr != nil {
		allDeleted := append(append([]string{}, preDeleted...), deleted...)
		writeRecoveryManifest(ctx, cfg, sess, watch, base, mergedManifest(old, upload, completed, allDeleted, cfg), log)
		return deleteErr
	}
	stats.FilesSkipped += len(p.files) - len(upload)

	if len(rechmod) > 0 {
		log.Infof("%ssync: setting the file mode on %d unchanged file(s) whose requested mode changed since they were uploaded, or was not recorded yet",
			verb, len(rechmod))
		if !cfg.DryRun {
			endChmod := metrics.Phase("chmod_unchanged")
			err := chmodUnchanged(ctx, cfg, sess, watch, rechmod, log)
			endChmod()
			if err != nil {
				allDeleted := append(append([]string{}, preDeleted...), deleted...)
				writeRecoveryManifest(ctx, cfg, sess, watch, base, mergedManifest(old, upload, completed, allDeleted, cfg), log)
				return err
			}
		}
	}

	if cfg.DryRun {
		return nil
	}

	// The prune walks up from every file this run removed, the collision
	// pre-pass included. A case-only directory rename (Assets/logo.png to
	// assets/logo.png) removes the old spelling's files in that pre-pass, and
	// on a case-sensitive server the old spelling is a separate directory that
	// is now empty; left out of the prune, it stayed on the server for good,
	// because the manifest no longer lists anything under it (issue #352). It
	// runs after the upload on purpose: on a case-insensitive server the two
	// spellings are one directory that now holds the uploaded file, so the
	// removal fails as non-empty and its charge is refunded, exactly like any
	// other prune candidate that is still in use.
	pruned := append(append([]string{}, preDeleted...), deleted...)
	deletedFull := make([]string, len(pruned))
	for i, rel := range pruned {
		// Both lists are subsets of entries that passed safeJoin when toDelete
		// was built, so this cannot fail either.
		deletedFull[i], _ = safeJoin(base, rel)
	}
	// The prune's directories are only known once the file deletions have
	// happened, so they are charged one at a time and pruning stops (rather
	// than the run failing) if the budget runs out; see deleteBudget.
	stats.DirsDeleted += pruneEmptyDirs(ctx, cfg, sess, watch, base, deletedFull, budget)
	endWrite := metrics.Phase("manifest_write")
	err = sess.do(ctx, watch, func(client remoteFS) error {
		return writeManifest(client, base, cfg.SyncManifestName(), manifest{Version: manifestVersion, Files: local})
	})
	endWrite()
	if err != nil {
		return fmt.Errorf("writing sync manifest in %q: %w", base, err)
	}
	return nil
}

// chmodUnchanged sets the requested mode on files sync is not uploading,
// through the session's bounded worker pool like the dir-mode pass, each in
// its own sess.do so a dropped connection redials. A refusal is best effort,
// exactly as in uploadFile: it warns once per deployment when the mode is an
// explicit override and stays silent for a mirrored local mode. Only a
// connection that cannot be re-established fails the run.
func chmodUnchanged(ctx context.Context, cfg *config.Config, sess *session, watch *stallWatchdog, files []fileItem, log Logger) error {
	var warned atomic.Bool
	return runBounded(ctx, sess.workers(len(files)), len(files), func(groupCtx context.Context, i int) error {
		f := files[i]
		mode := requestedMode(cfg, f)
		var refused error
		err := sess.do(groupCtx, watch, func(client remoteFS) error {
			done := metrics.Op("sftp_chmod")
			err := client.Chmod(f.remotePath, mode)
			done(err)
			watch.tick()
			if err != nil && !isConnError(err) {
				refused = err
				return nil
			}
			return err
		})
		if err != nil {
			return err
		}
		if refused != nil && cfg.FileMode != nil && !warned.Swap(true) {
			log.Warningf("could not set file-mode %04o on %s (server may reject SETSTAT); not warning again for this deployment: %v", mode, f.remotePath, refused)
		}
		return nil
	})
}

// summarizePaths joins up to limit paths for a log line and says how many
// more there are, so one excluded directory of thousands of files stays one
// readable line.
func summarizePaths(paths []string, limit int) string {
	if len(paths) <= limit {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:limit], ", "), len(paths)-limit)
}

// foldPath returns a comparison key for the case-insensitive (and
// Unicode-normalization-insensitive) filesystems sync must not corrupt:
// every path segment is case-folded and NFKC-normalized, so Readme.md and
// README.md, or an NFC and an NFD spelling, share one key. It runs over
// every manifest key and every planned file, so it stays cheap on purpose.
func foldPath(p string) string {
	folded := make([]string, 0, strings.Count(p, "/")+1)
	for _, seg := range strings.Split(p, "/") {
		folded = append(folded, strings.ToLower(norm.NFKC.String(seg)))
	}
	return strings.Join(folded, "/")
}

func collidingDeletes(toDelete []string, plan []fileItem) (colliding, rest []string) {
	stale := make(map[string]bool, len(toDelete))
	for _, rel := range toDelete {
		stale[rel] = true
	}
	plannedFile := make(map[string]bool, len(plan))
	plannedFold := make(map[string]bool, len(plan))
	for _, f := range plan {
		plannedFile[f.rel] = true
		plannedFold[foldPath(f.rel)] = true
	}
	conflict := make(map[string]bool)

	// A stale file sitting where the plan creates a directory: some planned
	// file has the stale entry as a path ancestor, so the upload would have
	// to MkdirAll over the file the manifest lists. Every ancestor of
	// every planned file is checked, so a manifest holding two stale
	// entries in one chain (the hand-edited case; the server itself can
	// hold only one real file in that chain) loses both, not just the
	// deepest one blocking the tree.
	for _, f := range plan {
		for dir := f.rel; dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
			if stale[dir] {
				conflict[dir] = true
			}
		}
	}

	// A stale entry sitting under a path the plan turns into a file: some
	// planned file is a strict ancestor of the stale entry, so the upload
	// would have to rename a temp file over its parent directory.
	for _, rel := range toDelete {
		if conflict[rel] {
			continue
		}
		for dir := path.Dir(rel); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
			if plannedFile[dir] {
				conflict[rel] = true
				break
			}
		}
	}

	// A stale entry that case-folds (or Unicode-normalizes) to a path this
	// run plans: on a case-insensitive filesystem the two are one directory
	// entry, so deleting the old spelling after the upload removes the file
	// the run just wrote, and the run reports it green (issue #313). It is
	// removed before the upload instead, with the other collisions: that
	// is also the only order in which the new spelling can take effect
	// there, because a post-upload Remove of Readme.md is a Remove of
	// README.md on NTFS. On a case-sensitive server the entry is a
	// genuinely stale file, and moving it earlier only shortens the window
	// in which the old file is gone, which the delete sweep accepts anyway.
	for _, rel := range toDelete {
		if conflict[rel] {
			continue
		}
		if plannedFold[foldPath(rel)] {
			conflict[rel] = true
		}
	}

	// Partition in the incoming (ascending) order, so the delete sweep and
	// the recovery manifest keep the ordering the rest of the run expects.
	for _, rel := range toDelete {
		if conflict[rel] {
			colliding = append(colliding, rel)
		} else {
			rest = append(rest, rel)
		}
	}
	return colliding, rest
}

// clearCollideParents removes the directories the plan turns into files:
// after the colliding manifest entries are gone, each such path is either
// an empty directory that must not block the upload, or a directory that
// still holds entries this deployment does not own, which sync refuses to
// delete on purpose; that one fails with the reason instead of the bare
// "is a directory" the rename would answer (issue #280). It returns how many
// directories it removed.
//
// Only a directory-to-file transition has directories to remove, and only
// the chain between the planned file and the colliding entries below it:
// the planned file path and every directory under it are what the type
// change takes out, and the manifest never lists the ones between (it
// tracks files, not directories), so a deeper tree like about/sub/page.html
// under the planned file "about" leaves about/sub behind unless it is
// pruned too. A file-to-directory transition has no planned file above the
// colliding entry: its parent keeps its other entries (a retained sibling
// must survive, review of #297), and the pre-deleted colliding file is all
// the change needs. The removal below goes deepest first, so an emptied
// tree goes in one pass.
func clearCollideParents(ctx context.Context, cfg *config.Config, sess *session, watch *stallWatchdog, base string, colliding []string, plan []fileItem, budget *deleteBudget) (int, error) {
	plannedFile := make(map[string]bool, len(plan))
	for _, f := range plan {
		plannedFile[f.rel] = true
	}
	var dirs []string
	seen := map[string]bool{}
	for _, rel := range colliding {
		// The top of this collision is the nearest planned file above the
		// colliding entry. Everything from the entry's parent up to that
		// file path is a directory the type change removes; nothing above
		// it is. Collecting ancestors before proving one is a planned file
		// is what made a file-to-directory transition try to empty its own
		// parent -- a parent that keeps the retained siblings the plan
		// never asked to remove (review of #297).
		top := ""
		for dir := path.Dir(rel); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
			if plannedFile[dir] {
				top = dir
				break
			}
		}
		if top == "" {
			continue // a file-to-directory transition: no directory to remove
		}
		for dir := path.Dir(rel); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
			if seen[dir] {
				break
			}
			seen[dir] = true
			dirs = append(dirs, dir)
			if dir == top {
				break // the planned file path is the top of this collision
			}
		}
	}
	if len(dirs) == 0 {
		return 0, nil
	}
	if cfg.DryRun {
		return len(dirs), nil
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	removed := 0
	for _, dir := range dirs {
		full, err := safeJoin(base, dir)
		if err != nil {
			return removed, err
		}
		// Charge before the attempt, like removeRemoteDirs: the file removals
		// were reserved in advance, but the directories they empty could not
		// be, because the count is only known once the files are gone. A spent
		// budget refuses here, with the reason, rather than letting the upload
		// fail on the un-removed directory with a bare rename error.
		if !budget.take() {
			return removed, fmt.Errorf("refusing to remove the emptied directory %q: it would take this run past safety.max_deletes; raise the limit in the config file, or run with dry-run to inspect the plan", full)
		}
		var rmErr error
		err = sess.do(ctx, watch, func(client remoteFS) error {
			done := metrics.Op("sftp_rmdir")
			rmErr = client.RemoveDirectory(full)
			done(rmErr)
			watch.tick()
			return nil
		})
		if err != nil {
			return removed, err
		}
		if rmErr == nil || errors.Is(rmErr, os.ErrNotExist) {
			if rmErr == nil {
				removed++
			} else {
				// Already gone, like an already-gone file in the delete
				// sweep: the charge comes back, exactly as removeRemoteDirs
				// refunds a removal that did not happen.
				budget.refund()
			}
			continue
		}
		// Not removed: either the directory holds entries this deployment
		// does not own, or the server refuses. Ask what is left in it before
		// deciding which failure to report.
		var leftover []string
		err = sess.do(ctx, watch, func(client remoteFS) error {
			entries, lerr := client.ReadDir(full)
			if lerr != nil && !errors.Is(lerr, os.ErrNotExist) {
				return lerr
			}
			for _, e := range entries {
				leftover = append(leftover, e.Name())
			}
			return nil
		})
		if err != nil {
			return removed, err
		}
		if len(leftover) == 0 {
			return removed, fmt.Errorf("removing remote directory %q: %w", full, rmErr)
		}
		entries := "entries"
		if len(leftover) == 1 {
			entries = "entry"
		}
		return removed, fmt.Errorf("cannot turn the directory %q into the file the plan uploads: it holds %d %s this deployment did not upload (first: %q), so sync will not remove them; delete them on the server, or run mode: clean once to take the directory out", full, len(leftover), entries, leftover[0])
	}
	return removed, nil
}

// mergedManifest builds the manifest a partially failed run leaves behind:
// files that did upload get their new entry, files that were actually deleted
// drop out, and everything else keeps its old entry, so the manifest keeps
// matching what is really on the server.
func mergedManifest(old manifest, upload []fileItem, completed []bool, deleted []string, cfg *config.Config) manifest {
	files := make(map[string]manifestEntry, len(old.Files))
	for rel, e := range old.Files {
		files[rel] = e
	}
	for i, f := range upload {
		if completed[i] {
			files[f.rel] = newManifestEntry(f, requestedMode(cfg, f))
		}
	}
	for _, rel := range deleted {
		delete(files, rel)
	}
	return manifest{Version: manifestVersion, Files: files}
}

// writeRecoveryManifest best-effort persists the merged manifest of a failing
// run, so a retry resumes from the files that did make it instead of
// re-uploading them. The run is already failing; a manifest write error here
// is logged, not returned. It goes through sess.do so a run that failed to a
// connection drop still records its progress on the redialed connection
// (budget permitting).
//
// When the failure was a stall-timeout, sess.do would normally refuse to
// redial (see its watch.fired short-circuit): redialing a server that stalled
// on large transfers usually just stalls again. But the manifest is a single
// small round-trip that will likely go through on a fresh connection even so,
// and recording progress is exactly what saves a large deploy from
// re-uploading everything on the retry. The watchdog has already fired (its
// monitor goroutine has exited), so it protects nothing here anyway; dropping
// it lets do() spend one reconnect from the shared budget for this write, then
// the caller fails the run as before. See issue #115.
func writeRecoveryManifest(ctx context.Context, cfg *config.Config, sess *session, watch *stallWatchdog, base string, m manifest, log Logger) {
	if cfg.DryRun {
		return
	}
	if watch != nil && watch.fired.Load() {
		watch = nil
	}
	err := sess.do(ctx, watch, func(client remoteFS) error {
		return writeManifest(client, base, cfg.SyncManifestName(), m)
	})
	if err != nil {
		log.Warningf("could not record partial progress in the sync manifest in %s (a retry will re-upload this run's completed files): %v", base, err)
		return
	}
	log.Infof("recorded partial progress in the sync manifest in %s: a retry will resume from there", base)
}

// readManifest loads the remote manifest. A missing manifest means a first
// sync (empty). A corrupt one is treated the same, with a warning, so a bad
// manifest degrades to "upload everything, delete nothing" instead of failing.
// A connection-class failure is returned as an error instead of being folded
// into "first sync": the caller (sess.do) reconnects and retries the read, so
// a mid-run drop cannot silently discard the manifest.
//
// All three formats are accepted: v3 (hash+size+mtime in nanoseconds), v2
// (hash+size+mtime in whole seconds) and v1 (hash only). A v1 entry decodes
// with MTime 0 and a v2 entry has its whole-second MTime dropped to 0, since
// it must never be compared against the nanosecond values recorded now.
// MTime 0 never matches the fast path in hashPlanFiles, so upgrading from an
// older manifest costs one full re-hash and then writes v3 from then on.
func readManifest(client remoteFS, dir, name string, watch *stallWatchdog, log Logger) (manifest, error) {
	empty := manifest{Version: manifestVersion, Files: map[string]manifestEntry{}}
	manifestPath := path.Join(dir, name)
	f, err := client.OpenFile(manifestPath, os.O_RDONLY)
	if err != nil {
		if isConnError(err) {
			return empty, err
		}
		if !errors.Is(err, os.ErrNotExist) {
			// A server that answers a missing file with the generic
			// SSH_FX_FAILURE would otherwise warn on every first sync, which
			// is the one run where no manifest is the expected state. Asking
			// costs a round-trip only when the open already failed.
			absent, aerr := remoteAbsent(client, manifestPath, watch)
			if aerr != nil {
				return empty, aerr
			}
			if !absent {
				log.Warningf("could not open sync manifest in %s (%v); treating as first sync", dir, err)
			}
		}
		return empty, nil
	}
	defer f.Close()

	data, err := readRemoteFile(f, maxManifestBytes+1, watch)
	if err != nil {
		if isConnError(err) {
			return empty, err
		}
		log.Warningf("could not read sync manifest in %s (%v); treating as first sync", dir, err)
		return empty, nil
	}
	if int64(len(data)) > maxManifestBytes {
		log.Warningf("sync manifest in %s is larger than %s; treating as first sync (nothing will be deleted this run)", dir, HumanSize(maxManifestBytes))
		return empty, nil
	}

	var m manifest
	if err := json.Unmarshal(data, &m); err == nil && m.Files != nil {
		if m.Version < 3 {
			// A v2 manifest recorded mtimes in whole seconds. Zero them so
			// the fast path in hashPlanFiles never takes a second-resolution
			// value for a nanosecond one; the hashes stay valid, only the
			// one-time full re-hash is paid (exactly like the v1 upgrade).
			for rel, e := range m.Files {
				e.MTime = 0
				m.Files[rel] = e
			}
		}
		return confineManifest(m, dir, log), nil
	}

	var v1 struct {
		Version int               `json:"version"`
		Files   map[string]string `json:"files"`
	}
	if err := json.Unmarshal(data, &v1); err == nil && v1.Files != nil {
		files := make(map[string]manifestEntry, len(v1.Files))
		for rel, hash := range v1.Files {
			files[rel] = manifestEntry{Hash: hash}
		}
		return confineManifest(manifest{Version: v1.Version, Files: files}, dir, log), nil
	}

	log.Warningf("sync manifest in %s is unreadable; treating as first sync", dir)
	return empty, nil
}

// remoteReadChunk is how much readRemoteFile asks for at a time. pkg/sftp
// splits one Read into 32 KiB requests and keeps up to request_concurrency of
// them in flight; 512 KiB is sixteen, the smallest pipeline the auto policy
// ever chooses, so a chunk is one round-trip plus its transfer time.
const remoteReadChunk = 16 * remoteReadPacket

// remoteReadPacket is the most pkg/sftp reads in a single request. A Read of
// at most this size takes its sequential path.
const remoteReadPacket = 32 * 1024

// readRemoteFile reads f to its end, or up to limit bytes, in chunks large
// enough for pkg/sftp to pipeline. io.ReadAll cannot be used for that: it
// starts with a 512 byte buffer and grows it by half each time, and every Read
// is at least one round-trip that starts only when the previous one is done,
// so a 100 KiB manifest took fourteen of them (issue #381).
//
// The end of the file is confirmed with one more, single-packet read. For a
// pipelined Read pkg/sftp takes any short answer to be the end, which a server
// that caps a read below 32 KiB would trigger in the middle of the file, and a
// truncated manifest reads as a corrupt one: everything is uploaded again and
// nothing is deleted. From the first end of file on, the reads stay at one
// packet, the size pkg/sftp itself repeats until it is filled.
func readRemoteFile(f io.Reader, limit int64, watch *stallWatchdog) ([]byte, error) {
	var data []byte
	chunk := make([]byte, remoteReadChunk)
	for int64(len(data)) < limit {
		buf := chunk[:min(int64(len(chunk)), limit-int64(len(data)))]
		n, err := f.Read(buf)
		data = append(data, buf[:n]...)
		watch.tick()
		switch {
		case err == nil:
		case !errors.Is(err, io.EOF):
			return data, err
		case n == 0:
			return data, nil
		default:
			chunk = chunk[:remoteReadPacket]
		}
	}
	return data, nil
}

// confineManifest drops every entry whose key would not stay under dir. The
// keys easySFTP writes are always plain relative slash paths, so a key that is
// absolute or climbs out was not written by a run of this action; deleting
// what it points at would hand whoever put it there the deploy account's whole
// reach. Dropping is the right degradation: the file it named is simply not
// deleted, and the next successful sync rewrites the manifest from the local
// tree without it. See issue #223.
//
// A key that is not in clean form ("./index.html", "x/../index.html") was not
// written by easySFTP either. Planned files are keyed by their clean path, so
// such a key would read as a file that is gone locally, and the delete sweep
// would remove the real file the same run has just uploaded (issue #386).
func confineManifest(m manifest, dir string, log Logger) manifest {
	var dropped []string
	for rel := range m.Files {
		if _, err := safeJoin(dir, rel); err != nil || path.Clean(rel) != rel {
			dropped = append(dropped, rel)
		}
	}
	if len(dropped) == 0 {
		return m
	}
	sort.Strings(dropped)
	for _, rel := range dropped {
		delete(m.Files, rel)
	}
	log.Warningf("sync manifest in %s has %d entry/entries that point outside the deployment or are not in canonical form (first: %q); ignoring them", dir, len(dropped), dropped[0])
	return m
}

// writeManifest atomically writes the manifest into dir under name.
func writeManifest(client remoteFS, dir, name string, m manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	target := path.Join(dir, name)
	tmp := target + tmpSuffix
	dst, err := client.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := dst.Write(data); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	return renameReplace(client, tmp, target)
}

// pruneEmptyDirs best-effort removes directories left empty by deletions,
// deepest first, walking up to (but not including) base. Each removal runs
// through sess.do: the outcome stays best-effort, but a dropped connection is
// redialed rather than silently failing every remaining removal.
func pruneEmptyDirs(ctx context.Context, cfg *config.Config, sess *session, watch *stallWatchdog, base string, deleted []string, budget *deleteBudget) int {
	seen := map[string]struct{}{}
	var candidates []string
	for _, f := range deleted {
		for dir := path.Dir(f); dir != base && dir != "." && dir != "/"; dir = path.Dir(dir) {
			if _, ok := seen[dir]; ok {
				break
			}
			seen[dir] = struct{}{}
			candidates = append(candidates, dir)
		}
	}
	defer metrics.Phase("prune_dirs")()
	return removeRemoteDirs(ctx, cfg, sess, watch, candidates, budget)
}

// hashFile returns the sha256 hex digest of a local file's contents.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
