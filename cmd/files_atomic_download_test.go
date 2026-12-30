package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jonbaldie/bookbeam-cli/pkg/client"
	"github.com/jonbaldie/bookbeam-cli/pkg/output"
)

func TestFilesDownloadFailurePreservesDestination(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		for _, existing := range []bool{false, true} {
			name := "header"
			if explicit {
				name = "output"
			}
			if existing {
				name += "/existing"
			} else {
				name += "/absent"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				t.Chdir(dir)
				dest := filepath.Join(dir, "keep.epub")
				const original = "complete original book"
				if existing {
					if err := os.WriteFile(dest, []byte(original), 0600); err != nil {
						t.Fatal(err)
					}
				}
				ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Disposition", `attachment; filename="keep.epub"`)
					w.Header().Set("Content-Length", "1000")
					_, _ = w.Write([]byte("partial book"))
				}))
				defer ts.Close()
				var out bytes.Buffer
				a := &app{apiCli: client.New(ts.URL, "test-token"), printer: &output.Printer{Out: &out}}
				cmd := filesDownloadCmd(a)
				if explicit {
					if err := cmd.Flags().Set("output", dest); err != nil {
						t.Fatal(err)
					}
				}
				err := runCommand(cmd, []string{"7", "16"})
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("expected interrupted body, got %v", err)
				}
				data, err := os.ReadFile(dest)
				if existing {
					if err != nil || string(data) != original {
						t.Errorf("existing destination changed: data=%q err=%v", data, err)
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Errorf("failed download left final destination: data=%q err=%v", data, err)
				}
				if strings.Contains(out.String(), "Download complete") {
					t.Errorf("failure reported success: %s", out.String())
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range entries {
					if entry.Name() != "keep.epub" {
						t.Errorf("temporary download was not cleaned up: %s", entry.Name())
					}
				}
			})
		}
	}
}

func TestFilesDownloadRejectsOversizedResponse(t *testing.T) {
	t.Chdir(t.TempDir())
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "67108865")
	}))
	defer ts.Close()
	a, _ := ntdApp(ts.URL, false)
	err := runCommand(filesDownloadCmd(a), []string{"1", "2"})
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestBookDownloadHasDeadline(t *testing.T) {
	t.Chdir(t.TempDir())
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	}))
	defer ts.Close()
	a, _ := ntdApp(ts.URL, false)
	a.apiCli.TransferTimeout = 20 * time.Millisecond
	if err := runCommand(filesDownloadCmd(a), []string{"1", "2"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected transfer deadline, got %v", err)
	}
}
