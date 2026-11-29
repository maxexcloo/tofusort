package sorter

import (
	"errors"
	"strings"
	"testing"
)

func TestFormatPreservesLiteralAndCommentWhitespace(t *testing.T) {
	input := `value = <<-EOT
first


{

  content
}
EOT

/* first


last */


other = 1
`
	file, err := ParseFile([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	output := string(mustFormat(t, file.Source))
	for _, literal := range []string{"first\n\n\n{\n\n  content\n}\n", "/* first\n\n\nlast */"} {
		if !strings.Contains(output, literal) {
			t.Errorf("formatting changed literal or comment %q:\n%s", literal, output)
		}
	}
}

func TestParseFileNormalisesLineEndings(t *testing.T) {
	tests := map[string]string{
		"a = 1\r\nb = 2\r\n":        "a = 1\nb = 2\n",
		"a = 1\rb = 2\r\r\nc = 3\r": "a = 1\nb = 2\n\nc = 3\n",
	}
	for input, want := range tests {
		file, err := ParseFile([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		if string(file.Source) != want {
			t.Errorf("source = %q, want %q", file.Source, want)
		}
	}
}

func TestSortRejectsChangedTokens(t *testing.T) {
	input := []byte("x = 0 .0\n")
	if _, err := SortFile(input, Options{}); !errors.Is(err, errFormatChangedTokens) {
		t.Fatalf("sort accepted a token-changing format or returned the wrong error: %v", err)
	}
}

func TestSortRejectsCarriageReturnsInHeredoc(t *testing.T) {
	input := []byte("x = <<EOT\r\ntext\r\nEOT\r\n")
	if _, err := SortFile(input, Options{}); err == nil || !strings.Contains(err.Error(), "carriage returns inside a heredoc") {
		t.Fatalf("sort accepted a value-changing normalisation or returned the wrong error: %v", err)
	}
}

func mustFormat(t *testing.T, source []byte) []byte {
	t.Helper()
	formatted, err := format(source)
	if err != nil {
		t.Fatal(err)
	}
	return formatted
}
