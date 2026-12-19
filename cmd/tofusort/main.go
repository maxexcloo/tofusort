package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maxexcloo/tofusort/internal/sorter"
	"github.com/spf13/cobra"
)

var terraformExtensions = []string{".tf", ".tfvars"}

type cli struct {
	dryRun    bool
	recursive bool
	options   sorter.Options
}

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var c cli

	rootCmd := &cobra.Command{
		Short:        "Sort OpenTofu/Terraform configuration files alphabetically",
		SilenceUsage: true,
		Use:          "tofusort",
		Long: `tofusort is a tool to sort OpenTofu/Terraform configuration files alphabetically.
It sorts blocks by type and attributes within blocks, keeps comments with their
entries, and formats the result with the HCL formatter.`,
	}
	rootCmd.PersistentFlags().BoolVar(&c.options.IdentifiersFirst, "identifiers-first", false, "Put type, name and id first in list-item objects")
	rootCmd.PersistentFlags().BoolVarP(&c.recursive, "recursive", "r", false, "Process directories recursively")

	sortCmd := &cobra.Command{
		Args:  cobra.MinimumNArgs(1),
		RunE:  c.runSort,
		Short: "Sort OpenTofu/Terraform files alphabetically",
		Use:   "sort <path>...",
		Long: `Sort OpenTofu/Terraform configuration files alphabetically.
Sorts blocks by type, then by name within type, and attributes within blocks.`,
	}
	sortCmd.Flags().BoolVar(&c.dryRun, "dry-run", false, "Show what would be changed without modifying files")

	checkCmd := &cobra.Command{
		Args:  cobra.MinimumNArgs(1),
		RunE:  c.runCheck,
		Short: "Check if OpenTofu/Terraform files are sorted",
		Use:   "check <path>...",
		Long: `Check if OpenTofu/Terraform configuration files are already sorted.
Returns exit code 0 if all files are sorted, 1 if any files need sorting
or any input is invalid or unreadable.
Useful for CI/CD pipelines to enforce sorted configuration files.`,
	}

	rootCmd.AddCommand(sortCmd, checkCmd)
	return rootCmd
}

func (c *cli) runSort(cmd *cobra.Command, args []string) error {
	var errs []error
	for _, path := range args {
		if err := c.visitPath(path, "sort", c.sortFile); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *cli) runCheck(cmd *cobra.Command, args []string) error {
	var errs []error
	unsorted := 0
	for _, path := range args {
		err := c.visitPath(path, "check", func(path string) error {
			content, newContent, err := c.sortedContent(path)
			if err != nil {
				return err
			}
			if !bytes.Equal(content, newContent) {
				fmt.Printf("Not sorted: %s\n", path)
				unsorted++
			}
			return nil
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	if unsorted > 0 {
		errs = append(errs, fmt.Errorf("found %d unsorted file(s); rerun as 'tofusort sort' with the same flags and paths", unsorted))
	}
	if len(errs) == 0 {
		fmt.Println("All files are sorted!")
	}
	return errors.Join(errs...)
}

func (c *cli) sortFile(path string) error {
	content, newContent, err := c.sortedContent(path)
	if err != nil {
		return err
	}
	if bytes.Equal(content, newContent) {
		return nil
	}
	if c.dryRun {
		fmt.Printf("Would modify: %s\n", path)
		return nil
	}
	if err := replaceFile(path, newContent); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	fmt.Printf("Sorted: %s\n", path)
	return nil
}

// visitPath returns errors that already name the file or directory involved.
func (c *cli) visitPath(path, action string, visit func(string) error) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("failed to %s: %w", action, err)
	}
	if !info.IsDir() {
		if err := visit(path); err != nil {
			return fmt.Errorf("failed to %s %s: %w", action, path, err)
		}
		return nil
	}
	var errs []error
	_ = fs.WalkDir(os.DirFS(path), ".", func(rel string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() && rel != "." && (!c.recursive || d.Name() == ".git" || d.Name() == ".terraform") {
			return fs.SkipDir
		}
		full := filepath.Join(path, filepath.FromSlash(rel))
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to access %s: %w", full, err))
		} else if !d.IsDir() && isTerraformFile(full) {
			if err := visit(full); err != nil {
				errs = append(errs, fmt.Errorf("failed to %s %s: %w", action, full, err))
			}
		}
		return nil
	})
	return errors.Join(errs...)
}

func (c *cli) sortedContent(path string) ([]byte, []byte, error) {
	if !isTerraformFile(path) {
		return nil, nil, fmt.Errorf("unsupported file format (expected %s)", strings.Join(terraformExtensions, " or "))
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("expected a regular file")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	sorted, err := sorter.SortFile(content, c.options)
	if err != nil {
		return nil, nil, err
	}
	return content, sorted, nil
}

func replaceFile(path string, content []byte) error {
	// Replace the target rather than breaking an explicitly supplied symlink.
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".tofusort-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }()
	_, err = temp.Write(content)
	if err == nil {
		err = temp.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

func isTerraformFile(path string) bool {
	return slices.Contains(terraformExtensions, strings.ToLower(filepath.Ext(path)))
}
