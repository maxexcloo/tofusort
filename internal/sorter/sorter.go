package sorter

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

var blockTypeOrder = map[string]int{
	"terraform": 0, "provider": 1, "variable": 2, "locals": 3,
	"data": 4, "resource": 5, "module": 6, "output": 7,
}

// Leading meta-arguments share one group in this order; depends_on trails.
var leadingMeta = map[string][]string{
	"data":     {"count", "for_each", "provider"},
	"module":   {"source", "version", "count", "for_each"},
	"provider": {"count", "for_each"},
	"resource": {"count", "for_each", "provider"},
}

// Identifier keys lead list-item objects in this order with --identifiers-first.
var identifierKeys = []string{"type", "name", "id"}

// Entry groups sort before keys. Root blocks add their type priority.
const (
	groupLeading = iota
	groupSingleLine
	groupMultiline
	groupDependsOn
	groupBlock
	groupRootBlock
)

type Options struct {
	IdentifiersFirst bool
}

type edit struct {
	start, end int
	content    []byte
}
type entry struct {
	start, end   int
	bareForStart int
	key          string
	group        int
	content      []byte
	barrier      bool
	block        bool
}
type document struct {
	file    *parsedFile
	options Options
}

func SortFile(content []byte, options Options) ([]byte, error) {
	file, err := parseFile(content)
	if err != nil {
		return nil, err
	}
	d := &document{file: file, options: options}
	sorted, err := format(d.body(file.Body, 0, len(file.Source), true, nil))
	if err != nil {
		return nil, err
	}
	if _, diags := hclsyntax.ParseConfig(sorted, "", hcl.InitialPos); diags.HasErrors() {
		return nil, fmt.Errorf("sort produced invalid HCL; original file unchanged: %s", diags.Error())
	}
	return sorted, nil
}

func renderEdits(source []byte, edits []edit, start, end int) []byte {
	if len(edits) == 0 {
		// Clip capacity so appending comments cannot overwrite the source.
		return source[start:end:end]
	}
	var out bytes.Buffer
	cursor := start
	for _, change := range edits {
		if change.start < start || change.end > end {
			continue
		}
		out.Write(source[cursor:change.start])
		out.Write(change.content)
		cursor = change.end
	}
	out.Write(source[cursor:end])
	return out.Bytes()
}

func replaceEdit(edits []edit, start, end int, content []byte) []edit {
	retained := edits[:0]
	for _, change := range edits {
		if change.start < start || change.end > end {
			retained = append(retained, change)
		}
	}
	edits = append(retained, edit{start, end, content})
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(a.start, b.start) })
	return edits
}

func (d *document) body(body *hclsyntax.Body, start, end int, root bool, meta []string) []byte {
	var entries []entry
	for name, attr := range body.Attributes {
		r := attr.Range()
		exprRange := attr.Expr.Range()
		exprBytes := d.expression(attr.Expr)
		content := d.file.Source[r.Start.Byte:r.End.Byte:r.End.Byte]
		if exprBytes != nil {
			content = slices.Concat(d.file.Source[r.Start.Byte:exprRange.Start.Byte], exprBytes, d.file.Source[exprRange.End.Byte:r.End.Byte])
		} else {
			exprBytes = d.file.Source[exprRange.Start.Byte:exprRange.End.Byte]
		}
		group, key := valueGroup(exprBytes), name
		if i := slices.Index(meta, name); i >= 0 {
			group, key = groupLeading, fmt.Sprint(i)
		} else if meta != nil && name == "depends_on" {
			group = groupDependsOn
		}
		entries = append(entries, entry{start: r.Start.Byte, end: r.End.Byte, key: key, group: group, content: content})
	}
	for _, block := range body.Blocks {
		var blockMeta []string
		if root {
			blockMeta = leadingMeta[block.Type]
		}
		openEnd, closeStart := block.OpenBraceRange.End.Byte, block.CloseBraceRange.Start.Byte
		bodyBytes := d.body(block.Body, openEnd, closeStart, false, blockMeta)
		r := block.Range()
		content := d.file.Source[r.Start.Byte:r.End.Byte:r.End.Byte]
		if len(block.Body.Attributes) > 0 || len(block.Body.Blocks) > 0 {
			content = slices.Concat(d.file.Source[r.Start.Byte:openEnd], bodyBytes, d.file.Source[closeStart:r.End.Byte])
		}
		item := entry{start: r.Start.Byte, end: r.End.Byte, group: groupBlock, block: true, content: content}
		if root {
			priority, known := blockTypeOrder[block.Type]
			item.group = groupRootBlock + priority
			item.key = strings.Join(block.Labels, "\x00")
			item.barrier = !known
		}
		entries = append(entries, item)
	}
	return d.reorder(start, end, entries, false)
}

func (d *document) expression(expr hclsyntax.Expression) []byte {
	var objects []*hclsyntax.ObjectConsExpr
	var templates []hcl.Range
	listItems := make(map[*hclsyntax.ObjectConsExpr]bool)
	_ = hclsyntax.VisitAll(expr, func(node hclsyntax.Node) hcl.Diagnostics {
		switch node := node.(type) {
		case *hclsyntax.ObjectConsExpr:
			objects = append(objects, node)
		case *hclsyntax.TemplateExpr:
			if !node.IsStringLiteral() {
				templates = append(templates, node.Range())
			}
		case *hclsyntax.TemplateWrapExpr:
			templates = append(templates, node.Range())
		case *hclsyntax.TupleConsExpr:
			if d.options.IdentifiersFirst {
				for _, item := range node.Exprs {
					for {
						parentheses, ok := item.(*hclsyntax.ParenthesesExpr)
						if !ok {
							break
						}
						item = parentheses.Expression
					}
					if object, ok := item.(*hclsyntax.ObjectConsExpr); ok {
						listItems[object] = true
					}
				}
			}
		}
		return nil
	})
	if len(objects) == 0 {
		return nil
	}
	slices.SortFunc(objects, func(a, b *hclsyntax.ObjectConsExpr) int {
		return cmp.Compare(b.Range().Start.Byte, a.Range().Start.Byte)
	})
	var edits []edit
	for _, object := range objects {
		r := object.Range()
		if slices.ContainsFunc(templates, func(template hcl.Range) bool {
			return r.Start.Byte >= template.Start.Byte && r.End.Byte <= template.End.Byte
		}) {
			continue
		}
		var entries []entry
		keys := make(map[string]bool)
		sortable := true
		for _, item := range object.Items {
			key, ok := literalKey(item.KeyExpr)
			if !ok || keys[key] {
				sortable = false
				break
			}
			keys[key] = true
			keyRange := item.KeyExpr.Range()
			valRange := item.ValueExpr.Range()
			start, end := keyRange.Start.Byte, valRange.End.Byte
			group, sortKey := valueGroup(renderEdits(d.file.Source, edits, valRange.Start.Byte, valRange.End.Byte)), key
			if i := slices.Index(identifierKeys, key); listItems[object] && i >= 0 {
				group, sortKey = groupLeading, fmt.Sprint(i)
			}
			peer := entry{start: start, end: end, key: sortKey, group: group, content: renderEdits(d.file.Source, edits, start, end)}
			if key == "for" && bytes.Equal(d.file.Source[start:keyRange.End.Byte], []byte("for")) {
				peer.bareForStart = start
			}
			entries = append(entries, peer)
		}
		// Computed and duplicate keys can make source order significant.
		if sortable && len(entries) > 0 {
			reordered := d.reorder(r.Start.Byte+1, r.End.Byte-1, entries, true)
			edits = replaceEdit(edits, r.Start.Byte+1, r.End.Byte-1, reordered)
		}
	}
	if len(edits) == 0 {
		return nil
	}
	r := expr.Range()
	return renderEdits(d.file.Source, edits, r.Start.Byte, r.End.Byte)
}

func valueGroup(content []byte) int {
	if bytes.ContainsRune(content, '\n') {
		return groupMultiline
	}
	return groupSingleLine
}

func literalKey(expr hclsyntax.Expression) (string, bool) {
	key, ok := expr.(*hclsyntax.ObjectConsKeyExpr)
	if !ok || key.ForceNonLiteral {
		return "", false
	}
	if name := hcl.ExprAsKeyword(key.Wrapped); name != "" {
		return name, true
	}
	quoted, ok := key.Wrapped.(*hclsyntax.TemplateExpr)
	if !ok || !quoted.IsStringLiteral() {
		return "", false
	}
	value, _ := quoted.Value(nil)
	return value.AsString(), true
}

// Attach same-line trailing comments and immediately preceding comment lines.
// Detached comments remain fixed boundaries that entries cannot cross.
func (d *document) attach(entries []entry, start, end int, object, inline bool) []entry {
	for i := range entries {
		next := end
		if i+1 < len(entries) {
			next = entries[i+1].start
		}
		first := sort.Search(len(d.file.Tokens), func(j int) bool {
			return d.file.Tokens[j].Range.Start.Byte >= entries[i].end
		})
		for _, token := range d.file.Tokens[first:] {
			if token.Range.End.Byte > next {
				break
			}
			comment := token.Type == hclsyntax.TokenComment
			if !comment && !(object && !inline && token.Type == hclsyntax.TokenComma) {
				continue
			}
			gap := d.file.Source[entries[i].end:token.Range.Start.Byte]
			if bytes.Contains(gap, []byte("\n")) {
				break
			}
			// A block comment between two entries on one line has no clear owner.
			if comment && i+1 < len(entries) && !bytes.Contains(d.file.Source[token.Range.Start.Byte:next], []byte("\n")) {
				entries[i].barrier = true
				entries[i+1].barrier = true
				break
			}
			if inline {
				gap = bytes.ReplaceAll(gap, []byte(","), nil)
			}
			entries[i].content = append(entries[i].content, gap...)
			entries[i].content = append(entries[i].content, token.Bytes...)
			entries[i].end = token.Range.End.Byte
			if bytes.HasSuffix(token.Bytes, []byte("\n")) {
				break
			}
		}
	}
	for i := range entries {
		prev := start
		if i > 0 {
			prev = entries[i-1].end
		}
		leading := entries[i].start
		last := sort.Search(len(d.file.Tokens), func(j int) bool {
			return d.file.Tokens[j].Range.End.Byte > leading
		})
		for j := last - 1; j >= 0; j-- {
			token := d.file.Tokens[j]
			if token.Range.Start.Byte < prev {
				break
			}
			if token.Type != hclsyntax.TokenComment {
				continue
			}
			gap := d.file.Source[token.Range.End.Byte:leading]
			if len(bytes.TrimSpace(gap)) > 0 || bytes.Count(gap, []byte("\n")) > 1 {
				break
			}
			// Line comments contain their terminating newline; another is a blank line.
			if bytes.HasSuffix(token.Bytes, []byte("\n")) && bytes.Contains(gap, []byte("\n")) {
				break
			}
			leading = token.Range.Start.Byte
		}
		if leading != entries[i].start {
			prefix := append([]byte(nil), d.file.Source[leading:entries[i].start]...)
			entries[i].content = append(prefix, entries[i].content...)
			entries[i].start = leading
		}
	}
	return entries
}

func (d *document) reorder(start, end int, entries []entry, object bool) []byte {
	if len(entries) == 0 {
		return d.file.Source[start:end:end]
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.start, b.start) })
	// Object layout follows the gaps around entries, not newlines inside values.
	inline := object
	previous := start
	for _, item := range entries {
		inline = inline && !bytes.Contains(d.file.Source[previous:item.start], []byte("\n"))
		previous = item.end
	}
	inline = inline && !bytes.Contains(d.file.Source[previous:end], []byte("\n"))
	entries = d.attach(entries, start, end, object, inline)
	var out bytes.Buffer
	cursor := start
	for first := 0; first < len(entries); {
		last := first + 1
		for last < len(entries) && !entries[last-1].barrier && !entries[last].barrier && whitespace(d.file.Source[entries[last-1].end:entries[last].start], object) {
			last++
		}
		out.Write(d.file.Source[cursor:entries[first].start])
		run := append([]entry(nil), entries[first:last]...)
		slices.SortStableFunc(run, func(a, b entry) int { return cmp.Or(cmp.Compare(a.group, b.group), strings.Compare(a.key, b.key)) })
		for i, item := range run {
			if i > 0 {
				if inline {
					out.WriteString(", ")
				} else {
					out.WriteByte('\n')
					if !object && (item.block || run[i-1].block || item.group != run[i-1].group || item.group == groupMultiline) {
						out.WriteByte('\n')
					}
				}
			}
			content := bytes.TrimSuffix(item.content, []byte("\n"))
			if first == 0 && i == 0 && item.bareForStart != 0 {
				// A bare "for" immediately after the opening brace starts a comprehension.
				offset := item.bareForStart - item.start
				out.Write(content[:offset])
				out.WriteString(`"for"`)
				content = content[offset+len("for"):]
			}
			out.Write(content)
		}
		trailing := bytes.TrimLeft(d.file.Source[entries[last-1].end:end], " \t")
		if bytes.HasSuffix(d.file.Source[entries[last-1].start:entries[last-1].end], []byte("\n")) ||
			(bytes.HasSuffix(run[len(run)-1].content, []byte("\n")) && !bytes.HasPrefix(trailing, []byte("\n"))) {
			out.WriteByte('\n')
		}
		cursor = entries[last-1].end
		// Drop trailing spaces of the run's last source entry; another entry may end in a comment.
		if bytes.HasPrefix(trailing, []byte("\n")) || (!object && len(trailing) == 0) {
			cursor = end - len(trailing)
		}
		first = last
	}
	out.Write(d.file.Source[cursor:end])
	return out.Bytes()
}

func whitespace(src []byte, object bool) bool {
	if object {
		return len(bytes.Trim(src, " \t\n,")) == 0
	}
	return len(bytes.TrimSpace(src)) == 0
}
