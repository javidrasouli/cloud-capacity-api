#!/bin/sh
set -eu

: "${DATABASE_URL:?DATABASE_URL is required}"
migrations_dir=${MIGRATIONS_DIR:-$(dirname "$0")/../migrations}
baseline_version=20261126000100
tables='regions resource_pools products product_sales customers resource_quotas product_quotas customer_resource_usage customer_product_usage allocations idempotency_keys audit_events'

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

query() {
    psql -X -w -At -v ON_ERROR_STOP=1 --dbname="$1" -c "$2"
}

migration_state() {
    exists=$(query "$1" "SELECT to_regclass(format('%I.schema_migrations', current_schema())) IS NOT NULL")
    if [ "$exists" = t ]; then
        query "$1" "SELECT CASE WHEN bool_or(dirty) THEN 'dirty' WHEN count(*) > 1 THEN 'invalid' ELSE max(version)::text END FROM schema_migrations"
    fi
}

dump_schema() {
    database=$1
    output=$2
    schema=$(query "$database" 'SELECT quote_ident(current_schema())')
    [ -n "$schema" ] || fail "The connection has no current schema"
    set -- --dbname="$database" --schema-only --no-owner --no-privileges --strict-names
    for table in $tables; do
        set -- "$@" --table="$schema.$table"
    done
    pg_dump "$@" > "$output.raw"
    # New pg_dump clients generate a random restriction key.
    sed '/^--/d; /^\\restrict /d; /^\\unrestrict /d' "$output.raw" > "$output"
}

state=$(migration_state "$DATABASE_URL")
case $state in
    dirty|invalid) fail "Migration state is $state. Inspect the migration history before continuing." ;;
esac

case ${1:-up} in
    up)
        if [ -z "$state" ]; then
            legacy=$(query "$DATABASE_URL" "SELECT EXISTS (
                SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE n.nspname = current_schema()
                  AND c.relname = ANY(string_to_array('$tables', ' '))
            )")
            [ "$legacy" = f ] || fail "Unversioned capacity tables found. Follow the baseline procedure in the README."
        fi
        exec migrate -path "$migrations_dir" -database "$DATABASE_URL" up
        ;;
    baseline)
        : "${BASELINE_DATABASE_URL:?Set BASELINE_DATABASE_URL to a clean database migrated to the baseline version}"
        [ -z "$state" ] || fail "This database already has a migration version"
        candidate_state=$(migration_state "$BASELINE_DATABASE_URL")
        [ "$candidate_state" = "$baseline_version" ] || fail "Comparison database must be at version $baseline_version"
        tmp=$(mktemp -d)
        trap 'rm -rf "$tmp"' EXIT
        dump_schema "$BASELINE_DATABASE_URL" "$tmp/expected"
        dump_schema "$DATABASE_URL" "$tmp/actual"
        diff -u "$tmp/expected" "$tmp/actual" || fail "Legacy schema differs from the baseline"
        migrate -path "$migrations_dir" -database "$DATABASE_URL" force "$baseline_version"
        ;;
    *)
        fail "Usage: $0 [up|baseline]"
        ;;
esac
