package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func importCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import source-file",
		Short: "Import bookmarks from HTML file in Netscape Bookmark format",
		Args:  cobra.ExactArgs(1),
		Run:   importHandler,
	}

	cmd.Flags().BoolP("generate-tag", "t", false, "Auto generate tag from bookmark's category")

	return cmd
}

func importHandler(cmd *cobra.Command, args []string) {
	_, deps := initShiori(cmd.Context(), cmd)

	// Parse flags
	generateTag := cmd.Flags().Changed("generate-tag")

	// If user doesn't specify, ask if tag need to be generated
	if !generateTag {
		var submit string
		fmt.Print("Add parents folder as tag? (y/N): ")
		fmt.Scanln(&submit)

		generateTag = submit == "y"
	}

	// Open bookmark's file
	srcFile, err := os.Open(args[0])
	if err != nil {
		cError.Printf("Failed to open %s: %v\n", args[0], err)
		os.Exit(1)
	}
	defer srcFile.Close()

	report, err := ImportBookmarksFromHTML(cmd.Context(), deps.Database(), srcFile, htmlImportOptions{
		GenerateTags: generateTag,
		Progress: func(processed, total, created, merged int) {
			fmt.Printf("\rImporting %d/%d (created: %d, merged: %d)", processed, total, created, merged)
		},
	})
	if err != nil {
		cError.Printf("Failed to import bookmarks: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	printImportReport(report)
}

func printImportReport(report htmlImportReport) {
	cInfo.Printf("Import finished: %d processed, %d created, %d merged, %d skipped\n",
		report.Total, report.Created, report.Merged, report.Failed)
	if report.DuplicateInFile > 0 {
		cInfo.Printf("Merged %d duplicate entries found inside the HTML file\n", report.DuplicateInFile)
	}

	for _, failure := range report.Failures {
		cError.Printf("Skipped %s: %s\n", failure.URL, failure.Reason)
	}
}
