package preview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A film or a PDF can be made so that the program drawing it takes all the memory there is: 1.5 MB of film took
// 1.6 GB, 14 KB of PDF 1.4 GB.

// TestMain: started as the program of a test, this binary takes as much memory as it is told, and says so.
func TestMain(m *testing.M) {
	if os.Getenv("KEPT_TEST_TAKES_MEMORY") != "" {
		time.Sleep(100 * time.Millisecond) // the bound is put on it right after its start
		b := make([]byte, 600<<20)
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		os.Stdout.WriteString("took it")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAProgramGetsOnlySoMuchMemory(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bounded on Linux only")
	}
	t.Setenv("KEPT_TEST_TAKES_MEMORY", "1")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := service(t)
	f := opened(t, self)
	s.programMemory = 1 << 50 // the race detector takes a lot by itself
	if got := string(s.run(context.Background(), f, self)); got != "took it" {
		t.Fatalf("with room for it: %q", got)
	}
	s.programMemory = 300 << 20
	if got := s.run(context.Background(), f, self); got != nil {
		t.Fatalf("it took more than it may: %q", got)
	}
}

func TestAFilmLargerThanAnyCamerasIsNotDrawn(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	made := func(name, size string) string {
		p := filepath.Join(t.TempDir(), name)
		if out, err := exec.Command(ffmpeg, "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=gray:s="+size+":r=1,format=gray", "-frames:v", "1", "-c:v", "png", p).CombinedOutput(); err != nil {
			t.Skipf("this ffmpeg cannot make a test film: %v %s", err, out)
		}
		return p
	}
	s := service(t)
	big := made("big.mov", "9000x9000")
	if err := s.Frame(context.Background(), "big-1", "big.mov", "video/quicktime", opened(t, big)); err != ErrNoFrame {
		t.Fatalf("81 million pixels: %v", err)
	}
	eight := made("8k.mov", "7680x4320")
	if err := s.Frame(context.Background(), "eight-1", "8k.mov", "video/quicktime", opened(t, eight)); err != nil {
		t.Fatalf("an 8K film: %v", err)
	}
}

// Each part of ffmpeg starts as many threads as there are cores, and each holds pictures of its own.
func TestFFmpegKeepsToFewThreads(t *testing.T) {
	args := strings.Join(ffmpegArgs("1", "/a.mp4"), " ")
	before, after, _ := strings.Cut(args, " -i ")
	if !strings.Contains(before, "-threads 2") || !strings.Contains(before, "-filter_threads 1") || !strings.Contains(after, "-threads 1") {
		t.Errorf("%s", args)
	}
}

// Many ask for one film's picture at once (a grid, and the viewer over it): the program draws it once.
func TestAFilmIsDrawnOnceHoweverManyAsk(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script")
	}
	ffmpeg := needFFmpeg(t)
	dir := t.TempDir()
	starts, slow := filepath.Join(dir, "starts"), filepath.Join(dir, "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\necho x >> '"+starts+"'\nsleep 0.3\nexec '"+ffmpeg+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := service(t)
	s.framers.Store(&framers{ffmpeg: slow})
	p := filepath.Join(dir, "a.mp4")
	film(t, ffmpeg, p, "mp4")
	// The first to ask leaves at once: another one of them goes on with it.
	leaving, leave := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer leave()
	answers := make(chan error, 12)
	first := opened(t, p)
	go func() { s.Frame(leaving, "same-1", "a.mp4", "video/mp4", first) }()
	time.Sleep(30 * time.Millisecond)
	for range 12 {
		f := opened(t, p)
		go func() { answers <- s.Frame(context.Background(), "same-1", "a.mp4", "video/mp4", f) }()
	}
	for range 12 {
		if err := <-answers; err != nil {
			t.Error(err)
		}
	}
	b, _ := os.ReadFile(starts)
	if n := strings.Count(string(b), "x"); n != 2 {
		t.Errorf("the program was started %d times: once for the one who left, once for all the others", n)
	}
}
