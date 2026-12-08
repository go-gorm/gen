# Test Guide

Run the database-free generation checks and SQLite runtime contracts from the
repository root:

```bash
go -C tests test -race -count=1 ./generation/... ./internal/golden/... ./runtime/...
```

The runtime contracts execute both ordinary and generic generated DAOs, including
parameterized grouping, batch errors, and concurrent branches from a shared DAO.
The checked-in fixtures must match the generator. Regenerate them from `tests/`:

```bash
go run ./cmd/generate-runtime-fixture
go run ./cmd/generate-runtime-fixture -generic -out fixture/querygeneric
```

The MySQL contracts also regenerate and compare the fixtures in `.expect/`.
Start the disposable database, then run the suite from the repository root:

```bash
docker compose -f tests/docker-compose.yml up -d
GORM_DIALECT=mysql ./tests/test.sh
```

Set `GEN_DSN` to override the local MySQL connection. Without `GORM_DIALECT`, local
`go -C tests test ./...` skips the root MySQL contract package; it still runs the
SQLite runtime and generation packages.
