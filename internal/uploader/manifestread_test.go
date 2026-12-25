package uploader

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/pkg/sftp"

	"github.com/eiserv/easySFTP/v3/pkg/sftptest"
)

// readCountingFS counts the Read calls made on the files it opens. Each one is
// at least a round-trip that starts only after the previous one returned, so
// the count is the latency a sequential reader pays (issue #381).
type readCountingFS struct {
	remoteFS
	reads *int
}

type readCountingFile struct {
	remoteFile
	reads *int
}

func (c readCountingFS) OpenFile(p string, flags int) (remoteFile, error) {
	f, err := c.remoteFS.OpenFile(p, flags)
	if err != nil {
		return nil, err
	}
	return readCountingFile{f, c.reads}, nil
}

func (c readCountingFile) Read(p []byte) (int, error) {
	*c.reads++
	return c.remoteFile.Read(p)
}

// manifestOf returns a manifest with n entries of realistic size.
func manifestOf(n int) manifest {
	mode := uint32(0o644)
	m := manifest{Version: manifestVersion, Files: make(map[string]manifestEntry, n)}
	for i := range n {
		m.Files[fmt.Sprintf("assets/dir%03d/file-%05d.js", i%50, i)] = manifestEntry{
			Hash: strings.Repeat("a", 64), Size: 4096, MTime: 1766000000000000000 + int64(i), Mode: &mode,
		}
	}
	return m
}

// TestReadManifestIsPipelined pins the number of sequential reads a manifest
// costs: one per 512 KiB, plus the one that confirms the end. io.ReadAll took
// 14 for 500 files and 22 for 10,000.
func TestReadManifestIsPipelined(t *testing.T) {
	for _, tc := range []struct{ files, maxReads int }{
		{1, 2},
		{500, 2},   // about 98 KiB
		{10000, 5}, // about 1.9 MiB
	} {
		t.Run(fmt.Sprintf("%d files", tc.files), func(t *testing.T) {
			srv := sftptest.Start(t)
			client := sftpFS{srv.Client(t)}
			if err := client.MkdirAll("/www"); err != nil {
				t.Fatal(err)
			}
			want := manifestOf(tc.files)
			if err := writeManifest(client, "/www", manifestName, want); err != nil {
				t.Fatal(err)
			}
			reads := 0
			watch := &stallWatchdog{}
			got, err := readManifest(readCountingFS{client, &reads}, "/www", manifestName, watch, testLogger{t})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Files) != tc.files {
				t.Errorf("read %d entries, want %d", len(got.Files), tc.files)
			}
			if reads > tc.maxReads {
				t.Errorf("reading the manifest took %d sequential reads, want at most %d", reads, tc.maxReads)
			}
			// A manifest that takes a while on a slow line is progress, not
			// silence.
			if ticks := watch.ticks.Load(); ticks != int64(reads) {
				t.Errorf("the stall watchdog saw %d ticks for %d reads", ticks, reads)
			}
		})
	}
}

// shortReads answers every read with at most n bytes, like a server whose
// maximum read size is below the 32 KiB pkg/sftp asks for.
type shortReads struct {
	inner sftp.FileReader
	n     int
}

func (s shortReads) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	ra, err := s.inner.Fileread(r)
	if err != nil {
		return nil, err
	}
	return shortReaderAt{ra, s.n}, nil
}

type shortReaderAt struct {
	inner io.ReaderAt
	n     int
}

func (s shortReaderAt) ReadAt(p []byte, off int64) (int, error) {
	return s.inner.ReadAt(p[:min(len(p), s.n)], off)
}

// pkg/sftp reads a short answer inside a pipelined Read as the end of the
// file. readRemoteFile must not believe it: a truncated manifest is a corrupt
// one, and the sync would upload everything and delete nothing.
func TestReadManifestSurvivesAServerWithShortReads(t *testing.T) {
	srv := sftptest.Start(t, sftptest.WithHandlers(func(h sftp.Handlers) sftp.Handlers {
		h.FileGet = shortReads{h.FileGet, 10000}
		return h
	}))
	client := sftpFS{srv.Client(t)}
	if err := client.MkdirAll("/www"); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(client, "/www", manifestName, manifestOf(2000)); err != nil {
		t.Fatal(err)
	}
	log := &recordingLogger{testLogger: testLogger{t}}
	got, err := readManifest(client, "/www", manifestName, nil, log)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2000 || len(log.warnings) != 0 {
		t.Errorf("read %d of 2000 entries, warnings %q", len(got.Files), log.warnings)
	}
}

func TestReadRemoteFileLimitAndErrors(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789"), 200000) // 2 MB, several chunks
	for _, limit := range []int64{0, 1, remoteReadPacket, remoteReadChunk, remoteReadChunk + 1, int64(len(content)), int64(len(content)) + 1} {
		got, err := readRemoteFile(bytes.NewReader(content), limit, nil)
		if err != nil {
			t.Fatal(err)
		}
		if want := content[:min(limit, int64(len(content)))]; !bytes.Equal(got, want) {
			t.Errorf("limit %d: read %d bytes, want %d", limit, len(got), len(want))
		}
	}
	broken := errors.New("connection lost")
	if _, err := readRemoteFile(io.MultiReader(bytes.NewReader(content[:100]), errReader{broken}), 1000, nil); !errors.Is(err, broken) {
		t.Errorf("a read error must be returned, got %v", err)
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }
