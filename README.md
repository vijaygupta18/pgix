# pgix

Find the indexes your PostgreSQL queries are missing, and prove each one
against the planner before you create it.

pgix reads your query statistics, works out which indexes would help, and
checks its own suggestions by asking PostgreSQL what it would do if the index
existed. It also finds indexes nobody uses and indexes that duplicate each
other.

It only ever reads. pgix never creates, drops or alters anything, and a test
in this repository fails the build if that ever stops being true.

```
$ pgix analyze --dsn postgres://user@host/app

3 recommendation(s):

#  TABLE          INDEX                                        EST SIZE  CONF  VALIDATED
1  shop.events    (customer_id, event_type, occurred_at DESC)  49.8 MB   high  yes
2  shop.orders    (customer_id, created_at DESC)               3.9 MB    high  yes
3  shop.products  (sku)                                        160.0 KB  high  yes

[1] CREATE INDEX CONCURRENTLY IF NOT EXISTS events_customer_id_event_type_occurred_at_idx
  ON shop.events USING btree (customer_id, event_type, occurred_at DESC);
    note: table has 7.4k sequential scans reading 4.1G rows
    note: 4.1k calls across 1 query in the statistics window
    note: planner confirms cost falls from 23972 to 4 for a covered query
```

## Why another index advisor

**It is safe to point at production.** Every statement pgix issues goes
through a duty-cycle limiter that holds it to about one percent of any one
server's time. An expensive collection buys a proportionally longer pause, so
a slow server is polled less often without anyone tuning anything. The live
view never calls the on-disk size functions, which cost fifteen times more
than the same information taken from the planner's own page counts.

**It understands replicas.** Statistics counters are per instance. Give pgix
your primary and its replicas and it sums them, so an index used only on one
replica is not reported as unused, and a table scanned on three replicas is
correctly seen as under three times the pressure.

**It works without extensions.** `pg_stat_statements` is used when present.
Where it is not, `pgix sample` watches `pg_stat_activity` instead. `hypopg`
confirms recommendations when available; without it you get the same
recommendations as cost-model estimates, clearly labelled.

**It explains itself.** Every recommendation lists the queries it would help,
how selective it expects to be, what the planner said, and what the index
would cost to maintain.

## Install

The quickest way is the container, which needs nothing else installed:

```
docker run -d --name pgix -p 127.0.0.1:8777:8777 \
  -v pgix-data:/var/lib/pgix -e PGIX_TOKEN=pick-something \
  vijaygupta18/pgix:latest
```

Then open `http://127.0.0.1:8777/?token=pick-something`.

This repository has a script that does the same thing and remembers the
token for you:

```
./scripts/run.sh          # pull, start, and print the URL
./scripts/run.sh --logs   # follow the output
./scripts/run.sh --stop   # stop it, keeping your configured databases
```

The volume matters. pgix keeps the databases you configure and the analyses it
has run on disk, so without it a restart loses everything you set up.

To build from source instead:

```
go install github.com/pgix/pgix@latest
```

It is a single static binary with no runtime to install.

## Use

```
pgix check      --dsn postgres://user@host/db   # can pgix work here?
pgix analyze    --dsn postgres://user@host/db   # what indexes are missing?
pgix unused     --dsn postgres://user@host/db   # what can I drop?
pgix duplicates --dsn postgres://user@host/db   # what is redundant?
pgix sample     --dsn postgres://user@host/db   # record the workload without pg_stat_statements
pgix serve                                      # the web interface
```

### Without pg_stat_statements

That extension needs a line in `postgresql.conf` and a restart, which on a
managed service can mean a maintenance window. Where it is missing, record the
workload by watching what is running:

```
pgix sample  --dsn ... --duration 10m --out workload.json.gz
pgix analyze --dsn ... --workload workload.json.gz
```

A query that runs constantly appears in most samples; one that runs rarely
appears in few. The counts are estimates rather than exact call counts, and
every recommendation built from them is marked with lower confidence.

### Checking a recommendation yourself

```
pgix explain-candidate --dsn ... \
  --index "shop.orders(customer_id, created_at DESC)" \
  --query "SELECT id FROM shop.orders WHERE customer_id = 42 ORDER BY created_at DESC LIMIT 20"
```

It creates the index hypothetically and prints the plan with and without it,
which answers the only question that matters: would the planner use this?

Pass `--dsn` once per node to analyse a primary and its replicas together:

```
pgix analyze \
  --dsn postgres://user@primary/app \
  --dsn postgres://user@replica-1/app \
  --dsn postgres://user@replica-2/app
```

Output is a table by default. `--format json`, `--format markdown` and
`--format sql` are also available; the SQL form emits the `CREATE INDEX`
statements with any drops commented out, so running the file by accident
cannot remove anything.

### The web interface

```
pgix serve --open
```

Add as many databases as you like, watch sequential-scan pressure as it
happens, and run an analysis when something looks wrong. Analysis can also
run on a schedule.

It listens on loopback only, because the configuration holds database
credentials and there are no user accounts. Exposing it on a network address
requires `--allow-remote`, which turns on token authentication.

## What the database needs

| | Needed for |
|---|---|
| A role that can read statistics | Everything. `pg_read_all_stats` is enough; superuser is not required |
| `pg_stat_statements` | Seeing which queries run, and therefore recommending indexes |
| `hypopg` | Confirming recommendations against the planner |

Without `pg_stat_statements`, unused and duplicate index detection still work,
and `pgix sample` can build a workload picture by watching active queries.

To install them:

```sql
-- in postgresql.conf, then restart
shared_preload_libraries = 'pg_stat_statements'

CREATE EXTENSION pg_stat_statements;
CREATE EXTENSION hypopg;
```

## How it decides

1. Read table, index and column statistics, plus the workload.
2. Parse each statement with the real PostgreSQL grammar, extracting the
   columns used in `WHERE`, joins and `ORDER BY`.
3. Propose indexes: equality columns first, ordered most selective first, then
   at most one range column, then the sort columns.
4. Merge the proposals, discarding any that an existing index already covers
   or that another proposal subsumes.
5. Score each against the planner's own cost constants, weighing the saving
   against what the index costs to maintain on every write.
6. Where `hypopg` is available, create each one hypothetically and re-plan the
   affected queries. Anything the planner declines to use is demoted and
   labelled, however good its estimate looked.

Step six matters more than it sounds. A cost model can be confident and wrong,
and an index nobody uses still costs disk and write throughput forever.

## Keeping credentials out of the configuration

The web interface stores connection strings in
`~/.config/pgix/config.json`, written owner-only. To keep the password out of
that file, reference an environment variable:

```
postgres://app:${PGPASSWORD}@db.internal:5432/orders
```

Where the file must carry its own passwords, such as on a volume that gets
snapshotted, set `PGIX_CONFIG_KEY` and pgix will encrypt it at rest with
AES-256-GCM. That is the second line of defence; the first is not writing the
secret down at all.

## Trying it out

Against the [pagila](https://github.com/devrimgunduz/pagila) sample database:

```
createdb pagila && psql pagila -f pagila-schema.sql -f pagila-data.sql
psql pagila -c 'DROP INDEX idx_fk_customer_id'
psql pagila -c 'SELECT count(*) FROM rental WHERE customer_id = 42' # a few times
pgix analyze --dsn postgres://localhost/pagila --min-rows 1000
```

The repository also ships a fixture: a ten table shop schema, a data
generator and a workload runner.

```
docker compose -f docker/compose.yml up -d --wait
export DSN=postgres://pgix:pgix@localhost:5499/pgix
psql "$DSN" -f testdata/ecommerce/schema.sql
cd testdata/ecommerce
go run ./gen -dsn "$DSN" -scale 1
go run ./workload -dsn "$DSN" -duration 30s
pgix analyze --dsn "$DSN"
```

The schema deliberately omits three indexes. pgix should recommend exactly
those three and nothing else.

## Development

```
make build   # build the binary
make test    # unit tests
```

The web interface has its own notes and a browser-driven test in
[web/README.md](web/README.md).

## Running it on Kubernetes

```
./scripts/deploy.sh --image vijaygupta18/pgix:latest
```

It prints the cluster and namespace it is about to change and waits for you to
confirm, then applies a single replica with a persistent volume and waits for
the rollout. Add `--dry-run` to see the manifests without applying anything.

The service is deliberately `ClusterIP`. pgix holds database credentials and
has no user accounts, so reaching it should take a port-forward or an ingress
with authentication in front of it:

```
kubectl -n pgix port-forward svc/pgix 8777:8777
```

Put database passwords in the secret rather than in connection strings, so the
volume that gets snapshotted holds nothing sensitive:

```
kubectl -n pgix patch secret pgix --type merge \
  -p '{"stringData":{"PGPASSWORD_PROD":"..."}}'
```

then use `postgres://user:${PGPASSWORD_PROD}@host:5432/dbname`.

## Licence

MIT.
