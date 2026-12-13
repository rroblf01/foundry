# CLDR locale generator

Generates `formats/zz_locales_cldr.go` from the CLDR JSON packages. The
generated file is committed; the Go module does not depend on Node or CLDR.

The generator keeps the hand-curated locales in `formats/*.go` (they preserve
Django-compatible details such as Arabic number separators) and fills in every
remaining locale that has CLDR date data.

## Run

```sh
cd tools/genlocales
npm ci
npm run generate
cd ../..
gofmt -w formats/zz_locales_cldr.go
go test ./formats
```

The output is deterministic: locales are sorted and keys are lowercased so
`formats.ForLocale` can normalize `pt-BR`, `pt_BR` and `pt-br` to the same
entry.

## Data used

- `cldr-core`: available locales, first day of week, likely subtags.
- `cldr-dates-full`: Gregorian months, weekdays, day periods and patterns.
- `cldr-numbers-full`: decimal and grouping symbols.

CLDR patterns are translated to Foundry/Django date-format tokens. Literal text
is escaped so words such as Spanish `de` are not interpreted as format tokens.
