package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maxexcloo/tofusort/internal/sorter"
)

var terraformExtensions = []string{".tf", ".tfvars"}

// visitPath returns errors that already name the file or directory involved.
func visitPath(path, action string, visit func(string) error) error {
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
	return visitDirectory(path, action, visit)
}

func visitDirectory(dir, action string, visit func(string) error) error {
	var errs []error
	err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() && path != "." && (!recursive || d.Name() == ".git" || d.Name() == ".terraform") {
			return fs.SkipDir
		}
		path = filepath.Join(dir, filepath.FromSlash(path))
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to access %s: %w", path, err))
		} else if !d.IsDir() && isTerraformFile(path) {
			if err := visit(path); err != nil {
				errs = append(errs, fmt.Errorf("failed to %s %s: %w", action, path, err))
			}
		}
		return nil
	})
	if err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func sortedContent(path string) ([]byte, []byte, error) {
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
	sorted, err := sorter.SortFile(content, sortOptions)
	if err != nil {
		return nil, nil, err
	}
	return content, sorted, nil
}

func isTerraformFile(path string) bool {
	return slices.Contains(terraformExtensions, strings.ToLower(filepath.Ext(path)))
}
