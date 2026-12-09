module github.com/chris-pasquali/bookkeeping-factory

go 1.22

require (
	github.com/jackc/pgx/v5 v5.7.2
	github.com/oklog/ulid/v2 v2.1.0
	github.com/shopspring/decimal v1.4.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	golang.org/x/crypto v0.31.0 // indirect
	golang.org/x/sync v0.10.0 // indirect
	golang.org/x/text v0.21.0 // indirect
)

// Upstream gopkg.in/yaml.v3 v3.0.1 has no go version. Importing it makes the
// module graph eager and go mod tidy then resolves a test dependency that
// needs Go 1.25. This copy is that release, with the tests left out.
replace gopkg.in/yaml.v3 => ./third_party/yaml.v3
