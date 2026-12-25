package database

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
)

//go:embed migrations
var migrationFiles embed.FS

// 迁移记录表沿用 Java 版 Flyway 的表和格式，因此升级后仍可换回 Java 版。
const historyTable = "mph_schema_history"

const createSQLiteHistory = `CREATE TABLE "mph_schema_history" (
    "installed_rank" INT NOT NULL PRIMARY KEY,
    "version" VARCHAR(50),
    "description" VARCHAR(200) NOT NULL,
    "type" VARCHAR(20) NOT NULL,
    "script" VARCHAR(1000) NOT NULL,
    "checksum" INT,
    "installed_by" VARCHAR(100) NOT NULL,
    "installed_on" TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f','now')),
    "execution_time" INT NOT NULL,
    "success" BOOLEAN NOT NULL
);
CREATE INDEX "mph_schema_history_s_idx" ON "mph_schema_history" ("success")`

const createMySQLHistory = "CREATE TABLE `mph_schema_history` (" + `
    installed_rank INT NOT NULL,
    version VARCHAR(50),
    description VARCHAR(200) NOT NULL,
    type VARCHAR(20) NOT NULL,
    script VARCHAR(1000) NOT NULL,
    checksum INT,
    installed_by VARCHAR(100) NOT NULL,
    installed_on TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    execution_time INT NOT NULL,
    success BOOL NOT NULL,
    PRIMARY KEY (installed_rank),
    KEY mph_schema_history_s_idx (success)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`

type migration struct {
	version     int
	description string
	script      string
	content     string
	checksum    int32
}

var scriptPattern = regexp.MustCompile(`^V(\d+)__(\w+)\.sql$`)

func loadMigrations(dbType config.DBType) ([]migration, error) {
	directory := path.Join("migrations", string(dbType))
	entries, err := fs.ReadDir(migrationFiles, directory)
	if err != nil {
		return nil, err
	}
	var migrations []migration
	for _, entry := range entries {
		match := scriptPattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("迁移文件名不规范：%s", entry.Name())
		}
		content, err := migrationFiles.ReadFile(path.Join(directory, entry.Name()))
		if err != nil {
			return nil, err
		}
		version, _ := strconv.Atoi(match[1])
		migrations = append(migrations, migration{version, strings.ReplaceAll(match[2], "_", " "), entry.Name(), string(content), flywayChecksum(content)})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].version < migrations[j].version })
	for i, m := range migrations {
		if m.version != i+1 {
			return nil, fmt.Errorf("迁移版本不连续：%s", m.script)
		}
	}
	return migrations, nil
}

// flywayChecksum 与 Flyway 的算法相同：逐行计算 CRC32，不含换行符。
func flywayChecksum(content []byte) int32 {
	checksum := uint32(0)
	scanner := bufio.NewScanner(bytes.NewReader(content))
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		checksum = crc32.Update(checksum, crc32.IEEETable, scanner.Bytes())
	}
	return int32(checksum)
}

// Migrate 把数据库升级到最新版本。
func (db *DB) Migrate(ctx context.Context) error {
	migrations, err := loadMigrations(db.Type)
	if err != nil {
		return err
	}
	conn, closeConn, err := db.migrationConn(ctx)
	if err != nil {
		return startup.Fail("无法准备数据库升级", "请检查数据库连接和权限。", err)
	}
	defer closeConn()

	applied, isNew, err := db.currentVersion(ctx, conn, migrations)
	if err != nil {
		return err
	}
	if applied == len(migrations) {
		return nil
	}
	if !isNew && db.Type == config.SQLite {
		if err := db.backupBeforeMigration(ctx, conn, applied); err != nil {
			return err
		}
	}
	for _, m := range migrations[applied:] {
		if err := db.apply(ctx, conn, m); err != nil {
			return startup.Fail("数据库升级到 V"+strconv.Itoa(m.version)+" 失败",
				"请保留现有数据，从升级前的备份恢复后重试。", err)
		}
		slog.Info("数据库已升级", "version", m.version, "script", m.script)
	}
	return nil
}

// migrationConn 返回独占连接。MySQL 需要允许一次执行多条语句，并用命名锁防止两个程序同时升级。
func (db *DB) migrationConn(ctx context.Context) (*sql.Conn, func(), error) {
	if db.Type == config.SQLite {
		conn, err := db.Conn(ctx)
		if err != nil {
			return nil, nil, err
		}
		return conn, func() { conn.Close() }, nil
	}
	multi := db.mysql.Clone()
	multi.MultiStatements = true
	connector, err := mysql.NewConnector(multi)
	if err != nil {
		return nil, nil, err
	}
	pool := sql.OpenDB(connector)
	conn, err := pool.Conn(ctx)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	closeConn := func() { conn.Close(); pool.Close() }
	var locked sql.NullInt64
	// 锁名包含库名，不影响同一服务器上的其他库。连接关闭后锁自动释放
	err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT('mph:', MD5(DATABASE())), 60)").Scan(&locked)
	if err == nil && locked.Int64 != 1 {
		err = errors.New("另一个程序正在升级数据库")
	}
	if err != nil {
		closeConn()
		return nil, nil, err
	}
	return conn, closeConn, nil
}

// currentVersion 检查现有结构，返回已执行的版本。空库会创建迁移记录表。
func (db *DB) currentVersion(ctx context.Context, conn *sql.Conn, migrations []migration) (version int, isNew bool, err error) {
	unreadable := func(err error) error {
		return startup.Fail("无法读取数据库结构", "请检查数据库文件或 MySQL 账号的权限。", err)
	}
	tables, err := db.tableNames(ctx, conn)
	if err != nil {
		return 0, false, unreadable(err)
	}
	if len(tables) == 0 {
		create := createSQLiteHistory
		if db.Type == config.MySQL {
			create = createMySQLHistory
		}
		if _, err := conn.ExecContext(ctx, create); err != nil {
			return 0, false, startup.Fail("无法创建数据库结构", "请确认数据库账号有建表权限。", err)
		}
		return 0, true, nil
	}
	if !tables[historyTable] {
		if tables["flyway_schema_history"] {
			return 0, false, startup.Fail("这是 v4.0.x 的旧数据库，不能直接升级到当前版本",
				"请先备份，用 v1.0.7 启动一次完成接管，再换回当前版本。", nil)
		}
		return 0, false, startup.Fail("非空数据库缺少迁移记录表 "+historyTable,
			"请检查数据库地址和库名。新安装请使用空库，旧库请恢复包含迁移记录的完整备份。", nil)
	}

	rows, err := conn.QueryContext(ctx, "SELECT version, type, checksum, success FROM mph_schema_history WHERE version IS NOT NULL ORDER BY installed_rank")
	if err != nil {
		return 0, false, unreadable(err)
	}
	defer rows.Close()
	for rows.Next() {
		var text, kind string
		var checksum sql.NullInt64
		var success bool
		if err := rows.Scan(&text, &kind, &checksum, &success); err != nil {
			return 0, false, unreadable(err)
		}
		if !success {
			return 0, false, startup.Fail("数据库升级到 V"+text+" 时曾经失败，结构可能不完整", "请从升级前的备份恢复后重试。", nil)
		}
		number, err := strconv.Atoi(text)
		if err != nil || number != version+1 {
			return 0, false, startup.Fail("数据库迁移记录异常，预期 V"+strconv.Itoa(version+1)+"，实际 V"+text, "请从完整备份恢复。", nil)
		}
		if number > len(migrations) {
			return 0, false, startup.Fail("数据库版本 V"+text+" 比当前程序新", "请使用更新的程序版本，或恢复与当前版本对应的备份。", nil)
		}
		// 接管旧库时的 BASELINE 记录没有校验值
		if kind == "SQL" && checksum.Valid && int32(checksum.Int64) != migrations[number-1].checksum {
			return 0, false, startup.Fail("数据库迁移 V"+text+" 的校验值不一致", "数据库由修改过的版本创建，请使用对应的程序版本。", nil)
		}
		version = number
	}
	if err := rows.Err(); err != nil {
		return 0, false, unreadable(err)
	}
	return version, version == 0, nil
}

func (db *DB) tableNames(ctx context.Context, conn *sql.Conn) (map[string]bool, error) {
	query := "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\\_%' ESCAPE '\\'"
	if db.Type == config.MySQL {
		query = "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()"
	}
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tables := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables[name] = true
	}
	return tables, rows.Err()
}

// backupBeforeMigration 升级已有的 SQLite 数据库前，在同一目录保留一份完整副本。
func (db *DB) backupBeforeMigration(ctx context.Context, conn *sql.Conn, version int) error {
	target := fmt.Sprintf("%s.v%d.bak", db.Path, version)
	if _, err := os.Stat(target); err == nil {
		target = fmt.Sprintf("%s.v%d.%s.bak", db.Path, version, time.Now().Format("20060102150405"))
	}
	if _, err := conn.ExecContext(ctx, "VACUUM INTO ?", target); err != nil {
		return startup.Fail("升级前无法备份数据库到 "+target, "请确认数据目录可写且磁盘空间足够，然后重试。", err)
	}
	slog.Info("升级前已备份数据库", "file", target)
	return nil
}

func (db *DB) apply(ctx context.Context, conn *sql.Conn, m migration) error {
	const insert = `INSERT INTO mph_schema_history (installed_rank, version, description, type, script, checksum, installed_by, execution_time, success)
		SELECT COALESCE(MAX(installed_rank), 0) + 1, ?, ?, 'SQL', ?, ?, 'mars-printer-hub', ?, ? FROM mph_schema_history`
	version, start := strconv.Itoa(m.version), time.Now()
	if db.Type == config.SQLite {
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, m.content); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, insert, version, m.description, m.script, m.checksum, time.Since(start).Milliseconds(), true); err != nil {
			return err
		}
		return tx.Commit()
	}
	// MySQL 的建表语句不能回滚：先记为失败，全部完成后再改为成功，中断后就能识别出来
	if _, err := conn.ExecContext(ctx, insert, version, m.description, m.script, m.checksum, 0, false); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, m.content); err != nil {
		return err
	}
	_, err := conn.ExecContext(ctx, "UPDATE mph_schema_history SET success = 1, execution_time = ? WHERE version = ?", time.Since(start).Milliseconds(), version)
	return err
}
