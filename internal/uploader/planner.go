package uploader

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/eiserv/easySFTP/v3/internal/config"
)

// fileItem is a single planned file transfer.
type fileItem struct {
	localPath  string // absolute or workspace-relative OS path
	remotePath string // slash-separated remote path
	rel        string // slash path relative to the remote base (manifest key)
	size       int64
	mtime      int64 // local modification time, unix nanoseconds
	mode       fs.FileMode
	hash       string // sha256 hex of the local content; only set for the sync strategy
}

// plan is the complete set of transfers for one upload pair.
type plan struct {
	pair       config.UploadPair
	strategy   config.Strategy
	files      []fileItem
	remoteDirs []string // directories to create, sorted parents-first
	// nonRegular lists the relative paths of the symlinks, sockets etc. the
	// walk skipped, so sync can tell a file that turned into one from a file
	// that was deleted (issue #315).
	nonRegular []string
	// matcher is the ignore matcher the plan was built with, kept so sync can
	// ask whether a path it no longer plans is excluded rather than gone
	// (issue #315). Nil for a plan built without patterns.
	matcher *gitignoreMatcher
}

// stillLocal reports whether rel, a path this plan does not upload, is left
// out on purpose rather than gone from the local tree: an ignore pattern
// excludes it, or it exists as a symlink, socket or other non-regular file.
// Sync leaves such a file on the server instead of deleting it (issue #315),
// the way rsync --delete protects excluded receiver files.
func (p plan) stillLocal(rel string) bool {
	if p.matcher != nil {
		if excluded, _ := p.matcher.matchesHow(rel, false); excluded {
			return true
		}
	}
	return slices.Contains(p.nonRegular, rel)
}

// hasNegation reports whether any ignore line is a "!" re-include. Directory
// pruning is disabled in that case: a pruned directory can never have files
// below it re-included, so pruning only runs when no pattern could do that.
func hasNegation(lines []string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, "!") {
			return true
		}
	}
	return false
}

// planOptions carries the ignore/walk-shaping inputs buildPlan needs beyond
// the pair and strategy it is planning: the matcher and its two derived knobs
// (pruneDirs, verbose) plus the effective manifest name. Grouping them keeps
// buildPlan's signature short and, in particular, takes the easy-to-transpose
// bool and nil-able Logger out of the positional argument list (they are named
// fields here instead).
//
//   - pruneDirs: when set, a directory that itself matches the ignore patterns
//     is skipped entirely instead of descended into, so an ignored
//     node_modules/ with hundreds of thousands of entries costs one match
//     instead of a full walk. Callers must clear it when the patterns contain
//     "!" re-includes, which could re-include files below an otherwise ignored
//     directory.
//   - verbose: when non-nil, gets one line per ignore decision (which pattern
//     excluded which file or directory), the detail needed to debug patterns.
//   - manifestName: the effective sync manifest file name; a local file by that
//     name is never uploaded, so a target's own manifest can't be clobbered.
type planOptions struct {
	matcher      *gitignoreMatcher
	pruneDirs    bool
	verbose      Logger
	manifestName string
}

// buildPlan walks the local side of an upload pair and computes the remote
// file and directory layout, honoring the ignore patterns. It does not touch
// the network, so config/path errors surface before a connection is made.
// Content hashing for the sync strategy happens later, once connected: see
// executeSync.
func buildPlan(pair config.UploadPair, strategy config.Strategy, opts planOptions) (plan, error) {
	matcher, verbose := opts.matcher, opts.verbose
	p := plan{pair: pair, strategy: strategy, matcher: matcher}
	remoteBase := normalizeRemote(pair.Remote)

	info, err := os.Stat(pair.Local)
	if err != nil {
		return p, fmt.Errorf("local path %q: %w", pair.Local, err)
	}

	// sync and clean reconcile a directory tree; they are meaningless for a
	// single file and would delete the wrong things, so reject that up front.
	if !info.IsDir() && strategy != config.StrategyOverlay {
		return p, fmt.Errorf("mode %q requires a directory, but local path %q is a single file (use the overlay mode)", strategy, pair.Local)
	}

	// A single file maps directly onto the remote path. A trailing slash on
	// the remote side means "into this directory", and so does a trailing
	// backslash: every other remote path comparison reads "\" as "/" (see
	// normalizeRemote), so "C:\www\" names a directory exactly like "C:/www/"
	// (issue #358).
	if !info.IsDir() {
		remotePath := remoteBase
		if strings.HasSuffix(pair.Remote, "/") || strings.HasSuffix(pair.Remote, `\`) || remoteBase == "." {
			remotePath = path.Join(remoteBase, filepath.Base(pair.Local))
		}
		if matched, pat := matcher.matchesHow(filepath.Base(pair.Local), false); matched {
			if verbose != nil {
				verbose.Infof("skip %s (ignore pattern %q)", filepath.Base(pair.Local), pat.Line)
			}
			return p, nil
		}
		p.files = append(p.files, fileItem{
			localPath:  pair.Local,
			remotePath: remotePath,
			rel:        filepath.Base(pair.Local),
			size:       info.Size(),
			mtime:      info.ModTime().UnixNano(),
			mode:       info.Mode(),
		})
		p.remoteDirs = parentDirs(remotePath)
		return p, nil
	}

	// The source may itself be a symlink or a junction to a directory (nix
	// result, bazel-bin, a junction on a Windows runner). os.Stat above
	// resolved it and saw a directory, but WalkDir starts from os.Lstat and
	// would see only the link: the callback runs once, the plan stays empty,
	// and clean/sync then reconcile an empty tree - wiping the target while
	// uploading nothing. Resolve the root once and walk the real directory;
	// relative paths are computed from the walked root, so the deployed
	// layout is the target directory's, and pair.Local stays the path for
	// log lines.
	walkRoot := pair.Local
	// Only trust EvalSymlinks when the entry is a real symlink. On Windows
	// it also normalizes 8.3 short names to the long path, so a junction
	// reached through a short name yields a *different string* without
	// resolving anything; acting on that would point the walk back at the
	// junction itself and leave the plan empty - the exact bug this fix
	// exists to close. Junctions are detected and resolved below instead.
	if ls, lerr := os.Lstat(pair.Local); lerr == nil && ls.Mode()&fs.ModeSymlink != 0 {
		if resolved, rerr := filepath.EvalSymlinks(pair.Local); rerr == nil && resolved != pair.Local {
			if verbose != nil {
				verbose.Infof("source %s is a link to %s; walking the target directory", pair.Local, resolved)
			}
			walkRoot = resolved
		}
	}
	// Windows junctions: os.Stat follows them but WalkDir refuses to
	// descend, and EvalSymlinks does not resolve them at all - including
	// when it just resolved a symlink that points at a junction, in which
	// case the walked root lands on the junction and the plan comes back
	// empty again. Loop the reparse-point resolution until the root stops
	// moving: each pass opens the final path of the current root, the
	// same resolution os.Stat performs. A failure fails the run, because
	// silently walking the junction instead would reproduce the empty
	// plan, which for clean and sync deletes the target's contents on a
	// green run.
	for isWindowsJunction(walkRoot) {
		resolved, rerr := resolveWindowsJunction(walkRoot)
		if rerr != nil {
			return p, fmt.Errorf("local path %s is a junction but its target could not be resolved: %w", walkRoot, rerr)
		}
		if resolved == walkRoot {
			break
		}
		if verbose != nil {
			verbose.Infof("source %s is a junction to %s; walking the target directory", walkRoot, resolved)
		}
		walkRoot = resolved
	}

	err = filepath.WalkDir(walkRoot, func(fpath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(walkRoot, fpath)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			// isDir tells trailing-slash patterns ("dist/") this is a directory.
			if opts.pruneDirs && rel != "." {
				if matched, pat := matcher.matchesHow(rel, true); matched {
					if verbose != nil {
						verbose.Infof("skip %s/ and everything below it (ignore pattern %q)", rel, pat.Line)
					}
					return filepath.SkipDir
				}
			}
			return nil
		}
		if rel == opts.manifestName {
			return nil
		}
		if matched, pat := matcher.matchesHow(rel, false); matched {
			if verbose != nil {
				verbose.Infof("skip %s (ignore pattern %q)", rel, pat.Line)
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			// Symlinks, sockets etc. are skipped; SFTP uploads regular files.
			p.nonRegular = append(p.nonRegular, rel)
			return nil
		}
		item := fileItem{
			localPath:  fpath,
			remotePath: path.Join(remoteBase, rel),
			rel:        rel,
			size:       fi.Size(),
			mtime:      fi.ModTime().UnixNano(),
			mode:       fi.Mode(),
		}
		p.files = append(p.files, item)
		return nil
	})
	if err != nil {
		return p, fmt.Errorf("walking local path %q: %w", pair.Local, err)
	}

	p.remoteDirs = dirsForFiles(p.files)
	return p, nil
}

// normalizedMTimeCutoff is the newest modification time, in unix nanoseconds,
// that hashPlanFiles treats as normalized rather than real:
// 2000-01-01T00:00:00Z. It also covers the 0 that marks an entry with no
// usable mtime (v1 and v2 manifests, see readManifest).
var normalizedMTimeCutoff = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano()

// dirsForFiles returns the set of ancestor directories of the given files,
// sorted so parents come before their children (creation order is safe).
func dirsForFiles(files []fileItem) []string {
	dirSet := map[string]struct{}{}
	for _, f := range files {
		for _, dir := range parentDirs(f.remotePath) {
			dirSet[dir] = struct{}{}
		}
	}
	dirs := make([]string, 0, len(dirSet))
	for dir := range dirSet {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	return dirs
}

// hashPlanFiles fills in each file's sha256 content hash, hashing through a
// worker pool bounded to concurrency workers so a large tree uses the runner's
// CPU instead of being read and hashed one file at a time. It is used only by
// the sync strategy, whose changed-file detection compares content hashes.
//
// cached is the previous sync's manifest entries, keyed by relative path. When
// a file's size and mtime (nanosecond resolution, see fileItem.mtime) still
// match its cached entry, its hash is reused instead of re-reading the file
// (the same fast path rsync's "quick check" uses). A cached entry with mtime 0
// never matches; readManifest hands over v1 entries (no mtime recorded) and
// v2 entries (whole-second mtimes, not comparable to the nanosecond values
// recorded now) that way, so upgrading from an older manifest costs one full
// re-hash and nothing more.
//
// A file whose mtime is at or before normalizedMTimeCutoff is always re-hashed
// too. Such a timestamp is not a modification time but a normalized one (Nix
// store paths carry mtime 1, ZIP and wheel tooling the 1980 DOS epoch,
// rules_pkg's portable_mtime 2000-01-01), and in a tree like that the size is
// the only thing left for the quick check to compare: a same-size edit, a
// version string going from 1.2.3 to 1.2.4, would reuse the stale hash on
// every run and never deploy (issue #323). Real build caches have real
// timestamps, so this costs them nothing.
func hashPlanFiles(ctx context.Context, files []fileItem, concurrency int, cached map[string]manifestEntry) error {
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for i := range files {
		g.Go(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry, ok := cached[files[i].rel]; ok && entry.MTime > normalizedMTimeCutoff &&
				entry.Size == files[i].size && entry.MTime == files[i].mtime {
				files[i].hash = entry.Hash
				return nil
			}
			hash, err := hashFile(files[i].localPath)
			if err != nil {
				return err
			}
			files[i].hash = hash
			return nil
		})
	}
	return g.Wait()
}

// effectiveStrategy resolves the strategy for a pair, defaulting to overlay for
// callers that construct a Config directly.
func effectiveStrategy(pair config.UploadPair) config.Strategy {
	if pair.Strategy != "" {
		return pair.Strategy
	}
	return config.StrategyOverlay
}
