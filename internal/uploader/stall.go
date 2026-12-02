package uploader

import (
	"io"
	"sync/atomic"
	"time"

	"github.com/eiserv/easySFTP/v3/internal/metrics"
)

// stallWatchdog fails a run fast when its active transfers stop making
// progress. Transfers mark themselves active for the duration of each upload
// attempt and tick the watchdog after a remote write round completes. A monitor
// goroutine fires when transfers are active but no tick arrived for the
// configured timeout; firing closes the run's SSH connections, which unblocks
// every SFTP operation stuck on the stalled server with an error, so the run
// fails in minutes with a clear message instead of hanging until the job-level
// timeout.
//
// Closing whole connections (rather than aborting just the stalled file) is
// deliberate: transfers share a connection, and a write blocked on an
// exhausted SSH channel window cannot be interrupted any other way. With a
// connection pool every connection goes, since the watchdog only knows that
// the run as a whole stopped moving bytes: a server that stalls one transfer
// has stalled the run.
type stallWatchdog struct {
	timeout time.Duration
	kill    func() // closes the SSH connection
	log     Logger
	done    chan struct{}

	active atomic.Int64 // transfers currently inside an upload attempt
	ticks  atomic.Int64 // bumped whenever any transfer moves bytes
	fired  atomic.Bool
}

// startStallWatchdog launches the monitor goroutine; stop it with stop().
func startStallWatchdog(timeout time.Duration, kill func(), log Logger) *stallWatchdog {
	w := &stallWatchdog{timeout: timeout, kill: kill, log: log, done: make(chan struct{})}
	go w.monitor()
	return w
}

func (w *stallWatchdog) stop() { close(w.done) }

// begin marks one transfer attempt as active. The tick resets the silence
// clock, so a transfer that hangs in its very first operation (e.g. opening
// the remote file on a stalled server) still gets the full timeout window.
func (w *stallWatchdog) begin() { w.tick(); w.active.Add(1) }
func (w *stallWatchdog) end()   { w.active.Add(-1) }

// tick counts one unit of remote progress. Safe on a nil watchdog, so helpers
// inside multi-operation phases (remote scans, directory creation) can tick
// after every completed round-trip without threading nil checks around: a
// long but healthy phase must not read as silence.
func (w *stallWatchdog) tick() {
	if w != nil {
		w.ticks.Add(1)
	}
}

func (w *stallWatchdog) monitor() {
	interval := w.timeout / 4
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	last := w.ticks.Load()
	lastChange := time.Now()
	for {
		select {
		case <-w.done:
			return
		case <-t.C:
		}
		now := w.ticks.Load()
		if w.active.Load() == 0 || now != last {
			last = now
			lastChange = time.Now()
			continue
		}
		if time.Since(lastChange) >= w.timeout {
			w.fired.Store(true)
			metrics.Count("stalls", 1)
			w.log.Warningf("no transfer progress for %s; closing the connection so the run fails fast (stall-timeout)", w.timeout)
			w.kill()
			return
		}
	}
}

// writeProgress wraps the source with a one-read lag. pkg/sftp's write path
// hands each 32 KiB packet to a worker over an unbuffered channel, and a
// worker takes the next packet only after the acknowledgement of the one it
// is holding, so a read of packet m can happen at most once packet m-C-1 has
// been acknowledged (C = the pipeline depth): after the first window, reads
// are gated on acknowledgements, with a lead of at most C+1 packets. Ticking
// on those reads therefore still records server-side progress, never just
// local disk speed: a stalled server stops the reads one window later than
// it stopped the acks, and the watchdog fires one window later than it would
// have in the sequential era (issue #276 is the era change). The tick still
// means "the server acknowledged work", not "the local disk produced bytes".
func (w *stallWatchdog) writeProgress(r io.Reader) io.Reader {
	return &writeProgressReader{w: w, r: r}
}

type writeProgressReader struct {
	w       *stallWatchdog
	r       io.Reader
	pending bool
}

func (r *writeProgressReader) Read(p []byte) (int, error) {
	if r.pending {
		r.w.tick()
	}
	n, err := r.r.Read(p)
	r.pending = n > 0
	return n, err
}
