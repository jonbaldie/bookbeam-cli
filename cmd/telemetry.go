package cmd

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/jonbaldie/bookbeam-cli/pkg/output"
	"github.com/spf13/cobra"
)

// maxLogsPerPage is the largest per_page value GET /api/v1/logs accepts.
const maxLogsPerPage = 100

// ActivityLogItem is one telemetry event; signup events carry no filename.
type ActivityLogItem struct {
	ID             int    `json:"id"`
	Type           string `json:"type"`
	OccurredAt     string `json:"occurred_at"`
	ReaderEmail    string `json:"reader_email"`
	BookTitle      string `json:"book_title"`
	Filename       string `json:"filename"`
	SignupLinkSlug string `json:"signup_link_slug"`
}

// ActivityLogPage is the paginator GET /api/v1/logs wraps its events in.
type ActivityLogPage struct {
	Data        []ActivityLogItem `json:"data"`
	CurrentPage int               `json:"current_page"`
	LastPage    int               `json:"last_page"`
	Total       int               `json:"total"`
}

type DashboardMetricsResponse struct {
	TotalProjects  int `json:"total_projects"`
	TotalFiles     int `json:"total_files"`
	TotalDownloads int `json:"total_downloads"`
	TotalViews     int `json:"total_views"`
}

func logsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "View chronological telemetry activity logs",
		RunE: func(cmd *cobra.Command, args []string) error {
			query := url.Values{}
			limit, _ := cmd.Flags().GetInt("limit")
			if limit < 1 {
				return fmt.Errorf("invalid limit %d: must be at least 1", limit)
			}
			pageNum, _ := cmd.Flags().GetInt("page")
			event, _ := cmd.Flags().GetString("event")
			if pageNum > 0 {
				query.Set("page", strconv.Itoa(pageNum))
			}
			query.Set("per_page", strconv.Itoa(min(limit, maxLogsPerPage)))

			raw, err := a.apiCli.GetWithContext(cmd.Context(), "/api/v1/logs", query)
			if err != nil {
				return err
			}

			var page ActivityLogPage
			doc, err := decodeWithDocument(raw, &page)
			if err != nil {
				return err
			}

			var rows [][]string
			for _, item := range logsOfType(page.Data, event) {
				rows = append(rows, []string{
					item.OccurredAt,
					item.Type,
					item.ReaderEmail,
					item.BookTitle,
					item.Filename,
				})
			}

			emptyNotice, keepFooter := logsEmptyNotice(page, event, len(rows))

			return a.printer.Display(output.View{
				Headers:     []string{"TIME", "TYPE", "READER", "BOOK", "FILE"},
				Rows:        rows,
				Footer:      logsFooter(page),
				EmptyNotice: emptyNotice,
				KeepFooter:  keepFooter,
				Data:        doc,
			})
		},
	}
	cmd.Flags().Int("page", 1, "Page number")
	cmd.Flags().IntP("limit", "n", 50, "Maximum number of log events to show (capped at 100)")
	cmd.Flags().String("event", "", "Filter table rows by event type (e.g. signup, download); --json stays unfiltered")
	return cmd
}

// logsEmptyNotice distinguishes an empty history from an empty page or filter result.
func logsEmptyNotice(page ActivityLogPage, event string, rowCount int) (string, bool) {
	if page.Total > 0 {
		if page.CurrentPage > page.LastPage || len(page.Data) == 0 {
			return fmt.Sprintf("Page %d is past the last page.", page.CurrentPage), true
		}
		if event != "" && rowCount == 0 {
			return fmt.Sprintf("No activity logs matched event %q on this page.", event), true
		}
	}
	return "No activity logs recorded.", false
}

// logsFooter shows where this page sits, but only when there is more than one
// or the requested page is past the last page.
func logsFooter(page ActivityLogPage) string {
	if page.LastPage <= 1 && page.CurrentPage <= page.LastPage {
		return ""
	}
	return fmt.Sprintf("\nPage %d of %d (total: %d)", page.CurrentPage, page.LastPage, page.Total)
}

// logsOfType keeps the events matching event, which the API has no filter for.
func logsOfType(items []ActivityLogItem, event string) []ActivityLogItem {
	if event == "" {
		return items
	}
	var matched []ActivityLogItem
	for _, item := range items {
		if strings.EqualFold(item.Type, event) {
			matched = append(matched, item)
		}
	}
	return matched
}

func metricsCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "metrics",
		Short: "Display aggregated catalog and reader engagement metrics",
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := a.apiCli.GetWithContext(cmd.Context(), "/api/v1/dashboard/metrics", nil)
			if err != nil {
				return err
			}

			var metrics DashboardMetricsResponse
			doc, err := decodeWithDocument(raw, &metrics)
			if err != nil {
				return err
			}

			return a.printer.Display(output.View{
				Headers: []string{"Metric", "Total"},
				Rows: [][]string{
					{"Total Book Projects", strconv.Itoa(metrics.TotalProjects)},
					{"Total Uploaded Files", strconv.Itoa(metrics.TotalFiles)},
					{"Total Reader Downloads", strconv.Itoa(metrics.TotalDownloads)},
					{"Total Landing Page Views", strconv.Itoa(metrics.TotalViews)},
				},
				Data: doc,
			})
		},
	}
}
