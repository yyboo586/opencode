-- ============================================================
-- TiDB 初始化脚本（需手动执行）
-- ============================================================
--
-- 【重要】TiDB 官方镜像不支持自动执行挂载的初始化脚本
-- 必须等容器启动后手动执行此文件！
--
-- 执行方式（宿主机需安装 mysql 客户端）：
--   mysql -h 127.0.0.1 -P 4000 -u root < init.tidb.sql
--
-- 验证：
--   mysql -h 127.0.0.1 -P 4000 -u test_user -pTest@1234 -e "SELECT 1;"
--
-- 产物：
--   数据库: test_db
--   用户: test_user
--   密码: Test@1234
-- ============================================================

CREATE DATABASE IF NOT EXISTS test_db;
CREATE USER IF NOT EXISTS 'test_user'@'%' IDENTIFIED BY 'Test@1234';
GRANT ALL PRIVILEGES ON test_db.* TO 'test_user'@'%';