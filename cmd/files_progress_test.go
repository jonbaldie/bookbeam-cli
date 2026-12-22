package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jonbaldie/bookbeam-cli/pkg/client"
	"github.com/jonbaldie/bookbeam-cli/pkg/output"
)

type timedUploadOutput struct {
	bytes.Buffer
	updates []time.Time
}

func (o *timedUploadOutput) Write(p []byte) (int, error) {
	if strings.HasPrefix(string(p), "Transferred ") {
		o.updates = append(o.updates, time.Now())
	}
	return o.Buffer.Write(p)
}

type slowUploadTransport struct{ status int }

func (s slowUploadTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	buf := make([]byte, 16384)
	for {
		_, err := r.Body.Read(buf)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		time.Sleep(110 * time.Millisecond)
	}
	return &http.Response{StatusCode: s.status, Body: io.NopCloser(strings.NewReader(`{"data":{"id":56,"filename":"sample.epub"}}`)), Header: make(http.Header)}, nil
}

func TestUploadProgressAndOutputModes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.epub")
	if err := os.WriteFile(path, make([]byte, 192*1024), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		quiet, json bool
		status      int
	}{
		{"normal", false, false, 200},
		{"quiet", true, false, 200},
		{"json", false, true, 200},
		{"failure", false, false, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out timedUploadOutput
			api := client.New("http://example.test", "test")
			api.HTTPClient = &http.Client{Transport: slowUploadTransport{status: tc.status}}
			a := &app{apiCli: api, printer: &output.Printer{Out: &out, Quiet: tc.quiet, JSON: tc.json}}
			err := runCommand(filesUploadCmd(a), []string{"10", path})
			got := out.String()
			if tc.status == 500 {
				if err == nil || strings.Contains(got, "successfully") {
					t.Fatalf("failure err=%v output=%q", err, got)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !tc.quiet && !tc.json {
				var transferred int64
				start := strings.Index(got, "Transferred ")
				if start < 0 || func() bool {
					_, err := fmt.Sscanf(got[start:], "Transferred %d file bytes to the transport", &transferred)
					return err != nil || transferred <= 0 || transferred > 192*1024
				}() {
					t.Errorf("invalid file-byte progress: %q", got)
				}
				for i := 1; i < len(out.updates); i++ {
					if out.updates[i].Sub(out.updates[i-1]) < time.Second {
						t.Errorf("progress updates less than one second apart: %v", out.updates)
					}
				}
				if tc.status == 200 && start > strings.Index(got, "successfully") {
					t.Errorf("progress after success: %q", got)
				}
			}
			if tc.quiet && got != "" {
				t.Errorf("quiet output: %q", got)
			}
			if tc.json {
				var doc struct {
					Data struct {
						ID int `json:"id"`
					} `json:"data"`
				}
				if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc.Data.ID != 56 {
					t.Errorf("invalid result %q: %v", got, err)
				}
			}
		})
	}
}

func TestUploadEmptyFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"data":{"id":56,"filename":"empty.epub"}}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "empty.epub")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	a := &app{apiCli: client.New(server.URL, "test"), printer: &output.Printer{Out: &out}}
	if err := runCommand(filesUploadCmd(a), []string{"10", path}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Uploaded file #56 (empty.epub) successfully.") {
		t.Fatalf("unexpected output: %q", out.String())
	}
}

type delayedResponseTransport struct {
	delay  time.Duration
	status int
}

func (d delayedResponseTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err
	}
	if d.delay > 0 {
		timer := time.NewTimer(d.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	return &http.Response{
		StatusCode: d.status,
		Body:       io.NopCloser(strings.NewReader(`{"data":{"id":56,"filename":"sample.epub"}}`)),
		Header:     make(http.Header),
	}, nil
}

func parseTransferredLines(output string) ([]int64, error) {
	var counts []int64
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "Transferred ") {
			continue
		}
		var n int64
		if _, err := fmt.Sscanf(line, "Transferred %d file bytes to the transport...", &n); err != nil {
			return nil, fmt.Errorf("malformed progress line %q: %w", line, err)
		}
		counts = append(counts, n)
	}
	return counts, nil
}

func TestUploadFastDrainDelayedResponseProgress(t *testing.T) {
	const fileSize = 180 * 1024
	path := filepath.Join(t.TempDir(), "sample.epub")
	if err := os.WriteFile(path, make([]byte, fileSize), 0600); err != nil {
		t.Fatal(err)
	}
	emptyPath := filepath.Join(t.TempDir(), "empty.epub")
	if err := os.WriteFile(emptyPath, nil, 0600); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name         string
		file         string
		delay        time.Duration
		quiet, json  bool
		status       int
		wantProgress bool
		wantBytes    int64
	}{
		{name: "delayed-normal", file: path, delay: 1500 * time.Millisecond, status: http.StatusOK, wantProgress: true, wantBytes: fileSize},
		{name: "delayed-quiet", file: path, delay: 1300 * time.Millisecond, quiet: true, status: http.StatusOK},
		{name: "delayed-json", file: path, delay: 1300 * time.Millisecond, json: true, status: http.StatusOK},
		{name: "delayed-failure", file: path, delay: 1300 * time.Millisecond, status: http.StatusInternalServerError, wantProgress: true, wantBytes: fileSize},
		{name: "fast-no-progress", file: path, delay: 0, status: http.StatusOK},
		{name: "empty-delayed-no-progress", file: emptyPath, delay: 1200 * time.Millisecond, status: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out timedUploadOutput
			api := client.New("http://example.test", "test")
			api.HTTPClient = &http.Client{Transport: delayedResponseTransport{delay: tc.delay, status: tc.status}}
			a := &app{apiCli: api, printer: &output.Printer{Out: &out, Quiet: tc.quiet, JSON: tc.json}}

			err := runCommand(filesUploadCmd(a), []string{"10", tc.file})
			got := out.String()
			if tc.status >= 400 {
				if err == nil || strings.Contains(got, "successfully") {
					t.Fatalf("failure err=%v output=%q", err, got)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if tc.quiet {
				if got != "" {
					t.Errorf("quiet output = %q, want empty", got)
				}
				return
			}
			if tc.json {
				if strings.Contains(got, "Transferred ") {
					t.Errorf("json output contains progress text: %q", got)
				}
				var doc struct {
					Data struct {
						ID int `json:"id"`
					} `json:"data"`
				}
				if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc.Data.ID != 56 {
					t.Errorf("invalid json result %q: %v", got, err)
				}
				return
			}

			counts, parseErr := parseTransferredLines(got)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
			if !tc.wantProgress {
				if len(counts) != 0 {
					t.Errorf("expected no progress lines, got %v in %q", counts, got)
				}
				return
			}
			if len(counts) == 0 {
				t.Fatalf("expected at least one progress line, got output %q", got)
			}
			for i, n := range counts {
				if n <= 0 || n > tc.wantBytes {
					t.Errorf("progress byte count %d out of (0, %d]", n, tc.wantBytes)
				}
				if i > 0 && n < counts[i-1] {
					t.Errorf("progress not monotonic: %v", counts)
				}
			}
			if counts[len(counts)-1] != tc.wantBytes {
				t.Errorf("final progress = %d, want %d in %q", counts[len(counts)-1], tc.wantBytes, got)
			}
			for i := 1; i < len(out.updates); i++ {
				if out.updates[i].Sub(out.updates[i-1]) < time.Second {
					t.Errorf("progress updates less than one second apart: %v", out.updates)
				}
			}
			if tc.status == http.StatusOK {
				lastProgress := strings.LastIndex(got, "Transferred ")
				successIdx := strings.Index(got, "successfully")
				if successIdx < 0 || lastProgress > successIdx {
					t.Errorf("progress appeared after success: %q", got)
				}
			}
		})
	}
}

func TestUploadDelayedResponseCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.epub")
	if err := os.WriteFile(path, make([]byte, 180*1024), 0600); err != nil {
		t.Fatal(err)
	}
	var out timedUploadOutput
	api := client.New("http://example.test", "test")
	api.HTTPClient = &http.Client{Transport: delayedResponseTransport{delay: 5 * time.Second, status: http.StatusOK}}
	a := &app{apiCli: api, printer: &output.Printer{Out: &out}}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	cmd := filesUploadCmd(a)
	cmd.SetContext(ctx)
	err := cmd.RunE(cmd, []string{"10", path})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context deadline exceeded", err)
	}
	if strings.Contains(out.String(), "successfully") {
		t.Fatalf("cancelled upload printed success: %q", out.String())
	}
}

func TestUploadProgressReporterBoundsAndStop(t *testing.T) {
	const interval = 50 * time.Millisecond
	var mu sync.Mutex
	var emitted []int64
	var times []time.Time
	notified := make(chan int64, 4)
	p := newUploadProgress(interval, func(n int64) {
		mu.Lock()
		emitted = append(emitted, n)
		times = append(times, time.Now())
		mu.Unlock()
		notified <- n
	})

	p.report(100)
	p.report(200)
	select {
	case got := <-notified:
		if got != 200 {
			t.Fatalf("first emit = %d, want 200", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first progress emit")
	}

	p.report(200)
	time.Sleep(interval + 20*time.Millisecond)
	p.report(350)
	select {
	case got := <-notified:
		if got != 350 {
			t.Fatalf("second emit = %d, want 350", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for second progress emit")
	}

	p.report(500)
	p.stop()
	p.report(600)
	p.flush()
	time.Sleep(interval + 20*time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(emitted) != 2 || emitted[0] != 200 || emitted[1] != 350 {
		t.Fatalf("emitted = %v, want [200 350]", emitted)
	}
	if times[1].Sub(times[0]) < interval {
		t.Fatalf("interval between emits = %v, want >= %v", times[1].Sub(times[0]), interval)
	}
}

type gatedOutput struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	seen   chan struct{}
	once   sync.Once
}

func (g *gatedOutput) Write(p []byte) (int, error) {
	g.mu.Lock()
	n, err := g.buf.Write(p)
	g.mu.Unlock()
	if strings.HasPrefix(string(p), "Transferred ") {
		g.once.Do(func() { close(g.seen) })
	}
	return n, err
}

func (g *gatedOutput) String() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.buf.String()
}

type waitUntilProgressTransport struct {
	seen <-chan struct{}
}

func (w waitUntilProgressTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		return nil, err
	}
	select {
	case <-w.seen:
	case <-time.After(3 * time.Second):
		return nil, errors.New("timed out waiting for progress before response")
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"data":{"id":56,"filename":"sample.epub"}}`)),
		Header:     make(http.Header),
	}, nil
}

func TestUploadProgressAppearsBeforeServerResponds(t *testing.T) {
	const fileSize = 180 * 1024
	path := filepath.Join(t.TempDir(), "sample.epub")
	if err := os.WriteFile(path, make([]byte, fileSize), 0600); err != nil {
		t.Fatal(err)
	}
	out := &gatedOutput{seen: make(chan struct{})}
	api := client.New("http://example.test", "test")
	api.HTTPClient = &http.Client{Transport: waitUntilProgressTransport{seen: out.seen}}
	a := &app{apiCli: api, printer: &output.Printer{Out: out}}

	if err := runCommand(filesUploadCmd(a), []string{"10", path}); err != nil {
		t.Fatalf("unexpected error: %v (output=%q)", err, out.String())
	}
	counts, err := parseTransferredLines(out.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) == 0 || counts[len(counts)-1] != fileSize {
		t.Fatalf("counts = %v, want final %d in %q", counts, fileSize, out.String())
	}
}
