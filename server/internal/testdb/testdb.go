// Package testdb 为测试提供临时数据库。
//
// SQLite 总会测试。设置 MPH_TEST_MYSQL=用户:密码@主机:端口 后，同样的用例也在 MySQL 上运行；
// 设置 MPH_REQUIRE_MYSQL=true 时，没有 MySQL 会让测试失败而不是跳过，CI 使用这个设置。
package testdb

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
)

//go:embed fixtures
var fixtures embed.FS

// JavaFixtureKey 是生成旧库夹具时使用的 HUB_CONFIG_KEY。夹具中的账号：admin/password123，user1/resetpw123。
const JavaFixtureKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// Each 在每种数据库上运行一次 test，参数是空库的配置。
func Each(t *testing.T, test func(t *testing.T, c config.Config)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		test(t, config.Config{DBType: config.SQLite, SQLitePath: filepath.Join(t.TempDir(), "hub.db"), Intranet: true})
	})
	t.Run("mysql", func(t *testing.T) { test(t, newMySQL(t)) })
}

// EachMigrated 与 Each 相同，但数据库已升级到最新结构。
func EachMigrated(t *testing.T, test func(t *testing.T, db *database.DB)) {
	t.Helper()
	Each(t, func(t *testing.T, c config.Config) { test(t, Open(t, c, true)) })
}

// Open 打开数据库并在测试结束时关闭。
func Open(t *testing.T, c config.Config, migrate bool) *database.DB {
	t.Helper()
	db, err := database.Open(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if migrate {
		if err := db.Migrate(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// LoadJavaFixture 导入 Java 版 v1.0.7 创建的数据库。
func LoadJavaFixture(t *testing.T, c config.Config) {
	t.Helper()
	content, err := fixtures.ReadFile("fixtures/java-v1.0.7." + string(c.DBType) + ".sql")
	if err != nil {
		t.Fatal(err)
	}
	driver, dsn := "sqlite", c.SQLitePath
	if c.DBType == config.MySQL {
		name := c.MySQLURL[strings.LastIndex(c.MySQLURL, "/")+1:]
		driver, dsn = "mysql", mysqlDSN(t)+name+"?multiStatements=true"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(content)); err != nil {
		t.Fatal(err)
	}
}

func newMySQL(t *testing.T) config.Config {
	t.Helper()
	dsn := mysqlDSN(t)
	admin, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("mph_test_%d", rand.Uint64())
	if _, err := admin.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		admin.Exec("DROP DATABASE " + name)
		admin.Close()
	})
	account, address, _ := strings.Cut(os.Getenv("MPH_TEST_MYSQL"), "@")
	username, password, _ := strings.Cut(account, ":")
	return config.Config{DBType: config.MySQL, MySQLURL: "jdbc:mysql://" + address + "/" + name,
		MySQLUsername: username, MySQLPassword: password, Intranet: true}
}

func mysqlDSN(t *testing.T) string {
	t.Helper()
	account, address, ok := strings.Cut(os.Getenv("MPH_TEST_MYSQL"), "@")
	if !ok {
		if os.Getenv("MPH_REQUIRE_MYSQL") == "true" {
			t.Fatal("没有设置 MPH_TEST_MYSQL")
		}
		t.Skip("没有设置 MPH_TEST_MYSQL，跳过 MySQL 测试")
	}
	return account + "@tcp(" + address + ")/"
}
