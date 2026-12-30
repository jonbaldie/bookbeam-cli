package cmd

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jonbaldie/bookbeam-cli/pkg/client"
	"github.com/jonbaldie/bookbeam-cli/pkg/output"
	"github.com/spf13/cobra"
)

type BookFileItem struct {
	ID        int    `json:"id"`
	ProjectID int    `json:"book_project_id"`
	Filename  string `json:"filename"`
	Format    string `json:"file_type"`
	FileSize  int64  `json:"file_size"`
	Downloads int    `json:"downloads_count"`
	CreatedAt string `json:"created_at"`
}

// downloadResult is the --json document for a completed download.
type downloadResult struct {
	ProjectID    int    `json:"project_id"`
	FileID       int    `json:"file_id"`
	Path         string `json:"path"`
	BytesWritten int64  `json:"bytes_written"`
}

func filesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "files",
		Aliases: []string{"file"},
		Short:   "Manage book files (EPUB, MOBI, PDF) attached to projects",
	}
	cmd.AddCommand(filesListCmd(a), filesUploadCmd(a), filesDownloadCmd(a), filesDeleteCmd(a))
	return cmd
}

func filesListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "list <project-id>",
		Short: "List all files attached to a book project",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			projectID, err := resourceID(args[0], "project")
			if err != nil {
				return err
			}
			raw, err := a.apiCli.GetWithContext(cmd.Context(), fmt.Sprintf("/api/v1/projects/%d/files", projectID), nil)
			if err != nil {
				return err
			}

			var response struct {
				Data []BookFileItem `json:"data"`
			}
			doc, err := decodeWithDocument(raw, &response)
			if err != nil {
				return err
			}

			var rows [][]string
			for _, f := range response.Data {
				rows = append(rows, []string{
					strconv.Itoa(f.ID),
					f.Filename,
					strings.ToUpper(f.Format),
					strconv.FormatInt(f.FileSize, 10),
					strconv.Itoa(f.Downloads),
					f.CreatedAt,
				})
			}

			return a.printer.Display(output.View{
				Headers:     []string{"ID", "FILENAME", "FORMAT", "SIZE (BYTES)", "DOWNLOADS", "CREATED"},
				Rows:        rows,
				EmptyNotice: "No files attached to this project.",
				Data:        doc,
			})
		},
	}
}

func filesUploadCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "upload <project-id> <file-path>",
		Short: "Upload a book file (EPUB, MOBI, PDF) to a project",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			projectID, err := resourceID(args[0], "project")
			if err != nil {
				return err
			}
			filePath := args[1]

			stat, err := os.Stat(filePath)
			if err != nil {
				return fmt.Errorf("file not found: %w", err)
			}

			ext := strings.ToLower(filepath.Ext(filePath))
			if ext != ".epub" && ext != ".mobi" && ext != ".pdf" {
				return fmt.Errorf("unsupported file extension '%s'; allowed extensions are .epub, .mobi, .pdf", ext)
			}

			a.printer.Info(fmt.Sprintf("Uploading %s (%d bytes) to project #%d...", filepath.Base(filePath), stat.Size(), projectID))

			progress := newUploadProgress(time.Second, func(bytes int64) {
				a.printer.Info(fmt.Sprintf("Transferred %d file bytes to the transport...", bytes))
			})
			defer progress.stop()

			raw, err := client.PostMultipartWithProgress(a.apiCli, cmd.Context(), fmt.Sprintf("/api/v1/projects/%d/files", projectID), nil, "file", filePath, progress.report)
			progress.stop()
			if err != nil {
				return err
			}

			var response struct {
				Data BookFileItem `json:"data"`
			}
			doc, err := decodeWithDocument(raw, &response)
			if err != nil {
				return err
			}
			created := response.Data
			return a.printer.Success(doc, fmt.Sprintf("✓ Uploaded file #%d (%s) successfully.", created.ID, created.Filename))
		},
	}
}

type uploadProgress struct {
	mu       sync.Mutex
	interval time.Duration
	emit     func(int64)
	latest   int64
	printed  int64
	nextAt   time.Time
	timer    *time.Timer
	stopped  bool
}

func newUploadProgress(interval time.Duration, emit func(int64)) *uploadProgress {
	return &uploadProgress{
		interval: interval,
		emit:     emit,
		nextAt:   time.Now().Add(interval),
	}
}

func (p *uploadProgress) report(bytes int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	p.latest = bytes
	p.tryEmitLocked()
}

func (p *uploadProgress) flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return
	}
	p.timer = nil
	p.tryEmitLocked()
}

func (p *uploadProgress) tryEmitLocked() {
	if p.latest <= p.printed {
		return
	}
	if wait := time.Until(p.nextAt); wait > 0 {
		if p.timer == nil {
			p.timer = time.AfterFunc(wait, p.flush)
		}
		return
	}
	p.emit(p.latest)
	p.printed = p.latest
	p.nextAt = time.Now().Add(p.interval)
}

func (p *uploadProgress) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopped = true
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

const maxBookBytes = 64 << 20

func filesDownloadCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "download <project-id> <file-id>",
		Short: "Download a book file to your local disk",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			projectID, fileID, err := projectAndChildIDs(args, "file")
			if err != nil {
				return err
			}
			outputFlag, _ := cmd.Flags().GetString("output")

			timeout := a.apiCli.TransferTimeout
			if timeout <= 0 || timeout > 30*time.Minute {
				timeout = 30 * time.Minute
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			resp, err := a.apiCli.RequestWithContext(ctx, http.MethodGet, fmt.Sprintf("/api/v1/projects/%d/files/%d/download", projectID, fileID), nil, "")
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.ContentLength > maxBookBytes {
				return fmt.Errorf("%w (book limit %d MiB)", client.ErrResponseTooLarge, maxBookBytes>>20)
			}

			destPath := resolveDownloadDestination(outputFlag, resp.Header.Get("Content-Disposition"), projectID, fileID)

			a.printer.Info(fmt.Sprintf("Downloading file to %s...", destPath))

			n, err := saveDownload(destPath, resp.Body, outputFlag != "")
			if err != nil {
				return err
			}

			result := downloadResult{ProjectID: projectID, FileID: fileID, Path: destPath, BytesWritten: n}
			return a.printer.Success(result, fmt.Sprintf("✓ Download complete (%d bytes written to %s).", n, destPath))
		},
	}
	cmd.Flags().StringP("output", "o", "", "Destination file path (replaces an existing file)")
	return cmd
}

// Stage the entire response before publishing the book beside it.
func saveDownload(destPath string, body io.Reader, replace bool) (int64, error) {
	file, err := os.CreateTemp(filepath.Dir(destPath), ".bookbeam-download-*")
	if err != nil {
		return 0, fmt.Errorf("failed to create destination file: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()

	n, err := client.CopyBounded(file, body, maxBookBytes)
	if err != nil {
		return 0, fmt.Errorf("failed to write file contents: %w", err)
	}
	if err := file.Close(); err != nil {
		return 0, fmt.Errorf("failed to close downloaded file: %w", err)
	}
	if replace {
		err = os.Rename(file.Name(), destPath)
	} else {
		err = publishNewDownload(file.Name(), destPath, os.Link)
	}
	if err != nil {
		if !replace && os.IsExist(err) {
			return 0, fmt.Errorf("destination exists, use --output to replace it: %w", err)
		}
		return 0, fmt.Errorf("failed to save downloaded file: %w", err)
	}
	return n, nil
}

func publishNewDownload(source, dest string, link func(string, string) error) error {
	if err := link(source, dest); err == nil || os.IsExist(err) {
		return err
	}
	// Some volumes cannot hard-link. Keep the no-replace guarantee even there.
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dest)
	}
	return err
}

func resolveDownloadDestination(outputFlag, dispositionHeader string, projectID, fileID int) string {
	if outputFlag != "" {
		return outputFlag
	}

	if dispositionHeader != "" {
		if filename := extractDispositionFilename(dispositionHeader); filename != "" {
			return filename
		}
	}

	return fmt.Sprintf("project-%d-file-%d", projectID, fileID)
}

func extractDispositionFilename(header string) string {
	// A malformed header yields nil params, so the lookup falls through to "".
	_, params, _ := mime.ParseMediaType(header)
	return sanitizeFilename(params["filename"])
}

func sanitizeFilename(raw string) string {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.ReplaceAll(cleaned, "\\", "/")
	base := strings.TrimSpace(path.Base(cleaned))

	if base == "." || base == ".." || base == "/" {
		return ""
	}

	return base
}

func filesDeleteCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <project-id> <file-id>",
		Short: "Delete a book file from a project",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			projectID, fileID, err := projectAndChildIDs(args, "file")
			if err != nil {
				return err
			}
			force, _ := cmd.Flags().GetBool("force")

			if !a.printer.Proceed(force, fmt.Sprintf("Are you sure you want to delete file #%d from project #%d?", fileID, projectID)) {
				return nil
			}

			raw, err := a.apiCli.DeleteWithContext(cmd.Context(), fmt.Sprintf("/api/v1/projects/%d/files/%d", projectID, fileID))
			if err != nil {
				return err
			}

			return a.printer.Success(responseDocument(raw), fmt.Sprintf("✓ Deleted file #%d from project #%d", fileID, projectID))
		},
	}
	cmd.Flags().BoolP("force", "f", false, "Skip confirmation prompt")
	return cmd
}
