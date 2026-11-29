package mic

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestShortReadsAreLoggedAtMostOnceAMinute(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	shortReads.Lock()
	shortReads.count, shortReads.pending, shortReads.logged = 0, 0, time.Time{}
	shortReads.Unlock()
	every := shortReadEvery
	shortReadEvery = time.Hour
	defer func() { shortReadEvery = every }()

	noteShortRead(692, 1280, 2)
	noteShortRead(100, 1280, 3)
	noteShortRead(200, 1280, 2)
	lines := strings.Count(buf.String(), "capture short read assembled")
	if lines != 1 {
		t.Fatalf("want 1 log line within the minute, got %d:\n%s", lines, buf.String())
	}
	if !strings.Contains(buf.String(), "first_bytes=692") || !strings.Contains(buf.String(), "want_bytes=1280") {
		t.Fatalf("log line lacks the sizes:\n%s", buf.String())
	}
	shortReads.Lock()
	total, pending := shortReads.count, shortReads.pending
	shortReads.Unlock()
	if total != 3 || pending != 2 {
		t.Fatalf("total=%d pending=%d, want 3 and 2", total, pending)
	}
}
