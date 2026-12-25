#!/usr/bin/env bash
# Creates the role and databases for a locally installed Postgres (no Docker).
set -euo pipefail
PSQL=${PSQL:-psql}
$PSQL -d postgres -v ON_ERROR_STOP=1 <<SQL
DO \$\$ BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='moneyball') THEN
    CREATE ROLE moneyball LOGIN PASSWORD 'moneyball' CREATEDB;
  END IF;
END \$\$;
SQL
for db in moneyball moneyball_test; do
  $PSQL -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='$db'" | grep -q 1 || $PSQL -d postgres -c "CREATE DATABASE $db OWNER moneyball"
done
