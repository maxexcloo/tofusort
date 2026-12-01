package sorter

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

type parsedFile struct {
	Source []byte
	Body   *hclsyntax.Body
	Tokens hclsyntax.Tokens
}

// parseFile normalises line endings to LF without changing heredoc content.
func parseFile(content []byte) (*parsedFile, error) {
	if bytes.ContainsRune(content, '\r') {
		tokens, _ := hclsyntax.LexConfig(content, "", hcl.InitialPos)
		for _, token := range tokens {
			if token.Type == hclsyntax.TokenStringLit && bytes.ContainsRune(token.Bytes, '\r') {
				return nil, fmt.Errorf("cannot normalise carriage returns inside a heredoc on line %d", token.Range.Start.Line)
			}
		}
		content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		content = bytes.ReplaceAll(content, []byte("\r"), []byte("\n"))
	}
	file, diags := hclsyntax.ParseConfig(content, "", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("failed to parse HCL: %s", diags.Error())
	}
	tokens, diags := hclsyntax.LexConfig(content, "", hcl.InitialPos)
	if diags.HasErrors() {
		return nil, fmt.Errorf("failed to lex HCL: %s", diags.Error())
	}
	return &parsedFile{Source: content, Body: file.Body.(*hclsyntax.Body), Tokens: tokens}, nil
}

var errFormatChangedTokens = errors.New("HCL formatting changed tokens; original file unchanged")

// Formatting after adding the final newline also trims that line's trailing spaces.
func format(source []byte) ([]byte, error) {
	if len(source) > 0 && source[len(source)-1] != '\n' {
		source = append(slices.Clip(source), '\n')
	}
	formatted := hclwrite.Format(source)
	if !bytes.Equal(source, formatted) {
		before, _ := hclsyntax.LexConfig(source, "", hcl.InitialPos)
		after, _ := hclsyntax.LexConfig(formatted, "", hcl.InitialPos)
		if !slices.EqualFunc(before, after, func(a, b hclsyntax.Token) bool {
			return a.Type == b.Type && bytes.Equal(a.Bytes, b.Bytes)
		}) {
			return nil, errFormatChangedTokens
		}
	}
	return formatted, nil
}
