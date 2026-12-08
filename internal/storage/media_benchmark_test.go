package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"golang.org/x/sys/unix"
	"portfolio/internal/core"
)

const mediaBenchmarkMiB = 1 << 20

type mediaCancelAtEOF struct {
	io.Reader
	cancel func()
}

func (r mediaCancelAtEOF) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		r.cancel()
	}
	return n, err
}

func TestManagedBinaryCancellationBeforePublishCleansStaging(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	upload, cancel := context.WithCancel(ctx)
	defer cancel()
	body := mediaCancelAtEOF{Reader: strings.NewReader("complete body, cancelled before publication"), cancel: cancel}
	if _, err = store.ImportMedia(upload, owner, "cancelled.bin", "", body); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled import was published", err)
	}
	objects := filepath.Join(store.root, owner, "managed", "objects")
	if entries, err := os.ReadDir(objects); err != nil || len(entries) != 0 {
		t.Fatal("cancelled import left staged bytes", len(entries), err)
	}
	var pending int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM media_pending").Scan(&pending); err != nil || pending != 0 {
		t.Fatal("cancelled import left a pending intent", pending, err)
	}
}

func TestManagedBinaryInterruptAndProfileIsolation(t *testing.T) {
	ctx := context.Background()
	store, owner, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	body := bytes.Repeat([]byte{0, 127, 255, 16}, 300000)
	interrupted := io.MultiReader(bytes.NewReader(body), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err = store.ImportMedia(ctx, owner, "isolated.bin", "", interrupted); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal("interrupted import was not rejected", err)
	}
	objects := filepath.Join(store.root, owner, "managed", "objects")
	if entries, err := os.ReadDir(objects); err != nil || len(entries) != 0 {
		t.Fatal("interrupted import left staged bytes", entries, err)
	}
	var pending int
	if err := store.db.QueryRowContext(ctx, "SELECT count(*) FROM media_pending").Scan(&pending); err != nil || pending != 0 {
		t.Fatal("interrupted import left a pending intent", pending, err)
	}
	item, err := store.ImportMedia(ctx, owner, "isolated.bin", "", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	file, meta, err := store.OpenMedia(ctx, owner, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	if err = errors.Join(err, file.Close()); err != nil || meta.ID != item.ID || !bytes.Equal(body, got) {
		t.Fatal("native binary round trip changed the bytes", err)
	}
	if _, err := store.MediaPreview(ctx, owner, item.ID); !errors.Is(err, core.ErrInvalid) {
		t.Fatal("opaque managed bytes were accepted as an image", err)
	}
	other, err := store.Create(ctx, "Isolated profile")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Switch(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if file, _, err := store.OpenMedia(ctx, other.ID, item.ID); file != nil || !errors.Is(err, core.ErrSourceMissing) {
		t.Fatal("a different active profile could locate the managed object", err)
	}
	if file, _, err := store.OpenMedia(ctx, owner, item.ID); file != nil || !errors.Is(err, core.ErrOwnership) {
		t.Fatal("a stale profile could open the object", err)
	}
	if _, err := store.MediaPreview(ctx, other.ID, item.ID); !errors.Is(err, core.ErrSourceMissing) {
		t.Fatal("a different active profile could locate the preview source", err)
	}
}

// Run with PORTFOLIO_MEDIA_BENCHMARK=1, TMPDIR set to the checkout's build/tmp,
// and -benchtime=1x. Each sub-benchmark allocates real, nonsparse bytes.
func BenchmarkMediaRecovery(b *testing.B) {
	if os.Getenv("PORTFOLIO_MEDIA_BENCHMARK") != "1" {
		b.Skip("physical recovery measurement is opt-in")
	}
	for _, mib := range []int64{256, 1024, 4080} {
		b.Run(fmt.Sprintf("%dMiB", mib), func(b *testing.B) {
			if b.N != 1 {
				b.Fatal("use -benchtime=1x for physical recovery measurements")
			}
			b.StopTimer()
			benchmarkMediaRecovery(b, mib*mediaBenchmarkMiB)
		})
	}
}

func benchmarkMediaRecovery(b *testing.B, payload int64) {
	ctx := context.Background()
	tmp, err := filepath.Abs("../../build/tmp")
	if err != nil {
		b.Fatal(err)
	}
	if current := filepath.Clean(os.TempDir()); current != tmp && !strings.HasPrefix(current, tmp+string(os.PathSeparator)) {
		b.Fatalf("benchmark temporary directory must be under %s", tmp)
	}
	root := b.TempDir()
	var stat unix.Statfs_t
	if err = unix.Statfs(root, &stat); err != nil {
		b.Fatal(err)
	}
	if stat.Type == unix.TMPFS_MAGIC || stat.Type == unix.RAMFS_MAGIC {
		b.Fatal("physical recovery benchmark requires disk-backed storage")
	}
	if err = spaceFor(root, 5*payload+128*mediaBenchmarkMiB); err != nil {
		b.Fatal("insufficient space for the archive, staging and retained generations", err)
	}
	if sampleMedia(root).rss <= 0 {
		b.Fatal("cannot read process RSS for the physical recovery benchmark")
	}
	source, owner, err := Open(ctx, filepath.Join(root, "source"))
	if err != nil {
		b.Fatal(err)
	}
	defer source.Close()
	var expected map[string]archiveMember
	measureMediaPhase(b, root, "import", payload, func() error {
		var err error
		expected, err = seedPhysicalMedia(ctx, source, owner, payload)
		return err
	})
	archive, err := os.OpenFile(filepath.Join(root, "profile.zip"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		b.Fatal(err)
	}
	defer archive.Close()
	firstHash := sha256.New()
	measureMediaPhase(b, root, "export", payload, func() error {
		if err := source.ExportProfile(ctx, owner, io.MultiWriter(archive, firstHash)); err != nil {
			return err
		}
		return archive.Sync()
	})
	size, err := archive.Seek(0, io.SeekEnd)
	if err != nil || size <= payload {
		b.Fatal("archive did not contain the full physical payload", size, err)
	}
	b.ReportMetric(float64(size), "archive-B")

	dest, initial, err := Open(ctx, filepath.Join(root, "destination"))
	if err != nil {
		b.Fatal(err)
	}
	defer dest.Close()
	var preview core.RecoveryPreview
	inspect := func(active string) error {
		if _, err := archive.Seek(0, io.SeekStart); err != nil {
			return err
		}
		var err error
		preview, err = dest.InspectProfile(ctx, active, archive)
		return err
	}
	measureMediaPhase(b, root, "inspect", size, func() error { return inspect(initial) })
	if preview.ProfileID != owner || preview.Installed {
		b.Fatal("unexpected first restore identity", preview)
	}
	measureMediaPhase(b, root, "restore", size, func() error { return dest.RestoreProfile(ctx, initial, preview.Ticket, "") })
	if _, err = dest.Read(ctx, initial); err != nil {
		b.Fatal("restore changed the active destination profile", err)
	}
	profile, err := dest.Switch(ctx, owner)
	if err != nil {
		b.Fatal(err)
	}
	verifyPhysicalMedia(b, dest, owner, expected)
	const changedName = "Retained benchmark generation"
	if _, err = dest.Rename(ctx, owner, changedName, profile.Revision); err != nil {
		b.Fatal(err)
	}
	measureMediaPhase(b, root, "replacement-inspect", size, func() error { return inspect(owner) })
	if !preview.Installed {
		b.Fatal("installed profile was absent from replacement preview")
	}
	measureMediaPhase(b, root, "replacement", size, func() error { return dest.RestoreProfile(ctx, owner, preview.Ticket, preview.Name) })
	var rollback *core.RecoveryPreview
	measureMediaPhase(b, root, "rollback-inspect", size, func() error {
		var err error
		rollback, err = dest.RollbackInfo(ctx, owner)
		return err
	})
	if rollback == nil || rollback.Name != changedName || rollback.ProfileID != owner {
		b.Fatal("wrong retained generation", rollback)
	}
	measureMediaPhase(b, root, "rollback", size, func() error { return dest.RestoreProfile(ctx, owner, rollback.Ticket, rollback.Name) })
	rolledBack, err := dest.Read(ctx, owner)
	if err != nil || rolledBack.Name != changedName {
		b.Fatal("rollback did not restore the outgoing profile", rolledBack, err)
	}
	verifyPhysicalMedia(b, dest, owner, expected)
	if _, err = archive.Seek(0, io.SeekStart); err != nil {
		b.Fatal(err)
	}
	lastHash := sha256.New()
	if n, err := io.Copy(lastHash, archive); err != nil || n != size || !bytes.Equal(firstHash.Sum(nil), lastHash.Sum(nil)) {
		b.Fatal("archive changed during recovery", n, err)
	}
	b.Logf("verified %d object digests after restore and rollback; archive sha256=%x", len(expected), lastHash.Sum(nil))
	if payload+16*mediaBenchmarkMiB == archiveCapacity {
		if _, err = seedPhysicalMedia(ctx, source, owner, 16*mediaBenchmarkMiB); err != nil {
			b.Fatal(err)
		}
		if err = source.ExportProfile(ctx, owner, io.Discard); !errors.Is(err, core.ErrCapacity) {
			b.Fatal("over-limit physical inventory was not rejected before export", err)
		}
	}
	var usage unix.Rusage
	if err = unix.Getrusage(unix.RUSAGE_SELF, &usage); err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(usage.Maxrss)/1024, "process-peak-RSS-MiB")
}

// The native importer allocates each ID and writes deterministic test bytes to
// disk. Exercise the production storage path independently of the HTTP layer.
func seedPhysicalMedia(ctx context.Context, store *Store, owner string, total int64) (map[string]archiveMember, error) {
	random := rand.NewChaCha8([32]byte{7})
	manifest := make(map[string]archiveMember)
	for left := total; left > 0; {
		size := min(left, 16*mediaBenchmarkMiB)
		digest := sha256.New()
		body := io.TeeReader(io.LimitReader(random, size), digest)
		item, err := store.ImportMedia(ctx, owner, "benchmark-"+newID()+".bin", "", body)
		if err != nil {
			return nil, err
		}
		hash := fmt.Sprintf("%x", digest.Sum(nil))
		if item.ID == "" || item.Size != size || item.Hash != hash {
			return nil, fmt.Errorf("native import did not preserve size and digest for %s", item.ID)
		}
		manifest[item.ID] = archiveMember{Size: size, Hash: hash}
		left -= size
	}
	return manifest, nil
}

func verifyPhysicalMedia(b *testing.B, store *Store, owner string, manifest map[string]archiveMember) {
	b.Helper()
	metadata, err := objectMetadata(context.Background(), store.db)
	if err != nil || len(metadata) != len(manifest) {
		b.Fatal("managed object inventory changed", err)
	}
	buf := make([]byte, 256<<10)
	for id, expected := range manifest {
		if metadata[id] != expected {
			b.Fatal("managed object identity or metadata changed", id)
		}
		file, err := os.Open(filepath.Join(store.root, owner, "managed", "objects", id))
		if err != nil {
			b.Fatal(err)
		}
		hash := sha256.New()
		bytes, err := io.CopyBuffer(hash, file, buf)
		if err = errors.Join(err, file.Close()); err != nil || bytes != expected.Size || fmt.Sprintf("%x", hash.Sum(nil)) != expected.Hash {
			b.Fatal("managed object changed", id, err)
		}
	}
}

type mediaSample struct{ disk, rss int64 }

func measureMediaPhase(b *testing.B, root, phase string, size int64, work func() error) {
	b.Helper()
	before := sampleMedia(root)
	stop := make(chan struct{})
	result := make(chan mediaSample, 1)
	go func() {
		peak := before
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				result <- peak
				return
			case <-ticker.C:
				now := sampleMedia(root)
				peak = mediaSample{max(now.disk, peak.disk), max(now.rss, peak.rss)}
			}
		}
	}()
	started := time.Now()
	err := work()
	elapsed := time.Since(started)
	close(stop)
	peak, last := <-result, sampleMedia(root)
	if err != nil {
		b.Fatalf("%s: %v", phase, err)
	}
	b.ReportMetric(elapsed.Seconds()*1000, phase+"-ms")
	b.ReportMetric(float64(size)/mediaBenchmarkMiB/elapsed.Seconds(), phase+"-payload-MiB/s")
	b.ReportMetric(float64(max(peak.disk, last.disk))/mediaBenchmarkMiB, phase+"-disk-MiB")
	b.ReportMetric(float64(max(peak.rss, last.rss))/mediaBenchmarkMiB, phase+"-RSS-MiB")
}

func sampleMedia(root string) (result mediaSample) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return nil
		}
		var info unix.Stat_t
		if unix.Lstat(path, &info) == nil {
			result.disk += info.Blocks * 512
		}
		return nil
	})
	status, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(status), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			if fields := strings.Fields(rest); len(fields) > 0 {
				kib, _ := strconv.ParseInt(fields[0], 10, 64)
				result.rss = kib * 1024
			}
			break
		}
	}
	return result
}

// Use a consumer-independent fixture supplied explicitly by the benchmark runner.
func BenchmarkImagePreviewReuse(b *testing.B) {
	path := os.Getenv("PORTFOLIO_IMAGE_BENCHMARK")
	if path == "" {
		b.Skip("provide a representative still image")
	}
	file, err := os.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer file.Close()
	ctx := context.Background()
	store, owner, err := Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	src, err := store.ImportMedia(ctx, owner, "benchmark.webp", "", file)
	if err != nil {
		b.Fatal(err)
	}
	for _, cached := range []bool{false, true} {
		b.Run(map[bool]string{false: "decode", true: "reuse"}[cached], func(b *testing.B) {
			_, err := store.MediaPreview(ctx, owner, src.ID)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if !cached {
					store.previews = nil
				}
				if _, err := store.MediaPreview(ctx, owner, src.ID); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
