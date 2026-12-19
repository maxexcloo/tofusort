package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(args ...string) error {
	cmd := newRootCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	return cmd.Execute()
}

func TestIsTerraformFile(t *testing.T) {
	t.Parallel()

	tests := map[string]bool{
		"main.tf":            true,
		"main.tf.json":       false,
		"values.tfvars":      true,
		"values.tfvars.json": false,
	}
	for path, expected := range tests {
		if actual := isTerraformFile(path); actual != expected {
			t.Errorf("isTerraformFile(%q) = %t, want %t", path, actual, expected)
		}
	}
}

func TestSortDirectoryContinuesAfterInvalidFile(t *testing.T) {
	t.Parallel()

	for _, recurse := range []bool{false, true} {
		t.Run(fmt.Sprint(recurse), func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			directory := root
			args := []string{"sort"}
			if recurse {
				directory = filepath.Join(root, "nested")
				if err := os.Mkdir(directory, 0o700); err != nil {
					t.Fatal(err)
				}
				args = append(args, "-r")
			}
			invalidPath := filepath.Join(directory, "invalid.tf")
			validPath := filepath.Join(directory, "valid.tf")
			if err := os.WriteFile(invalidPath, []byte("invalid {"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(validPath, []byte("z = 1\na = 2\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			err := runCLI(append(args, root)...)
			if err == nil || !strings.Contains(err.Error(), "invalid.tf") {
				t.Fatalf("sort error = %v, want invalid.tf context", err)
			}
			content, err := os.ReadFile(validPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(content) != "a = 2\nz = 1\n" {
				t.Errorf("valid file was not processed after failure:\n%s", content)
			}
		})
	}
}

func TestRunSortReportsAllInputErrors(t *testing.T) {
	t.Parallel()

	err := runCLI("sort", "missing-one.tf", "missing-two.tf")
	if err == nil {
		t.Fatal("sort returned nil")
	}
	for _, path := range []string{"missing-one.tf", "missing-two.tf"} {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("sort error does not contain %q: %v", path, err)
		}
	}
}

func TestExplicitUnsupportedFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "main.tf.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"sort", "check"} {
		if err := runCLI(sub, path); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("%s wanted unsupported file error with context, got %v", sub, err)
		}
	}
}

func TestCheckReportsNonRegularFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	link := filepath.Join(dir, "directory.tf")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	err := runCLI("check", dir)
	if err == nil || !strings.Contains(err.Error(), link+": expected a regular file") {
		t.Fatalf("wanted a non-regular file error for %s, got %v", link, err)
	}
}

func TestCheckAndDryRunDoNotMutate(t *testing.T) {
	t.Parallel()

	for _, recurse := range []bool{false, true} {
		t.Run(fmt.Sprint(recurse), func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			root := dir
			var flags []string
			if recurse {
				dir = filepath.Join(dir, "nested")
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				flags = []string{"-r"}
			}
			inputs := map[string]string{"ignored.json": "{}", "invalid.tf": "invalid {", "unsorted.tfvars": "z = 1\na = 2\n"}
			for name, input := range inputs {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(input), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := runCLI(append(append([]string{"check"}, flags...), root)...)
			if err == nil || !strings.Contains(err.Error(), "invalid.tf") || !strings.Contains(err.Error(), "1 unsorted") {
				t.Fatalf("missing failures: %v", err)
			}
			if err := runCLI(append(append([]string{"sort", "--dry-run"}, flags...), root)...); err == nil || !strings.Contains(err.Error(), "invalid.tf") {
				t.Fatalf("missing invalid file: %v", err)
			}
			for name, input := range inputs {
				content, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				if string(content) != input {
					t.Fatalf("%s was modified", name)
				}
			}
		})
	}
}

func TestSortPreservesModeAndSymlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "target.tf")
	if err := os.WriteFile(target, []byte("z = 1\na = 2\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.tf")
	if err := os.Symlink("target.tf", link); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("sort", link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(link); err != nil {
		t.Fatalf("symlink replaced: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode changed: %v", info.Mode())
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "a = 2\nz = 1\n" {
		t.Fatalf("target not sorted: %s", content)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("temporary file leaked: %v", entries)
	}
}

func TestIdentifiersFirstFlag(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "main.tfvars")
	input := "items = [{ a = 1, id = 3, name = \"n\", type = \"t\" }]\n"
	if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("check", path); err != nil {
		t.Fatalf("default policy rejected sorted input: %v", err)
	}
	if err := runCLI("check", "--identifiers-first", path); err == nil || !strings.Contains(err.Error(), "'tofusort sort' with the same flags and paths") {
		t.Fatalf("check missed identifier ordering: %v", err)
	}
	if err := runCLI("sort", "--dry-run", "--identifiers-first", path); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil || string(content) != input {
		t.Fatalf("check or dry-run changed input: %q, %v", content, err)
	}
	if err := runCLI("sort", "--identifiers-first", path); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(path)
	want := "items = [{ type = \"t\", name = \"n\", id = 3, a = 1 }]\n"
	if err != nil || string(content) != want {
		t.Fatalf("sort did not apply identifier ordering: %q, %v", content, err)
	}
	if err := runCLI("check", "--identifiers-first", path); err != nil {
		t.Fatal(err)
	}
}

func TestCommandsFollowExplicitDirectorySymlink(t *testing.T) {
	t.Parallel()

	for _, recurse := range []bool{false, true} {
		t.Run(fmt.Sprint(recurse), func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			dir := filepath.Join(root, "real")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(root, "link")
			if err := os.Symlink("real", link); err != nil {
				t.Fatal(err)
			}
			// Encountered directory links stay unvisited, including cycles.
			if err := os.Symlink(".", filepath.Join(dir, "cycle")); err != nil {
				t.Fatal(err)
			}
			var flags []string
			if recurse {
				dir = filepath.Join(dir, "nested")
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				flags = []string{"-r"}
			}
			path := filepath.Join(dir, "main.tf")
			input := "z = 1\na = 2\n"
			if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := runCLI(append(append([]string{"check"}, flags...), link)...); err == nil || !strings.Contains(err.Error(), "1 unsorted") {
				t.Fatalf("check missed unsorted file through directory symlink: %v", err)
			}
			content, err := os.ReadFile(path)
			if err != nil || string(content) != input {
				t.Fatalf("check changed file: %q, %v", content, err)
			}
			if err := runCLI(append(append([]string{"sort"}, flags...), link)...); err != nil {
				t.Fatal(err)
			}
			content, err = os.ReadFile(path)
			if err != nil || string(content) != "a = 2\nz = 1\n" {
				t.Fatalf("sort did not update target: %q, %v", content, err)
			}
			if err := runCLI(append(append([]string{"check"}, flags...), link)...); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Readlink(link); err != nil {
				t.Fatalf("directory symlink replaced: %v", err)
			}
		})
	}
}

func TestSortWritesLFForCRLFInput(t *testing.T) {
	t.Parallel()

	inputs := map[string]string{"sorted.tf": "a = 2\r\nz = 1\r\n", "unsorted.tf": "z = 1\r\na = 2\r\n"}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte(input), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := runCLI("check", path); err == nil {
				t.Fatal("check accepted CRLF input that sort would rewrite")
			}
			if err := runCLI("sort", path); err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(path)
			if err != nil || string(content) != "a = 2\nz = 1\n" {
				t.Fatalf("sort did not write sorted LF output: %q, %v", content, err)
			}
			if err := runCLI("check", path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecursiveScanSkipsToolDirectories(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), ".terraform")
	for _, dir := range []string{".git", ".terraform/modules", "nested/.git"} {
		path := filepath.Join(root, dir)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "main.tf"), []byte("z = 1\na = 2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := runCLI("check", "-r", root); err != nil {
		t.Fatalf("check scanned a skipped directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.tf"), []byte("z = 1\na = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("check", "-r", root); err == nil || !strings.Contains(err.Error(), "1 unsorted") {
		t.Fatalf("check skipped the supplied root: %v", err)
	}
}

func TestRecursiveScanReportsSuppliedSymlinkPath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "invalid.tf"), []byte("invalid {"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	if err := runCLI("check", "-r", link); err == nil || !strings.Contains(err.Error(), filepath.Join(link, "invalid.tf")) {
		t.Fatalf("check did not report the supplied path: %v", err)
	}
}
