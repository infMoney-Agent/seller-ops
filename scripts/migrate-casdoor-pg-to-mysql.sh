#!/usr/bin/env bash
set -euo pipefail

# Migrate Casdoor historical data (organizations, applications, users, certs,
# providers, roles, permissions, etc.) from PostgreSQL to MySQL 8.4, install
# MySQL global username uniqueness constraints, and verify hex-encoded parity.
#
# Precondition:
#   Start Casdoor once against the empty MySQL `casdoor` database so XORM
#   initializes the exact table schema, then stop Casdoor before running this
#   script so writes are frozen.
#
# Usage:
#   PG_CASDOOR_URL="postgres://..." \
#   MYSQL_HOST=127.0.0.1 MYSQL_PORT=3306 \
#   CASDOOR_MYSQL_USER=casdoor CASDOOR_MYSQL_PASSWORD=... CASDOOR_MYSQL_DATABASE=casdoor \
#   bash scripts/migrate-casdoor-pg-to-mysql.sh [--verify-only]

VERIFY_ONLY=0
if [[ "${1:-}" == "--verify-only" ]]; then
  VERIFY_ONLY=1
elif [[ $# -gt 0 ]]; then
  echo "Usage: $0 [--verify-only]" >&2
  exit 2
fi

: "${PG_CASDOOR_URL:?Set PG_CASDOOR_URL (PostgreSQL casdoor connection URL)}"
: "${MYSQL_HOST:?Set MYSQL_HOST}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
CASDOOR_MYSQL_USER="${CASDOOR_MYSQL_USER:-${MYSQL_USER:-casdoor}}"
CASDOOR_MYSQL_PASSWORD="${CASDOOR_MYSQL_PASSWORD:-${MYSQL_PASSWORD:?Set CASDOOR_MYSQL_PASSWORD or MYSQL_PASSWORD}}"
CASDOOR_MYSQL_DATABASE="${CASDOOR_MYSQL_DATABASE:-casdoor}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
GLOBAL_USERNAMES_SQL="$REPO_ROOT/apps/auth/casdoor/global-usernames.mysql.sql"

for bin in psql pg_dump mysql sha256sum; do
  if ! command -v "$bin" >/dev/null 2>&1; then
    echo "Missing required CLI tool: $bin" >&2
    exit 1
  fi
done

mysql_cmd() {
  MYSQL_PWD="$CASDOOR_MYSQL_PASSWORD" mysql \
    --host="$MYSQL_HOST" \
    --port="$MYSQL_PORT" \
    --user="$CASDOOR_MYSQL_USER" \
    --default-character-set=utf8mb4 \
    "$@"
}

pg_query() {
  psql "$PG_CASDOOR_URL" -v ON_ERROR_STOP=1 -At -F $'\t' -c "$1"
}

check_schema_ready() {
  local core_tables=(organization application user cert)
  for tbl in "${core_tables[@]}"; do
    local exists
    exists=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = '${tbl}';")
    if [[ "$exists" != "1" ]]; then
      echo "ERROR: Target MySQL Casdoor table '${tbl}' does not exist in '${CASDOOR_MYSQL_DATABASE}'." >&2
      echo "Start Casdoor once against the empty MySQL database to initialize its schema, stop Casdoor, then re-run this script." >&2
      exit 1
    fi
  done
}

list_common_tables() {
  local pg_tables my_tables
  pg_tables=$(pg_query "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY table_name;")
  my_tables=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' ORDER BY table_name;")
  comm -12 <(printf '%s\n' "$pg_tables" | sort) <(printf '%s\n' "$my_tables" | sort)
}

compare_checksum() {
  local label=$1
  local pg_sql=$2
  local my_sql=$3
  local pg_hash my_hash
  pg_hash=$(pg_query "$pg_sql" | sha256sum | awk '{print $1}')
  my_hash=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "$my_sql" | sha256sum | awk '{print $1}')
  echo "  casdoor checksum[${label}] pg=${pg_hash} mysql=${my_hash}"
  if [[ "$pg_hash" != "$my_hash" ]]; then
    echo "ERROR: Casdoor ${label} checksum mismatch between PostgreSQL and MySQL!" >&2
    exit 1
  fi
}

verify_casdoor() {
  check_schema_ready
  echo "[verify:casdoor] Checking table row counts and hex-encoded entity checksums..."
  while IFS= read -r tbl; do
    [[ -n "$tbl" ]] || continue
    local pg_count my_count
    pg_count=$(pg_query "SELECT COUNT(*) FROM \"${tbl}\";")
    my_count=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM \`${tbl}\`;")
    if [[ "$pg_count" != "$my_count" ]]; then
      echo "ERROR: Casdoor table '${tbl}' row count mismatch: pg=${pg_count} mysql=${my_count}" >&2
      exit 1
    fi
  done < <(list_common_tables)

  compare_checksum "organization" \
    "SELECT
       'V:' || LOWER(encode(convert_to(COALESCE(owner, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(name, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(display_name, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(default_application, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(password_type, ''), 'UTF8'), 'hex'))
     FROM \"organization\" ORDER BY owner, name;" \
    "SELECT
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`owner\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`name\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`display_name\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`default_application\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`password_type\`, '') USING utf8mb4))))
     FROM \`organization\` ORDER BY \`owner\`, \`name\`;"

  compare_checksum "application" \
    "SELECT
       'V:' || LOWER(encode(convert_to(COALESCE(owner, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(name, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(organization, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(client_id, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(client_secret, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(redirect_uris, ''), 'UTF8'), 'hex'))
     FROM \"application\" ORDER BY owner, name;" \
    "SELECT
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`owner\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`name\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`organization\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`client_id\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`client_secret\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`redirect_uris\`, '') USING utf8mb4))))
     FROM \`application\` ORDER BY \`owner\`, \`name\`;"

  compare_checksum "user" \
    "SELECT
       'V:' || LOWER(encode(convert_to(COALESCE(owner, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(name, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(id, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(email, ''), 'UTF8'), 'hex')),
       CASE WHEN email_verified THEN 1 ELSE 0 END,
       CASE WHEN is_admin THEN 1 ELSE 0 END,
       'V:' || LOWER(encode(convert_to(COALESCE(password_type, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(password, ''), 'UTF8'), 'hex'))
     FROM \"user\" ORDER BY owner, name;" \
    "SELECT
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`owner\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`name\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`id\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`email\`, '') USING utf8mb4)))),
       IF(email_verified, 1, 0),
       IF(is_admin, 1, 0),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`password_type\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`password\`, '') USING utf8mb4))))
     FROM \`user\` ORDER BY \`owner\`, \`name\`;"

  compare_checksum "cert" \
    "SELECT
       'V:' || LOWER(encode(convert_to(COALESCE(owner, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(name, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(scope, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(type, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(certificate, ''), 'UTF8'), 'hex')),
       'V:' || LOWER(encode(convert_to(COALESCE(private_key, ''), 'UTF8'), 'hex'))
     FROM \"cert\" ORDER BY owner, name;" \
    "SELECT
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`owner\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`name\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`scope\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`type\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`certificate\`, '') USING utf8mb4)))),
       CONCAT('V:', LOWER(HEX(CONVERT(COALESCE(\`private_key\`, '') USING utf8mb4))))
     FROM \`cert\` ORDER BY \`owner\`, \`name\`;"

  local idx_count trig_count
  idx_count=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'user' AND index_name = 'seller_ops_user_name_unique';")
  trig_count=$(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE() AND trigger_name IN ('seller_ops_user_name_insert', 'seller_ops_user_name_update');")
  if [[ "$idx_count" -lt 1 || "$trig_count" -lt 2 ]]; then
    echo "ERROR: Casdoor global username uniqueness constraints missing in ${CASDOOR_MYSQL_DATABASE} (index=${idx_count}, triggers=${trig_count})." >&2
    exit 1
  fi
  echo "[verify:casdoor] All Casdoor tables, OIDC configs, users, certs, and global username constraints OK."
}

if [[ "$VERIFY_ONLY" -eq 1 ]]; then
  verify_casdoor
  exit 0
fi

check_schema_ready

BACKUP_DIR="${BACKUP_DIR:-$PWD/auth-migration-backup-$(date -u +%Y%m%dT%H%M%SZ)}"
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"

echo "[casdoor 1/4] Backing up PostgreSQL casdoor to $BACKUP_DIR/pg_casdoor.sql ..."
pg_dump --format=plain --no-owner --no-privileges "$PG_CASDOOR_URL" >"$BACKUP_DIR/pg_casdoor.sql"

echo "[casdoor 2/4] Generating lossless MySQL import for all common Casdoor tables ..."
SQL_OUT="$BACKUP_DIR/mysql_casdoor_import.sql"
{
  echo "SET SESSION time_zone = '+00:00';"
  echo "SET SESSION sql_mode = 'NO_ENGINE_SUBSTITUTION';"
  echo "SET FOREIGN_KEY_CHECKS = 0;"
  echo "DROP TRIGGER IF EXISTS seller_ops_user_name_insert;"
  echo "DROP TRIGGER IF EXISTS seller_ops_user_name_update;"
  echo "START TRANSACTION;"

  while IFS= read -r tbl; do
    [[ -n "$tbl" ]] || continue
    # Collect non-generated MySQL columns intersected with PostgreSQL columns.
    mapfile -t my_cols < <(mysql_cmd -N -B "$CASDOOR_MYSQL_DATABASE" -e "SELECT column_name FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = '${tbl}' AND extra NOT LIKE '%GENERATED%' ORDER BY ordinal_position;")
    declare -A pg_col_types=()
    while IFS=$'\t' read -r cname dtype; do
      [[ -n "$cname" ]] || continue
      pg_col_types["$cname"]="$dtype"
    done < <(pg_query "SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = 'public' AND table_name = '${tbl}';")

    col_list=""
    val_exprs=""
    for col in "${my_cols[@]}"; do
      [[ -n "${pg_col_types[$col]:-}" ]] || continue
      dtype="${pg_col_types[$col]}"
      [[ -n "$col_list" ]] && col_list+=", "
      col_list+="\`${col}\`"
      [[ -n "$val_exprs" ]] && val_exprs+=" || ', ' || "
      case "$dtype" in
        boolean)
          val_exprs+="CASE WHEN \"${col}\" IS NULL THEN 'NULL' WHEN \"${col}\" THEN '1' ELSE '0' END"
          ;;
        smallint|integer|bigint|numeric|real|"double precision")
          val_exprs+="CASE WHEN \"${col}\" IS NULL THEN 'NULL' ELSE \"${col}\"::text END"
          ;;
        bytea)
          val_exprs+="CASE WHEN \"${col}\" IS NULL THEN 'NULL' ELSE 'UNHEX(''' || encode(\"${col}\", 'hex') || ''')' END"
          ;;
        *)
          val_exprs+="CASE WHEN \"${col}\" IS NULL THEN 'NULL' ELSE 'CONVERT(UNHEX(''' || encode(convert_to(\"${col}\"::text, 'UTF8'), 'hex') || ''') USING utf8mb4)' END"
          ;;
      esac
    done
    unset pg_col_types
    [[ -n "$col_list" ]] || continue

    echo "DELETE FROM \`${tbl}\`;"
    pg_query "SELECT 'INSERT INTO \`${tbl}\` (${col_list}) VALUES (' || ${val_exprs} || ');' FROM \"${tbl}\";"
  done < <(list_common_tables)

  echo "COMMIT;"
  echo "SET FOREIGN_KEY_CHECKS = 1;"
} >"$SQL_OUT"

echo "[casdoor 3/4] Importing Casdoor data into MySQL and applying global username constraints ..."
mysql_cmd "$CASDOOR_MYSQL_DATABASE" <"$SQL_OUT"
mysql_cmd "$CASDOOR_MYSQL_DATABASE" <"$GLOBAL_USERNAMES_SQL"

echo "[casdoor 4/4] Verifying Casdoor migration..."
verify_casdoor
