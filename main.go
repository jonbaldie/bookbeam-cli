package main

import (
	"github.com/jonbaldie/bookbeam-cli/cmd"
	"github.com/jonbaldie/bookbeam-cli/pkg/output"
	"github.com/spf13/cobra"
)

func main() {
	if err := cmd.Execute(); err != nil {
		cobra.CheckErr(output.TerminalText(err.Error()))
	}
}
