package output

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"unicode"
)

type Printer struct {
	JSON  bool
	Quiet bool
	Out   io.Writer
	In    io.Reader // answers to Proceed's prompt
}

func New(jsonOutput, quiet bool) *Printer {
	return &Printer{
		JSON:  jsonOutput,
		Quiet: quiet,
		Out:   os.Stdout,
		In:    os.Stdin,
	}
}

// View is one command result: a table for people and a JSON document for scripts.
type View struct {
	Title       string // info line above a non-empty table
	Headers     []string
	Rows        [][]string
	Footer      string // info line below a non-empty table, e.g. pagination
	EmptyNotice string // info line shown instead of a table without rows
	Data        any    // encoded as JSON under --json, with sensitive fields masked
	KeepFooter  bool   // preserve Footer when Rows is empty (e.g. past-the-end page or filtered view)
}

// Display prints v as JSON under --json, otherwise as a table framed by its info lines.
func (p *Printer) Display(v View) error {
	if p.JSON {
		return p.encode(v.Data)
	}
	if len(v.Rows) == 0 {
		p.Info(v.EmptyNotice)
		if v.KeepFooter && v.Footer != "" {
			p.footer(v.Footer)
		}
		return nil
	}

	if v.Title != "" {
		p.Info(v.Title)
	}
	w := tabwriter.NewWriter(p.Out, 0, 0, 3, ' ', 0)
	writeRow(w, v.Headers)
	for _, row := range v.Rows {
		writeRow(w, row)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if v.Footer != "" {
		p.footer(v.Footer)
	}
	return nil
}

// Success reports a completed action: data under --json, otherwise msg on the info channel.
func (p *Printer) Success(data any, msg string) error {
	if p.JSON {
		return p.encode(data)
	}
	p.Info(msg)
	return nil
}

// Launch reports like Success, then runs open only for a person: --json callers are scripts.
func (p *Printer) Launch(data any, msg string, open func()) error {
	if err := p.Success(data, msg); err != nil || p.JSON {
		return err
	}
	open()
	return nil
}

// Proceed reports whether a destructive action may run: forced, a script (--json),
// or a person who answers y/yes to question. A person's refusal reports Cancelled.
func (p *Printer) Proceed(force bool, question string) bool {
	if force || p.JSON {
		return true
	}
	fmt.Fprintf(p.Out, "%s (y/N): ", TerminalText(question))
	scanner := bufio.NewScanner(p.In)
	scanner.Scan()
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	if answer == "y" || answer == "yes" {
		return true
	}
	p.Info("Cancelled.")
	return false
}

// Info prints msg for people; --quiet and --json suppress it.
func (p *Printer) Info(msg string) {
	if !p.Quiet && !p.JSON {
		fmt.Fprintln(p.Out, TerminalText(msg))
	}
}

func (p *Printer) encode(v any) error {
	sanitized, err := sanitize(v)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sanitized); err != nil {
		return err
	}
	_, err = io.Copy(p.Out, &buf)
	return err
}

func writeRow(w io.Writer, cells []string) {
	for i, cell := range cells {
		if i > 0 {
			fmt.Fprint(w, "\t")
		}
		fmt.Fprint(w, TerminalText(cell))
	}
	fmt.Fprintln(w)
}

func (p *Printer) footer(text string) {
	if strings.HasPrefix(text, "\n") {
		p.Info("")
	}
	p.Info(strings.TrimPrefix(text, "\n"))
}

func TerminalText(text string) string {
	space := false
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			if unicode.IsSpace(r) && !space {
				space = true
				return ' '
			}
			return -1
		}
		space = false
		return r
	}, text)
}
