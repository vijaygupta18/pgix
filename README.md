# pgix

**pgix** is a read-only Postgres index advisor. Point it at any database and it
will:

- recommend **missing indexes** ranked by estimated benefit, derived from
  `pg_stat_statements` (or a sampled workload) and planner statistics;
- report **unused indexes** (summing usage across a primary and its replicas,
  so an index that only serves replica traffic is never flagged);
- report **duplicate and redundant indexes** (exact matches and prefix
  redundancy);
- optionally **validate** recommendations with [hypopg](https://github.com/HypoPG/hypopg)
  hypothetical indexes when the extension is available.

pgix never creates, drops or alters anything. Every session is opened with
`default_transaction_read_only = on`, and the only DDL it ever produces is
`CREATE INDEX CONCURRENTLY` text for you to review.

## Install

```sh
go install github.com/pgix/pgix@latest
```

## Quick start

```sh
export PGIX_DSNS="postgres://user:pass@primary:5432/app"
pgix check              # doctor: version, privileges, extensions, stats age
pgix analyze            # ranked missing-index recommendations
pgix unused             # indexes with zero scans across all nodes
pgix duplicates         # redundant indexes
pgix analyze --format sql > indexes.sql
```

Add replicas with repeated `--dsn` flags; the primary is detected with
`pg_is_in_recovery()` and counters are summed across nodes.

## Requirements

- PostgreSQL 12 or newer.
- A role that can read `pg_stat_*` views (`pg_read_all_stats` or superuser is
  recommended so statement text is visible for all users).
- Optional: `pg_stat_statements` for query-level advice, `hypopg` for
  validation.

## Development

```sh
make build            # bin/pgix
make test             # unit tests
make test-integration # requires Docker (testcontainers) or PGIX_TEST_DSN
make lint             # golangci-lint
```

## License

MIT — see [LICENSE](LICENSE).
