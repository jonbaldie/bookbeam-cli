package cmd

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveDownloadPublishesCompleteFile(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "new"
		if existing {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "book.epub")
			if existing {
				if err := os.WriteFile(dest, []byte("old book"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const content = "complete new book"
			n, err := saveDownload(dest, strings.NewReader(content), true)
			if err != nil || n != int64(len(content)) {
				t.Fatalf("saveDownload = (%d, %v)", n, err)
			}
			data, err := os.ReadFile(dest)
			if err != nil || string(data) != content {
				t.Fatalf("destination = %q, %v", data, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != "book.epub" {
				t.Fatalf("unexpected directory contents: %v, %v", entries, err)
			}
		})
	}
}

func TestSaveDownloadRenameFailureCleansTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "book.epub")
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	// A nonempty directory cannot be replaced by a downloaded file.
	marker := filepath.Join(dest, "keep")
	if err := os.WriteFile(marker, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	n, err := saveDownload(dest, strings.NewReader("new book"), true)
	if err == nil || !strings.HasPrefix(err.Error(), "failed to save downloaded file: ") || n != 0 {
		t.Fatalf("expected rename failure, got (%d, %v)", n, err)
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "original" {
		t.Fatalf("destination changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "book.epub" {
		t.Fatalf("temporary file leaked: %v, %v", entries, err)
	}
}

func TestDownloadRequiresExplicitReplacement(t *testing.T) {
	for _, name := range []string{"book.epub", "project-1-file-2"} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.WriteFile(name, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if name == "book.epub" {
					w.Header().Set("Content-Disposition", "attachment; filename=book.epub")
				}
				_, _ = w.Write([]byte("replacement"))
			}))
			defer server.Close()
			a, _ := ntdApp(server.URL, false)
			if err := runCommand(filesDownloadCmd(a), []string{"1", "2"}); !errors.Is(err, os.ErrExist) {
				t.Errorf("expected collision, got %v", err)
			}
			if got, err := os.ReadFile(name); err != nil || string(got) != "original" {
				t.Fatalf("existing file changed: %q %v", got, err)
			}
			cmd := filesDownloadCmd(a)
			if err := cmd.Flags().Set("output", name); err != nil {
				t.Fatal(err)
			}
			if err := runCommand(cmd, []string{"1", "2"}); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(name); err != nil || string(got) != "replacement" {
				t.Fatalf("explicit output: %q %v", got, err)
			}
		})
	}
}

func TestPublishOnFilesystemWithoutLinks(t *testing.T) {
	dir := t.TempDir()
	source, dest := filepath.Join(dir, "staged"), filepath.Join(dir, "book")
	if err := os.WriteFile(source, []byte("complete"), 0600); err != nil {
		t.Fatal(err)
	}
	unsupported := func(string, string) error { return errors.ErrUnsupported }
	if err := publishNewDownload(source, dest, unsupported); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := publishNewDownload(source, dest, unsupported); !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "complete" {
		t.Fatalf("book = %q, %v", got, err)
	}
	broken := filepath.Join(dir, "broken")
	if err := publishNewDownload(dir, broken, unsupported); err == nil {
		t.Fatal("expected read failure")
	}
	if _, err := os.Stat(broken); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed copy left a file: %v", err)
	}
}
