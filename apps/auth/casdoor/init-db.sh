#!/bin/sh
(
  set -eu

  escape_sql() {
    printf '%s' "$1" | sed "s/'/''/g"
  }

  app_pw=$(escape_sql "${APP_DB_PASSWORD:?Set APP_DB_PASSWORD}")
  auth_pw=$(escape_sql "${AUTH_DB_PASSWORD:?Set AUTH_DB_PASSWORD}")

  mysql --protocol=socket -uroot -p"${MYSQL_ROOT_PASSWORD:?Set MYSQL_ROOT_PASSWORD}" <<SQL
CREATE DATABASE IF NOT EXISTS seller_ops CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE DATABASE IF NOT EXISTS casdoor CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
CREATE USER IF NOT EXISTS 'seller_app'@'%' IDENTIFIED BY '${app_pw}';
CREATE USER IF NOT EXISTS 'casdoor'@'%' IDENTIFIED BY '${auth_pw}';
GRANT ALL PRIVILEGES ON seller_ops.* TO 'seller_app'@'%';
GRANT ALL PRIVILEGES ON casdoor.* TO 'casdoor'@'%';
FLUSH PRIVILEGES;
SQL
)
