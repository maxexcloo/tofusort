# tofusort

Sorts OpenTofu and Terraform HCL files (`.tf` and `.tfvars`, not JSON
configuration).

## Installation

```bash
go install github.com/maxexcloo/tofusort/cmd/tofusort@latest
```

Or run the container image:

```bash
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/workspace" -w /workspace ghcr.io/maxexcloo/tofusort sort main.tf
```

## Usage

```bash
tofusort sort [-r] [--dry-run] [--identifiers-first] <path>...
tofusort check [-r] [--identifiers-first] <path>...
```

Run `tofusort --help` for flag descriptions. `check` exits non-zero for
unsorted, invalid or inaccessible inputs.

## Sorting Rules

In top-level `data`, `module`, `provider` and `resource` blocks, leading
meta-arguments (`source`, `version`, `count`, `for_each`, `provider`) come first
and `depends_on` follows the other attributes. Other attributes and literal
object keys sort alphabetically, single-line values before multiline ones,
followed by nested blocks in their original order. List elements, function
arguments and objects with computed keys keep their order.

Top-level blocks are ordered `terraform`, `provider`, `variable`, `locals`,
`data`, `resource`, `module`, `output`, then by label; unknown block types stay
in place. Comments stay with the entry they precede or trail, and detached
comments act as boundaries that entries never cross.

## Development

Install the [shared Mise configuration](https://github.com/maxexcloo/dotfiles#shared-tools--tasks)
before running local Mise tasks.

```bash
mise install
mise run build
mise run check
mise run fmt

# Exercise an external HCL corpus without modifying it
TOFUSORT_CORPUS="$PWD/../homelab" mise exec -- go test ./internal/sorter -run TestExternalCorpus -v

# Explore parser and sorting edge cases
mise exec -- go test ./internal/sorter -run '^$' -fuzz FuzzSortPreservesStructure -fuzztime=30s
```

## Licence

AGPL-3.0 - see [LICENSE](LICENSE).
