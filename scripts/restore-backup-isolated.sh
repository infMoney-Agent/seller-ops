#!/usr/bin/env bash
# 受控隔离恢复脚本（R3 补充加固版）：
# - 仅允许新建隔离库名（^seller_ops_v2_rehearsal_[a-zA-Z0-9_]+$），目标库必须不存在，禁止任何 DROP DATABASE
# - 强校验目标容器身份与标签（禁止 seller-gorm-mysql，且容器必须带 label seller-ops.rehearsal=true）
# - 完整预检全部 CREATE DATABASE / USE / 任何库限定写语句（含 `src_db`.`table` 与 `other_db`.`table`）至私有临时文件（0600），
#   校验完全通过后才创建目标库并导入（保留 routines/events/triggers）
set -euo pipefail

usage() {
  cat <<'EOF'
Usage:
  restore-backup-isolated.sh <backup.sql.gz> <expected_source_db> <new_isolated_target_db> <rehearsal_container_name>

Rules:
  - rehearsal_container_name MUST NOT be seller-gorm-mysql and MUST have Docker label seller-ops.rehearsal=true
  - new_isolated_target_db MUST match ^seller_ops_v2_rehearsal_[a-zA-Z0-9_]+$
  - new_isolated_target_db MUST NOT already exist (DROP DATABASE is forbidden)
  - Dump MUST contain USE `<expected_source_db>`; and MUST NOT contain any other DB or qualified `db`.`table` statements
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

if [[ ! "$SRC_DB" =~ ^[a-zA-Z0-9_]+$ ]]; then
  echo "ERROR: invalid source db name: $SRC_DB" >&2
  exit 2
fi

# 禁止指向现存正式/开发 MySQL 容器
case "$CONTAINER" in
  seller-gorm-mysql|db|mysql)
    echo "REFUSED: container '$CONTAINER' is a protected live database container." >&2
    exit 3
    ;;
esac

# 严格白名单：仅允许本轮新建隔离演练库名，且显式拦截受保护库
case "$TARGET_DB" in
  seller_ops_gorm_dev|seller_ops_gorm_test|seller_ops|mysql|sys|information_schema|performance_schema)
    echo "REFUSED: target database '$TARGET_DB' is a protected live/system database." >&2
    exit 3
    ;;
esac

if [[ ! "$TARGET_DB" =~ ^seller_ops_v2_rehearsal_[a-zA-Z0-9_]+$ ]]; then
  echo "REFUSED: target database '$TARGET_DB' does not match required isolated prefix '^seller_ops_v2_rehearsal_[a-zA-Z0-9_]+$'." >&2
  exit 3
fi

# 1. 验证 gzip 完整性
gzip -t "$BACKUP_GZ"

# 2. 解压至私有临时文件并执行完整预检（在任何容器调用与数据库写入前完成）
TMP_DIR=$(mktemp -d)
chmod 700 "$TMP_DIR"
RAW_SQL="${TMP_DIR}/raw.sql"
FILTERED_SQL="${TMP_DIR}/filtered.sql"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

gzip -dc "$BACKUP_GZ" > "$RAW_SQL"
chmod 600 "$RAW_SQL"

python3 - "$RAW_SQL" "$FILTERED_SQL" "$SRC_DB" <<'PY'
import re, sys

raw_path, out_path, src_db = sys.argv[1], sys.argv[2], sys.argv[3]

use_re = re.compile(r'^\s*USE\s+`?([A-Za-z0-9_]+)`?\s*;\s*$', re.IGNORECASE)
create_db_re = re.compile(
    r'^\s*(?:/\*!\d+\s+)?CREATE\s+DATABASE\s+(?:(?:/\*!\d+\s+IF\s+NOT\s+EXISTS\s*\*/|IF\s+NOT\s+EXISTS)\s+)?`?([A-Za-z0-9_]+)`?',
    re.IGNORECASE,
)
any_create_or_use_re = re.compile(r'^\s*(?:/\*!\d+\s+)?(?:CREATE\s+DATABASE|USE)\b', re.IGNORECASE)
drop_db_re = re.compile(r'^\s*DROP\s+DATABASE\b', re.IGNORECASE)
# 检查 INSERT/REPLACE/UPDATE/DELETE 语句前缀是否带显式库限定符（含 `src_db`.`table`）
qual_dml_re = re.compile(
    r'^\s*(?:INSERT(?:\s+IGNORE)?\s+INTO|REPLACE\s+INTO|UPDATE|DELETE\s+FROM)\s+`?([A-Za-z0-9_]+)`?\.`?([A-Za-z0-9_]+)`?',
    re.IGNORECASE,
)
# 检查非 INSERT 数据行中的任意库限定符（含 `src_db`.`obj` 与 `other_db`.`obj`）
qual_any_re = re.compile(r'`([A-Za-z0-9_]+)`\.`([A-Za-z0-9_]+)`')

found_expected_use = False
seen_dbs = set()

with open(raw_path, 'r', encoding='utf-8', errors='strict') as fin, \
     open(out_path, 'w', encoding='utf-8') as fout:
    for lineno, line in enumerate(fin, 1):
        if drop_db_re.match(line):
            sys.stderr.write(f"REFUSED: DROP DATABASE found at line {lineno}\n")
            sys.exit(4)

        m_create = create_db_re.match(line)
        if m_create:
            db_name = m_create.group(1)
            seen_dbs.add(db_name)
            if db_name != src_db:
                sys.stderr.write(
                    f"REFUSED: unexpected CREATE DATABASE `{db_name}` (expected `{src_db}`) at line {lineno}\n"
                )
                sys.exit(4)
            continue

        m_use = use_re.match(line)
        if m_use:
            db_name = m_use.group(1)
            seen_dbs.add(db_name)
            if db_name != src_db:
                sys.stderr.write(
                    f"REFUSED: unexpected USE `{db_name}` (expected `{src_db}`) at line {lineno}\n"
                )
                sys.exit(4)
            found_expected_use = True
            continue

        m_dml = qual_dml_re.match(line)
        if m_dml:
            sys.stderr.write(
                f"REFUSED: schema-qualified DML `{m_dml.group(1)}`.`{m_dml.group(2)}` at line {lineno}\n"
            )
            sys.exit(4)

        stripped = line.lstrip()
        if not stripped.startswith('INSERT INTO ') and not stripped.startswith('--'):
            for q_db, q_obj in qual_any_re.findall(line):
                if q_db.lower() not in ('information_schema', 'mysql', 'performance_schema', 'sys'):
                    sys.stderr.write(
                        f"REFUSED: schema-qualified reference `{q_db}`.`{q_obj}` at line {lineno}\n"
                    )
                    sys.exit(4)

        if any_create_or_use_re.match(line):
            sys.stderr.write(f"REFUSED: unparsed CREATE DATABASE/USE statement at line {lineno}\n")
            sys.exit(4)

        fout.write(line)

if not found_expected_use:
    sys.stderr.write(f"REFUSED: dump does not contain expected USE `{src_db}`; statement\n")
    sys.exit(4)

if len(seen_dbs) != 1 or src_db not in seen_dbs:
    sys.stderr.write(f"REFUSED: multi-database dump detected: {sorted(seen_dbs)}\n")
    sys.exit(4)
PY
chmod 600 "$FILTERED_SQL"

# 3. 强校验目标演练容器标签 seller-ops.rehearsal=true
REHEARSAL_LABEL=$(docker inspect --format '{{index .Config.Labels "seller-ops.rehearsal"}}' "$CONTAINER" 2>/dev/null || true)
if [[ "$REHEARSAL_LABEL" != "true" ]]; then
  echo "REFUSED: container '${CONTAINER}' is missing required label seller-ops.rehearsal=true." >&2
  exit 3
fi

# 4. 校验目标库在容器内尚不存在（禁止覆盖已有库，禁止 DROP DATABASE）
EXISTING=$(docker exec -i "$CONTAINER" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -N -B -uroot' <<EOF
SELECT SCHEMA_NAME FROM information_schema.schemata WHERE SCHEMA_NAME = '${TARGET_DB}';
EOF
)
if [[ -n "$EXISTING" ]]; then
  echo "REFUSED: target database '${TARGET_DB}' already exists (DROP DATABASE is forbidden)." >&2
  exit 5
fi

# 5. 仅新建目标隔离库并从已过滤私有临时文件导入
docker exec -i "$CONTAINER" sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot' <<EOF
CREATE DATABASE \`${TARGET_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
EOF

docker exec -i "$CONTAINER" sh -c "MYSQL_PWD=\"\$MYSQL_ROOT_PASSWORD\" mysql -uroot \"${TARGET_DB}\"" < "$FILTERED_SQL"

echo "ISOLATED_RESTORE_OK backup=$(basename "$BACKUP_GZ") src=${SRC_DB} target=${TARGET_DB} container=${CONTAINER}"
