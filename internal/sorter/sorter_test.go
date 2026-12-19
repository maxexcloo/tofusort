package sorter

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestBlockTypeAndLabelOrdering(t *testing.T) {
	input := `resource "aws_instance" "example" {
  ami = "ami-12345"
}

variable "region" {
  default = "us-west-2"
}

terraform {
  required_version = ">= 1.0"
}

provider "z" {
  name = "z"
}

provider "a" {
  name = "a"
}

locals {
  name = "test"
}

data "aws_ami" "ubuntu" {
  most_recent = true
}

module "vpc" {
  source = "./modules/vpc"
}

output "instance_id" {
  value = aws_instance.example.id
}`

	expected := `terraform {
  required_version = ">= 1.0"
}

provider "a" {
  name = "a"
}

provider "z" {
  name = "z"
}

variable "region" {
  default = "us-west-2"
}

locals {
  name = "test"
}

data "aws_ami" "ubuntu" {
  most_recent = true
}

resource "aws_instance" "example" {
  ami = "ami-12345"
}

module "vpc" {
  source = "./modules/vpc"
}

output "instance_id" {
  value = aws_instance.example.id
}
`

	testSorting(t, input, expected)
}

func TestMetaArgumentOrdering(t *testing.T) {
	input := `provider "test" {
  endpoint = "https://example.com"
  alias    = "test"
  for_each = var.test
}

module "vpc" {
  name    = "main"
  count   = 2
  version = "1.0.0"
  source  = "hashicorp/vpc/aws"
}

resource "aws_instance" "example" {
  ami           = "ami-12345"
  instance_type = "t2.micro"
  provider      = aws.west

  lifecycle {
    create_before_destroy = true
  }

  depends_on = [aws_security_group.example]

  count = 3

  tags = {
    Name = "test"
  }
}`

	expected := `provider "test" {
  for_each = var.test

  alias    = "test"
  endpoint = "https://example.com"
}

resource "aws_instance" "example" {
  count    = 3
  provider = aws.west

  ami           = "ami-12345"
  instance_type = "t2.micro"

  tags = {
    Name = "test"
  }

  depends_on = [aws_security_group.example]

  lifecycle {
    create_before_destroy = true
  }
}

module "vpc" {
  source  = "hashicorp/vpc/aws"
  version = "1.0.0"
  count   = 2

  name = "main"
}
`

	testSorting(t, input, expected)
}

func TestSingleLineArrayGrouping(t *testing.T) {
	input := `resource "aws_instance" "example" {
  instance_type = "t2.micro"
  ami           = "ami-12345"

  security_groups = ["default", "web"]

  availability_zones = ["us-west-2a"]

  tags = {
    Environment = "production"
    Application = "web"
  }

  root_block_device {
    volume_size = 20
    volume_type = "gp3"
  }

  vpc_security_group_ids = [
    "sg-123",
    "sg-456"
  ]
}`

	expected := `resource "aws_instance" "example" {
  ami                = "ami-12345"
  availability_zones = ["us-west-2a"]
  instance_type      = "t2.micro"
  security_groups    = ["default", "web"]

  tags = {
    Application = "web"
    Environment = "production"
  }

  vpc_security_group_ids = [
    "sg-123",
    "sg-456"
  ]

  root_block_device {
    volume_size = 20
    volume_type = "gp3"
  }
}
`

	testSorting(t, input, expected)
}

func TestNestedObjectSorting(t *testing.T) {
	input := `variable "config" {
  default = {
    users = {
      charlie = {
        role = "admin"
        age  = 30
      }
      alice = {
        age  = 25
        role = "user"
      }
    }
    settings = {
      timeout = 30
      enabled = true
    }
  }
}`

	expected := `variable "config" {
  default = {
    settings = {
      enabled = true
      timeout = 30
    }
    users = {
      alice = {
        age  = 25
        role = "user"
      }
      charlie = {
        age  = 30
        role = "admin"
      }
    }
  }
}
`

	testSorting(t, input, expected)
}

func TestTfvarsFileSorting(t *testing.T) {
	input := `region = "us-west-2"

instance_config = {
  type = "t2.micro"
  ami  = "ami-12345"

  security_groups = ["default"]

  tags = {
    Owner       = "team"
    Environment = "dev"
  }
}

servers = [
  {
    region = "us-west"
    name   = "web1"
  },
  {
    name   = "web2"
    region = "us-east"
  }
]`

	expected := `region = "us-west-2"

instance_config = {
  ami             = "ami-12345"
  security_groups = ["default"]
  type            = "t2.micro"
  tags = {
    Environment = "dev"
    Owner       = "team"
  }
}

servers = [
  {
    name   = "web1"
    region = "us-west"
  },
  {
    name   = "web2"
    region = "us-east"
  }
]
`

	testSorting(t, input, expected)
}

func TestSortingWithCommentsAndExpressions(t *testing.T) {
	input := `# File header

locals {
  # Z belongs here.
  z = 1 # Z inline
  sequence = [{ z = 1, a = 2 }, { z = 3, a = 4 }]
  a = 2

  mapping = merge(
    var.defaults,
    {
      "z.key" = var.z
      # A belongs here.
      "a.key" = var.a
    }
  )

  # Footer inside locals
}

# File footer
`
	expected := `# File header

locals {
  a        = 2
  sequence = [{ a = 2, z = 1 }, { a = 4, z = 3 }]
  # Z belongs here.
  z = 1 # Z inline

  mapping = merge(
    var.defaults,
    {
      # A belongs here.
      "a.key" = var.a
      "z.key" = var.z
    }
  )

  # Footer inside locals
}

# File footer
`
	testSorting(t, input, expected)
}

func TestDetachedCommentsAreBoundaries(t *testing.T) {
	testSorting(t, "z=1\ny=2\n\n# Next section\n\nb=3\na=4\n", "y = 2\nz = 1\n\n# Next section\n\na = 4\nb = 3\n")
}

func TestInlineCommentDoesNotCaptureNextComment(t *testing.T) {
	testSorting(t, "z = 1 # Z inline\n# A note\na = 2\n", "# A note\na = 2\nz = 1 # Z inline\n")
}

func TestTrailingSpacesDoNotJoinMovedComment(t *testing.T) {
	for _, input := range []string{"B=0#\nA=0 \n", "B=0#\nA=0 "} {
		testSorting(t, input, "A = 0\nB = 0 #\n")
	}
}

func TestAmbiguousInlineCommentKeepsPeerOrder(t *testing.T) {
	input := "x = { z = 1, /* between peers */ a = 2 }\n"
	testSorting(t, input, input)
}

func TestMultilineObjectEntriesKeepCommas(t *testing.T) {
	cases := map[string]string{
		"x = {\n  b = 1,\n  a = 2,\n}\n":         "x = {\n  a = 2,\n  b = 1,\n}\n",
		"x = {\n  b = 1, # B\n  a = 2\n}\n":      "x = {\n  a = 2\n  b = 1, # B\n}\n",
		"x = {\n  b = 1,\n  a = 2 /* A */,\n}\n": "x = {\n  a = 2 /* A */,\n  b = 1,\n}\n",
		"x = {\n  b = 1 /* B */,\n  a = 2\n}\n":  "x = {\n  a = 2\n  b = 1 /* B */,\n}\n",
	}
	for input, expected := range cases {
		testSorting(t, input, expected)
	}
}

func TestInlineObjectWithMultilineValueStaysInline(t *testing.T) {
	testSorting(t, "x = { b = {\n  y = 1\n}, a = 2 }\n", "x = { a = 2, b = {\n  y = 1\n} }\n")
}

func TestSortObjectsInsideExpressions(t *testing.T) {
	cases := [][2]string{
		{`x = merge({ z = 1, a = 2 }, { z = 3 })`, `x = merge({ a = 2, z = 1 }, { z = 3 })`},
		{`x = jsonencode({ "z.key" = var.z, "a.key" = var.a })`, `x = jsonencode({ "a.key" = var.a, "z.key" = var.z })`},
		{`x = [for x in var.x : { z = x.z, a = x.a } if x.enabled]`, `x = [for x in var.x : { a = x.a, z = x.z } if x.enabled]`},
		{`x = { for s in var.s : s.name => { region = s.region, cpu = s.cpu } }`, `x = { for s in var.s : s.name => { cpu = s.cpu, region = s.region } }`},
		{`x = var.enabled ? { z = 1, a = 2 } : { z = 3, a = 4 }`, `x = var.enabled ? { a = 2, z = 1 } : { a = 4, z = 3 }`},
		{`variable "schema" { type = list(object({ z = optional(string), a = number })) }`, `variable "schema" { type = list(object({ a = number, z = optional(string) })) }`},
		{`x = { (var.key) = 1, a = { z = 1, a = 2 } }`, `x = { (var.key) = 1, a = { a = 2, z = 1 } }`},
		{`x = "${jsonencode({ z = 1, a = 2 })}"`, `x = "${jsonencode({ z = 1, a = 2 })}"`},
		{`x = [{ resources = jsonencode({ for zone in var.zones : "${zone}" => "*" }) }]`, `x = [{ resources = jsonencode({ for zone in var.zones : "${zone}" => "*" }) }]`},
		{`x = { "Compute.Firmware" = jsonencode({ defaultValue = "UEFI_64" }) }`, `x = { "Compute.Firmware" = jsonencode({ defaultValue = "UEFI_64" }) }`},
	}
	for _, pair := range cases {
		t.Run(pair[0], func(t *testing.T) {
			output := verifyPreservation(t, []byte(pair[0]), Options{})
			if !bytes.Equal(output, mustFormat(t, []byte(pair[1]))) {
				t.Fatalf("unexpected output:\n%s", output)
			}
		})
	}
}

func TestSortObjectKeywordKeys(t *testing.T) {
	cases := [][2]string{
		{`x = { z = 1, for = 2 }`, `x = { "for" = 2, z = 1 }`},
		{`x = { a = 0, z = 1, for = 2 }`, `x = { a = 0, for = 2, z = 1 }`},
		{"x = {\n  # Z\n  z = 1\n  # For\n  for = 2\n}", "x = {\n  # For\n  \"for\" = 2\n  # Z\n  z = 1\n}"},
		{"x = {\n  z = 1\n\n  # Section\n\n  y = 2\n  for = 3\n}", "x = {\n  z = 1\n\n  # Section\n\n  for = 3\n  y = 2\n}"},
		{`x = { z = 0, true = 1, false = 2, null = 3, a = 4 }`, `x = { a = 4, false = 2, null = 3, true = 1, z = 0 }`},
		{`x = { z = 0, true = 1, "true" = 2, a = 3 }`, `x = { z = 0, true = 1, "true" = 2, a = 3 }`},
		{`x = { z = 0, (true) = 1, a = 2 }`, `x = { z = 0, (true) = 1, a = 2 }`},
	}
	for _, pair := range cases {
		testSorting(t, pair[0], string(mustFormat(t, []byte(pair[1]))))
	}
}

func TestIdentifiersFirst(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		options Options
	}{
		{
			name:  "default",
			input: `items = [{ type = "t", name = "n", id = 3, a = 1 }]`,
			want:  `items = [{ a = 1, id = 3, name = "n", type = "t" }]`,
		},
		{
			name:    "list order and quoted keys",
			input:   `items = [{ a = 1, id = 3, name = "n", "type" = "t" }, { a = 2, name = "m" }]`,
			want:    `items = [{ "type" = "t", name = "n", id = 3, a = 1 }, { name = "m", a = 2 }]`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "parenthesised object",
			input:   `items = [({ a = 1, name = "n", type = "t" })]`,
			want:    `items = [({ type = "t", name = "n", a = 1 })]`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "ordinary objects keep default policy",
			input:   `items = { type = "t", name = "n", id = 3, a = 1 }`,
			want:    `items = { a = 1, id = 3, name = "n", type = "t" }`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "nested object keeps default policy",
			input:   `items = [{ a = { type = "t", name = "n", id = 3, a = 1 }, name = "outer" }]`,
			want:    `items = [{ name = "outer", a = { a = 1, id = 3, name = "n", type = "t" } }]`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "duplicate keys retain peer order",
			input:   `items = [{ a = 1, name = "n", type = "t", a = 2 }]`,
			want:    `items = [{ a = 1, name = "n", type = "t", a = 2 }]`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "computed keys retain peer order",
			input:   `items = [{ (var.key) = 1, name = "n", type = "t" }]`,
			want:    `items = [{ (var.key) = 1, name = "n", type = "t" }]`,
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "comment attachment",
			input:   "items = [{\n# A\na = 1\n# Name\nname = \"n\" # trailing\n# Type\ntype = \"t\"\n}]",
			want:    "items = [{\n# Type\ntype = \"t\"\n# Name\nname = \"n\" # trailing\n# A\na = 1\n}]",
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "detached comment boundary",
			input:   "items = [{\nid = 3\n\n# Section\n\nname = \"n\"\ntype = \"t\"\na = 1\n}]",
			want:    "items = [{\nid = 3\n\n# Section\n\ntype = \"t\"\nname = \"n\"\na = 1\n}]",
			options: Options{IdentifiersFirst: true},
		},
		{
			name:    "multiline identifier precedes ordinary values",
			input:   "items = [{\na = 1\nid = 3\nname = <<EOT\nname\nEOT\ntype = \"t\"\n}]",
			want:    "items = [{\ntype = \"t\"\nname = <<EOT\nname\nEOT\nid = 3\na = 1\n}]",
			options: Options{IdentifiersFirst: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output := verifyPreservation(t, []byte(tt.input), tt.options)
			if want := mustFormat(t, []byte(tt.want)); !bytes.Equal(output, want) {
				t.Fatalf("unexpected order:\n%s\nwant:\n%s", output, want)
			}
		})
	}
}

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
	file, err := parseFile([]byte(input))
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
		file, err := parseFile([]byte(input))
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

func TestEdgeCases(t *testing.T) {
	cases := []string{
		"",
		"# Only a comment\n",
		"z = 1 # last\na = 2\n",
		"z = 1\na = 2 # last\n",
		"# Header\n\nz = 1\na = 2\n\n# Footer\n",
		"x = { z = 1, a = 2 }\n",
		"x = { z = 1, a = 2, }\n",
		"x = {\nz = 1 # Z\na = 2 # A\n}\n",
		"x = { z = 1 /* Z */, a = 2 /* A */ }\n",
		"x = { /* Heading */\nz = 1\na = 2\n}\n",
		"x = { z = 1, a = 2 /* footer\nmultiline */ }\n",
		"x = { z = <<EOT\nhello\n\n\nworld\nEOT\na = 1\n}\n",
		"x = { z = <<-EOT\n  hello\n\n\n  world\n  EOT\na = 1\n}\n",
		"x = { z = { b=1, a=2 }, z = 3 }\n",
		"x = { é = 1, a = 2, _first = 3 }\n",
		"x = jsonencode({ z = [3,2,1], a = [{ z=1, a=2 }] })\n",
		"x = { for k, v in var.x : k => { z=v.z, a=v.a }... }\n",
		"x = [merge({ z=1,a=2 }, var.x...), -1, (2+3), true, null]\n",
		"x = \"%{ for x in var.x }${x}%{ endfor }\"\n",
		"resource \"x\" \"y\" {\nz=1\na=2\nlifecycle { prevent_destroy=true }\nprovisioner \"local-exec\" { command=\"first\" }\nprovisioner \"local-exec\" { command=\"second\" }\n}\n",
		"resource \"x\" \"y\" {\ndynamic \"rule\" {\nfor_each = [\"z\"]\ncontent { name = \"z\" }\n}\nrule { name = \"middle\" }\ndynamic \"rule\" {\nfor_each = [\"a\"]\ncontent { name = \"a\" }\n}\n}\n",
		"run \"z\" { command=apply }\nrun \"a\" { command=plan }\n",
		"resource \"z\" \"x\" {}\nunknown {}\nresource \"a\" \"x\" {}\n",
		"z=1\r\na=2\r\n",
		"# CR before end of file\r",
		"# CR runs\r\r\n",
		"A0=b\r",
		"A=1E000020000000\n",
		"value = { z = \"literal { text }\", a = true }\n",
		"locals { name = \"value\" }",
		" ",
		"a = 1\n ",
		"a = 1 ",
		"# Note\n  ",
	}
	for i, input := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) { verifyPreservation(t, []byte(input), Options{}) })
	}
}

func testSorting(t *testing.T, input, expected string) {
	t.Helper()
	if result := string(verifyPreservation(t, []byte(input), Options{})); result != expected {
		t.Errorf("Sorting failed.\nExpected:\n%s\nGot:\n%s", expected, result)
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
