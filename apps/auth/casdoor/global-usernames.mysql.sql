-- MySQL 8.4 global case-insensitive username uniqueness for Casdoor's `user` table.
-- Apply to the `casdoor` database AFTER Casdoor has initialized its schema.
-- Idempotent: safe to re-run on upgrades.

DROP TRIGGER IF EXISTS seller_ops_user_name_insert;
DROP TRIGGER IF EXISTS seller_ops_user_name_update;

SET @has_col := (
  SELECT COUNT(*) FROM information_schema.columns
  WHERE table_schema = DATABASE()
    AND table_name = 'user'
    AND column_name = 'seller_ops_norm_name'
);
SET @sql_col := IF(
  @has_col = 0,
  'ALTER TABLE `user` ADD COLUMN `seller_ops_norm_name` VARCHAR(255) COLLATE utf8mb4_bin GENERATED ALWAYS AS (LOWER(TRIM(`name`))) VIRTUAL',
  'SELECT 1'
);
PREPARE stmt FROM @sql_col;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @has_idx := (
  SELECT COUNT(*) FROM information_schema.statistics
  WHERE table_schema = DATABASE()
    AND table_name = 'user'
    AND index_name = 'seller_ops_user_name_unique'
);
SET @sql_idx := IF(
  @has_idx = 0,
  'CREATE UNIQUE INDEX `seller_ops_user_name_unique` ON `user` (`seller_ops_norm_name`)',
  'SELECT 1'
);
PREPARE stmt FROM @sql_idx;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

DELIMITER //
CREATE TRIGGER seller_ops_user_name_insert
BEFORE INSERT ON `user`
FOR EACH ROW
BEGIN
  IF EXISTS (SELECT 1 FROM `user` WHERE `seller_ops_norm_name` = LOWER(TRIM(NEW.`name`))) THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = '该账号已被使用，请更换账号';
  END IF;
END//

CREATE TRIGGER seller_ops_user_name_update
BEFORE UPDATE ON `user`
FOR EACH ROW
BEGIN
  IF LOWER(TRIM(NEW.`name`)) <> LOWER(TRIM(OLD.`name`))
     AND EXISTS (
       SELECT 1 FROM `user`
       WHERE `seller_ops_norm_name` = LOWER(TRIM(NEW.`name`))
         AND NOT (`owner` = OLD.`owner` AND `name` = OLD.`name`)
     ) THEN
    SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = '该账号已被使用，请更换账号';
  END IF;
END//
DELIMITER ;
