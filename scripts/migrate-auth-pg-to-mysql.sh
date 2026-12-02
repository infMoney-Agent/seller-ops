#!/usr/bin/env bash
set -euo pipefail

# Migrate seller_ops authentication data from PostgreSQL to MySQL 8.4 while
# preserving exact users.id, tenants.id, products.id, company_join_requests.id,
# memberships, invitations, and casdoor_org bindings.
#
# Usage:
#   PG_AUTH_URL="postgres://..." \
#   MYSQL_HOST=127.0.0.1 MYSQL_PORT=3306 MYSQL_USER=seller_app MYSQL_PASSWORD=... MYSQL_DATABASE=seller_ops \
#   bash scripts/migrate-auth-pg-to-mysql.sh [--verify-only]
#
# Optional:
#   BACKUP_DIR=/path/to/backup         (defaults to ./auth-migration-backup-<timestamp>)
#   PG_CASDOOR_URL="postgres://..."    (if set together with CASDOOR_MYSQL_*, also runs scripts/migrate-casdoor-pg-to-mysql.sh)
#   CASDOOR_MYSQL_DATABASE=casdoor     (if set without PG_CASDOOR_URL, still verifies global username constraints)

VERIFY_ONLY=0
if [[ "${1:-}" == "--verify-only" ]]; then
  VERIFY_ONLY=1
elif [[ $# -gt 0 ]]; then
  echo "Usage: $0 [--verify-only]" >&2
  exit 2
fi

: "${PG_AUTH_URL:?Set PG_AUTH_URL (PostgreSQL seller_ops connection URL)}"
: "${MYSQL_HOST:?Set MYSQL_HOST}"
: "${MYSQL_USER:?Set MYSQL_USER}"
: "${MYSQL_PASSWORD:?Set MYSQL_PASSWORD}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
MYSQL_DATABASE="${MYSQL_DATABASE:-seller_ops}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
SCHEMA_FILE="$REPO_ROOT/apps/auth/schema.sql"

for bin in psql pg_dump mysql sha256sum; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "Missing required CLI tool: $bin" >&2
    exit 1
  fi
done

mysql_cmd() {
  MYSQL_PWD="$MYSQL_PASSWORD" mysql \
    --host="$MYSQL_HOST" \
    --port="$MYSQL_PORT" \
    --user="$MYSQL_USER" \
    --default-character-set=utf8mb4 \
    "$@"
}

pg_query() {
  psql "$PG_AUTH_URL" -v ON_ERROR_STOP=1 -At -F $'\t' -c "$1"
}

# Compare canonical hex-encoded row checksums so client-side escaping (e.g. backslashes,
# tabs, newlines) and NULL vs empty string never cause false positives or misses.
compare_checksum() {
  local label=$1
  local pg_sql=$2
  local my_sql=$3
  local pg_hash my_hash
  pg_hash=$(pg_query "$pg_sql" | sha256sum | awk '{print $1}')
  my_hash=$(mysql_cmd -N -B "$MYSQL_DATABASE" -e "$my_sql" | sha256sum | awk '{print $1}')
  echo "  checksum[${label}] pg=${pg_hash} mysql=${my_hash}"
  if [[ "$pg_hash" != "$my_hash" ]]; then
    echo "ERROR: ${label} checksum mismatch between PostgreSQL and MySQL!" >&2
    exit 1
  fi
}

verify_parity() {
  echo "[verify] Checking row counts and exact hex-encoded field/ID parity between PostgreSQL and MySQL..."
  local tables=(tenants users memberships invitations products company_join_requests)
  for tbl in "${tables[@]}"; do
    local pg_count my_count
    pg_count=$(pg_query "SELECT COUNT(*) FROM ${tbl};")
    my_count=$(mysql_cmd -N -B "$MYSQL_DATABASE" -e "SELECT COUNT(*) FROM ${tbl};")
    echo "  table=${tbl} pg=${pg_count} mysql=${my_count}"
    if [[ "$pg_count" != "$my_count" ]]; then
      echo "ERROR: row count mismatch on ${tbl}: pg=${pg_count} mysql=${my_count}" >&2
      exit 1
    fi
  done

  compare_checksum "tenants" \
    "SELECT id,
       'V:' || LOWER(encode(convert_to(name, 'UTF8'), 'hex')),
       CASE WHEN casdoor_org IS NULL THEN '-' ELSE 'V:' || LOWER(encode(convert_to(casdoor_org, 'UTF8'), 'hex')) END
     FROM tenants ORDER BY id;" \
    "SELECT id,
       CONCAT('V:', LOWER(HEX(CONVERT(name USING utf8mb4)))),
       CASE WHEN casdoor_org IS NULL THEN '-' ELSE CONCAT('V:', LOWER(HEX(CONVERT(casdoor_org USING utf8mb4)))) END
     FROM tenants ORDER BY id;"

  compare_checksum "users" \
    "SELECT id,
       'V:' || LOWER(encode(convert_to(issuer, 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(subject, 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(email, 'UTF8'), 'hex')),
       CASE WHEN email_verified THEN 1 ELSE 0 END,
       'V:' || LOWER(encode(convert_to(name, 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(casdoor_org, 'UTF8'), 'hex'))
     FROM users ORDER BY id;" \
    "SELECT id,
       CONCAT('V:', LOWER(HEX(CONVERT(issuer USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(subject USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(email USING utf8mb4)))),
       IF(email_verified, 1, 0),
       CONCAT('V:', LOWER(HEX(CONVERT(name USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(casdoor_org USING utf8mb4))))
     FROM users ORDER BY id;"

  compare_checksum "memberships" \
    "SELECT tenant_id, user_id,
       'V:' || LOWER(encode(convert_to(role, 'UTF8'), 'hex'))
     FROM memberships ORDER BY tenant_id, user_id;" \
    "SELECT tenant_id, user_id,
       CONCAT('V:', LOWER(HEX(CONVERT(role USING utf8mb4))))
     FROM memberships ORDER BY tenant_id, user_id;"

  compare_checksum "products" \
    "SELECT tenant_id, id,
       'V:' || LOWER(encode(convert_to(name, 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(category, 'UTF8'), 'hex')),
       to_char(price, 'FM999999999990.00'),
       'V:' || LOWER(encode(convert_to(description, 'UTF8'), 'hex')),
       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
       to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')
     FROM products ORDER BY tenant_id, id;" \
    "SELECT tenant_id, id,
       CONCAT('V:', LOWER(HEX(CONVERT(name USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(category USING utf8mb4)))),
       CAST(price AS CHAR),
       CONCAT('V:', LOWER(HEX(CONVERT(description USING utf8mb4)))),
       DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s.%f'),
       DATE_FORMAT(updated_at, '%Y-%m-%d %H:%i:%s.%f')
     FROM products ORDER BY tenant_id, id;"

  compare_checksum "invitations" \
    "SELECT LOWER(encode(token_hash, 'hex')), tenant_id,
       'V:' || LOWER(encode(convert_to(email, 'UTF8'), 'hex')),
       to_char(expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
       CASE WHEN accepted_at IS NULL THEN '-' ELSE to_char(accepted_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') END,
       CASE WHEN revoked_at IS NULL THEN '-' ELSE to_char(revoked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') END
     FROM invitations ORDER BY LOWER(encode(token_hash, 'hex'));" \
    "SELECT LOWER(HEX(token_hash)), tenant_id,
       CONCAT('V:', LOWER(HEX(CONVERT(email USING utf8mb4)))),
       DATE_FORMAT(expires_at, '%Y-%m-%d %H:%i:%s.%f'),
       CASE WHEN accepted_at IS NULL THEN '-' ELSE DATE_FORMAT(accepted_at, '%Y-%m-%d %H:%i:%s.%f') END,
       CASE WHEN revoked_at IS NULL THEN '-' ELSE DATE_FORMAT(revoked_at, '%Y-%m-%d %H:%i:%s.%f') END
     FROM invitations ORDER BY LOWER(HEX(token_hash));"

  compare_checksum "company_join_requests" \
    "SELECT id, tenant_id, user_id,
       'V:' || LOWER(encode(convert_to(state, 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(note, 'UTF8'), 'hex')),
       COALESCE(decided_by::text, '-'),
       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
       CASE WHEN decided_at IS NULL THEN '-' ELSE to_char(decided_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US') END
     FROM company_join_requests ORDER BY id;" \
    "SELECT id, tenant_id, user_id,
       CONCAT('V:', LOWER(HEX(CONVERT(state USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(note USING utf8mb4)))),
       COALESCE(CAST(decided_by AS CHAR), '-'),
       DATE_FORMAT(created_at, '%Y-%m-%d %H:%i:%s.%f'),
       CASE WHEN decided_at IS NULL THEN '-' ELSE DATE_FORMAT(decided_at, '%Y-%m-%d %H:%i:%s.%f') END
     FROM company_join_requests ORDER BY id;"

  echo "[verify] seller_ops ID, field, and identity binding parity OK."

  if [[ -n "${PG_CASDOOR_URL:-}" ]]; then
    bash "$SCRIPT_DIR/migrate-casdoor-pg-to-mysql.sh" --verify-only
  elif [[ -n "${CASDOOR_MYSQL_DATABASE:-}" ]]; then
    local idx_count trig_count
    idx_count=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'user' AND index_name = 'seller_ops_user_name_unique';")
    trig_count=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE() AND trigger_name IN ('seller_ops_user_name_insert', 'seller_ops_user_name_update');")
    if [[ "$idx_count" -lt 1 || "$trig_count" -lt 2 ]]; then
      echo "ERROR: Casdoor global username uniqueness constraints missing in ${CASDOOR_MYSQL_DATABASE} (index=${idx_count}, triggers=${trig_count}). Apply apps/auth/casdoor/global-usernames.mysql.sql first." >&2
      exit 1
    fi
    echo "[verify] Casdoor global username uniqueness constraints OK."
  fi
}

if [[ "$VERIFY_ONLY" -eq 1 ]]; then
  verify_parity
  exit 0
fi

BACKUP_DIR="${BACKUP_DIR:-$PWD/auth-migration-backup-$(date -u +%Y%m%dT%H%M%SZ)}"
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

echo "[1/5] Backing up PostgreSQL seller_ops to $BACKUP_DIR/pg_seller_ops.sql ..."
pg_dump --format=plain --no-owner --no-privileges "$PG_AUTH_URL" >"$BACKUP_DIR/pg_seller_ops.sql"

echo "[2/5] Initializing MySQL schema from $SCHEMA_FILE ..."
mysql_cmd "$MYSQL_DATABASE" <"$SCHEMA_FILE"

echo "[3/5] Checking target MySQL tables are empty (fail-closed) ..."
existing_rows=$(mysql_cmd -N -B "$MYSQL_DATABASE" -e "SELECT (SELECT COUNT(*) FROM tenants) + (SELECT COUNT(*) FROM users) + (SELECT COUNT(*) FROM memberships) + (SELECT COUNT(*) FROM invitations) + (SELECT COUNT(*) FROM products) + (SELECT COUNT(*) FROM company_join_requests);")
if [[ "$existing_rows" != "0" ]]; then
  echo "ERROR: Target MySQL database '$MYSQL_DATABASE' already contains $existing_rows rows. Aborting to prevent overwriting live data." >&2
  exit 1
fi

echo "[4/5] Exporting PostgreSQL rows and importing into MySQL in a single transaction ..."
SQL_OUT="$BACKUP_DIR/mysql_import.sql"
{
  echo "SET SESSION time_zone = '+00:00';"
  echo "SET SESSION sql_mode = 'STRICT_TRANS_TABLES,NO_ENGINE_SUBSTITUTION';"
  echo "SET FOREIGN_KEY_CHECKS = 0;"
  echo "START TRANSACTION;"

  # Encode UTF-8 strings via hex + CONVERT(UNHEX(...) USING utf8mb4) to avoid
  # any PostgreSQL/MySQL quoting or backslash escaping differences.
  pg_query "SELECT format(
    'INSERT INTO tenants (id, name, casdoor_org) VALUES (%s, CONVERT(UNHEX(''%s'') USING utf8mb4), %s);',
    id,
    encode(convert_to(name, 'UTF8'), 'hex'),
    CASE WHEN casdoor_org IS NULL THEN 'NULL' ELSE format('CONVERT(UNHEX(''%s'') USING utf8mb4)', encode(convert_to(casdoor_org, 'UTF8'), 'hex')) END
  ) FROM tenants ORDER BY id;"

  pg_query "SELECT format(
    'INSERT INTO users (id, issuer, subject, email, email_verified, name, casdoor_org) VALUES (%s, CONVERT(UNHEX(''%s'') USING utf8mb4), CONVERT(UNHEX(''%s'') USING utf8mb4), CONVERT(UNHEX(''%s'') USING utf8mb4), %s, CONVERT(UNHEX(''%s'') USING utf8mb4), CONVERT(UNHEX(''%s'') USING utf8mb4));',
    id,
    encode(convert_to(issuer, 'UTF8'), 'hex'),
    encode(convert_to(subject, 'UTF8'), 'hex'),
    encode(convert_to(email, 'UTF8'), 'hex'),
    CASE WHEN email_verified THEN '1' ELSE '0' END,
    encode(convert_to(name, 'UTF8'), 'hex'),
    encode(convert_to(casdoor_org, 'UTF8'), 'hex')
  ) FROM users ORDER BY id;"

  pg_query "SELECT format(
    'INSERT INTO memberships (tenant_id, user_id, role) VALUES (%s, %s, CONVERT(UNHEX(''%s'') USING utf8mb4));',
    tenant_id,
    user_id,
    encode(convert_to(role, 'UTF8'), 'hex')
  ) FROM memberships ORDER BY tenant_id, user_id;"

  pg_query "SELECT format(
    'INSERT INTO invitations (token_hash, tenant_id, email, expires_at, accepted_at, revoked_at) VALUES (UNHEX(''%s''), %s, CONVERT(UNHEX(''%s'') USING utf8mb4), ''%s'', %s, %s);',
    encode(token_hash, 'hex'),
    tenant_id,
    encode(convert_to(email, 'UTF8'), 'hex'),
    to_char(expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
    CASE WHEN accepted_at IS NULL THEN 'NULL' ELSE format('''%s''', to_char(accepted_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')) END,
    CASE WHEN revoked_at IS NULL THEN 'NULL' ELSE format('''%s''', to_char(revoked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')) END
  ) FROM invitations;"

  pg_query "SELECT format(
    'INSERT INTO products (tenant_id, id, name, category, price, description, created_at, updated_at) VALUES (%s, %s, CONVERT(UNHEX(''%s'') USING utf8mb4), CONVERT(UNHEX(''%s'') USING utf8mb4), %s, CONVERT(UNHEX(''%s'') USING utf8mb4), ''%s'', ''%s'');',
    tenant_id,
    id,
    encode(convert_to(name, 'UTF8'), 'hex'),
    encode(convert_to(category, 'UTF8'), 'hex'),
    price,
    encode(convert_to(description, 'UTF8'), 'hex'),
    to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
    to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')
  ) FROM products ORDER BY id;"

  pg_query "SELECT format(
    'INSERT INTO company_join_requests (id, tenant_id, user_id, state, note, decided_by, created_at, decided_at) VALUES (%s, %s, %s, CONVERT(UNHEX(''%s'') USING utf8mb4), CONVERT(UNHEX(''%s'') USING utf8mb4), %s, ''%s'', %s);',
    id,
    tenant_id,
    user_id,
    encode(convert_to(state, 'UTF8'), 'hex'),
    encode(convert_to(note, 'UTF8'), 'hex'),
    CASE WHEN decided_by IS NULL THEN 'NULL' ELSE decided_by::text END,
    to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US'),
    CASE WHEN decided_at IS NULL THEN 'NULL' ELSE format('''%s''', to_char(decided_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.US')) END
  ) FROM company_join_requests ORDER BY id;"

  echo "COMMIT;"
  echo "SET FOREIGN_KEY_CHECKS = 1;"

  # Advance AUTO_INCREMENT past migrated IDs so new inserts never collide.
  for tbl in tenants users products company_join_requests; do
    max_id=$(pg_query "SELECT COALESCE(MAX(id), 0) FROM ${tbl};")
    next_id=$((max_id + 1))
    echo "ALTER TABLE ${tbl} AUTO_INCREMENT = ${next_id};"
  done
} >"$SQL_OUT"

mysql_cmd "$MYSQL_DATABASE" <"$SQL_OUT"

if [[ -n "${PG_CASDOOR_URL:-}" ]]; then
  echo "[4.5/5] Migrating Casdoor database from PostgreSQL to MySQL..."
  BACKUP_DIR="$BACKUP_DIR" bash "$SCRIPT_DIR/migrate-casdoor-pg-to-mysql.sh"
fi

echo "[5/5] Verifying migrated data..."
verify_parity
echo "Migration complete. Backup preserved in: $BACKUP_DIR"
