// Package database 打开 SQLite 或 MySQL，并把结构升级到最新版本。
package database

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

// DB 是应用使用的数据库。
type DB struct {
	*sqlx.DB
	Type config.DBType
	// Path 是 SQLite 文件路径，MySQL 时为空。
	Path string
	// Description 用于启动日志，不含密码。
	Description string

	mysql *mysql.Config
}

// Querier 同时由 *DB 和 *sqlx.Tx 实现，需要在事务内外复用的函数接收它。
type Querier interface {
	sqlx.ExtContext
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

// Open 连接数据库，不执行迁移。
func Open(ctx context.Context, c config.Config) (*DB, error) {
	if c.DBType == config.MySQL {
		return openMySQL(ctx, c)
	}
	return openSQLite(ctx, c.SQLitePath)
}

func openSQLite(ctx context.Context, path string) (*DB, error) {
	fail := func(err error) error {
		return startup.Fail("无法打开 SQLite 数据库 "+path,
			"请确认目录存在且应用可写（Docker 部署请挂载 /data），并且位于本机磁盘。", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fail(err)
	}
	query := url.Values{
		// 写事务一开始就取得写锁，避免读后升级时失败
		"_txlock": {"immediate"},
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "foreign_keys(1)"},
	}
	db, err := sqlx.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}).String())
	if err != nil {
		return nil, fail(err)
	}
	// SQLite 同一时间只有一个写连接，连接多了只会增加等待
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fail(err)
	}
	types.SetDBLocation(time.Local)
	return &DB{DB: db, Type: config.SQLite, Path: path, Description: "SQLite (" + path + ")"}, nil
}

func openMySQL(ctx context.Context, c config.Config) (*DB, error) {
	mysqlConfig, location, err := mysqlConfig(c.MySQLURL, c.MySQLUsername, c.MySQLPassword)
	if err != nil {
		return nil, err
	}
	connector, err := mysql.NewConnector(mysqlConfig)
	if err != nil {
		return nil, startup.Fail("MySQL 连接参数无效", "请检查 SPRING_DATASOURCE_URL。", err)
	}
	db := sqlx.NewDb(sql.OpenDB(connector), "mysql")
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := waitForMySQL(ctx, db); err != nil {
		db.Close()
		return nil, startup.Fail("无法连接 "+describeMySQL(mysqlConfig),
			"请检查 MySQL 是否已启动，以及地址、用户名、密码和访问权限。", err)
	}
	types.SetDBLocation(location)
	return &DB{DB: db, Type: config.MySQL, Description: describeMySQL(mysqlConfig), mysql: mysqlConfig}, nil
}

// waitForMySQL 等待 MySQL 就绪，最多约 30 秒。账号或库名错误时立即返回。
func waitForMySQL(ctx context.Context, db *sqlx.DB) error {
	for attempt := 0; ; attempt++ {
		err := db.PingContext(ctx)
		var rejected *mysql.MySQLError
		if err == nil || errors.As(err, &rejected) || attempt == 15 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// InTx 在一个事务中执行 fn，返回错误或 panic 时回滚。
// 事务内不要访问网络：SQLite 的写事务会锁住整个库。
//
// MySQL 发生死锁时会回滚并重新执行 fn，因此 fn 不能累加外部的变量。
func (db *DB) InTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := db.inTx(ctx, fn)
		var deadlock *mysql.MySQLError
		if attempt == 3 || !errors.As(err, &deadlock) || deadlock.Number != 1213 {
			return err
		}
	}
}

func (db *DB) inTx(ctx context.Context, fn func(tx *sqlx.Tx) error) error {
	var options *sql.TxOptions
	if db.Type == config.MySQL {
		// MySQL 默认整个事务都读取第一次查询时的数据，等到锁之后仍会用旧数据计算
		options = &sql.TxOptions{Isolation: sql.LevelReadCommitted}
	}
	tx, err := db.BeginTxx(ctx, options)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// IsDuplicate 判断错误是否由唯一索引冲突引起。
func IsDuplicate(err error) bool {
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		return mysqlError.Number == 1062
	}
	var sqliteError *sqlite.Error
	if errors.As(err, &sqliteError) {
		return sqliteError.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || sqliteError.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
	}
	return false
}
