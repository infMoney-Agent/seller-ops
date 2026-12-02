#!/usr/bin/env bash
# 受控隔离恢复脚本：从带 --databases 的 .sql.gz 备份安全恢复到独立隔离库，
# 严禁覆盖现存受保护数据库（seller_ops_gorm_dev / seller_ops_gorm_test / seller_ops）。
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  restore-backup-isolated.sh <backup.sql.gz> <source_db_name> <target_isolated_db_name> <container_name>

Safety guards:
  - Hard-refuses target_isolated_db_name in: seller_ops_gorm_dev, seller_ops_gorm_test, seller_ops, mysql, sys, information_schema, performance_schema
  - Strips all CREATE DATABASE and USE `<source_db_name>`; statements before streaming into target DB
  - Uses container-internal MYSQL_ROOT_PASSWORD without printing any credential
EOF
}

if [[ $# -ne 4 ]]; then
  usage >&2
  exit 2
fi

BACKUP_GZ="$1"
SRC_DB="$2"
TARGET_DB="$3"
CONTAINER="$4"

if [[ ! -f "$BACKUP_GZ" ]]; then
  echo "ERROR: backup file not found: $BACKUP_GZ" >&2
  exit 1
fi

case "$TARGET_DB" in
  seller_ops_gorm_dev|seller_ops_gorm_test|seller_ops|mysql|sys|information_schema|performance_schema)
    echo "REFUSED: target database '$TARGET_DB' is a protected live/system database." >&2
    exit 3
    ;;
esac

if [[ ! "$TARGET_DB" =~ ^[a-zA-Z0-9_]+$ ]]; then
  echo "ERROR: invalid target database name: $TARGET_DB" >&2
  exit 2
fi

gzip -t "$BACKUP_GZ"

docker exec -i "$CONTAINER" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot' <<EOF
DROP DATABASE IF EXISTS \`${TARGET_DB}\`;
CREATE DATABASE \`${TARGET_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
EOF

gzip -dc "$BACKUP_GZ" \
  | sed -E "/^CREATE DATABASE /d; /^USE \`${SRC_DB}\`;/d" \
  | docker exec -i "$CONTAINER" sh -c "MYSQL_PWD=\"\$MYSQL_ROOT_PASSWORD\" mysql -uroot \"${TARGET_DB}\""

echo "ISOLATED_RESTORE_OK backup=$(basename "$BACKUP_GZ") src=${SRC_DB} target=${TARGET_DB} container=${CONTAINER}"
