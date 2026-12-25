package database_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
	"github.com/Marsdlc/mars-printer-hub/server/internal/types"
)

var ctx = context.Background()

func historyVersions(t *testing.T, db *database.DB) []string {
	t.Helper()
	var versions []string
	if err := db.Select(&versions, "SELECT version FROM mph_schema_history WHERE success = 1 ORDER BY installed_rank"); err != nil {
		t.Fatal(err)
	}
	return versions
}

func migrationCount(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob("migrations/sqlite/V*.sql")
	if err != nil || len(files) == 0 {
		t.Fatal("没有找到迁移", err)
	}
	return len(files)
}

func TestMigrateEmptyDatabaseTwice(t *testing.T) {
	testdb.Each(t, func(t *testing.T, c config.Config) {
		db := testdb.Open(t, c, true)
		if err := db.Migrate(ctx); err != nil {
			t.Fatal("再次启动不应报错：", err)
		}
		if versions := historyVersions(t, db); len(versions) != migrationCount(t) {
			t.Fatalf("迁移记录不对：%v", versions)
		}
		var channels int
		if err := db.Get(&channels, "SELECT COUNT(*) FROM sys_notification_config"); err != nil || channels != 4 {
			t.Fatalf("初始数据不对：%d %v", channels, err)
		}
	})
}

func TestUpgradeJavaDatabaseKeepsData(t *testing.T) {
	testdb.Each(t, func(t *testing.T, c config.Config) {
		testdb.LoadJavaFixture(t, c)
		db := testdb.Open(t, c, true)
		if versions := historyVersions(t, db); len(versions) != migrationCount(t) {
			t.Fatalf("迁移记录不对：%v", versions)
		}
		var created types.Time
		if err := db.Get(&created, "SELECT create_time FROM user WHERE username = 'aDMIN'"); err != nil {
			t.Fatal(err)
		}
		if got := created.Format("2006-01-02 15:04"); got != "2026-12-25 15:09" {
			t.Fatalf("时间读取不对：%s", got)
		}
		if c.DBType == config.SQLite {
			if backups, _ := filepath.Glob(c.SQLitePath + ".v1*.bak"); len(backups) != 1 {
				t.Fatalf("升级前应当备份一次：%v", backups)
			}
		}
	})
}

func TestUnsafeDatabasesAreRejected(t *testing.T) {
	for name, statement := range map[string]string{
		"没有迁移记录": "DROP TABLE mph_schema_history",
		"旧版 v4":  "ALTER TABLE mph_schema_history RENAME TO flyway_schema_history",
		"迁移曾失败":  "UPDATE mph_schema_history SET success = 0",
		"校验值不一致": "UPDATE mph_schema_history SET checksum = 1",
		"版本不连续":  "UPDATE mph_schema_history SET version = '7'",
	} {
		t.Run(name, func(t *testing.T) {
			testdb.Each(t, func(t *testing.T, c config.Config) {
				testdb.LoadJavaFixture(t, c)
				db := testdb.Open(t, c, false)
				if _, err := db.Exec(statement); err != nil {
					t.Fatal(err)
				}
				if err := db.Migrate(ctx); err == nil {
					t.Fatal("应当拒绝启动")
				}
				var count int
				if db.Get(&count, "SELECT COUNT(*) FROM user_session") == nil {
					t.Fatal("拒绝启动时不应改动数据库")
				}
			})
		})
	}
}

// 程序写入的时间必须与数据库默认值使用同一时区。
func TestDatabaseDefaultTimeMatchesApplicationTime(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		if _, err := db.Exec("INSERT INTO user (username, password) VALUES ('clock', 'x')"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE user SET ban_time = ?", types.Now()); err != nil {
			t.Fatal(err)
		}
		var row struct {
			Created types.Time `db:"create_time"`
			Updated types.Time `db:"update_time"`
			Banned  types.Time `db:"ban_time"`
		}
		if err := db.Get(&row, "SELECT create_time, update_time, ban_time FROM user"); err != nil {
			t.Fatal(err)
		}
		for name, value := range map[string]types.Time{"默认值": row.Created, "自动更新": row.Updated, "程序写入": row.Banned} {
			if gap := time.Since(value.Time).Abs(); gap > 5*time.Second {
				t.Errorf("%s与当前时间相差 %v", name, gap)
			}
		}
	})
}

func TestDuplicateIsRecognized(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		insert := "INSERT INTO user (username, password) VALUES (?, 'x')"
		if _, err := db.Exec(insert, "same"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(insert, "SAME"); !database.IsDuplicate(err) {
			t.Fatalf("应当识别为重复：%v", err)
		}
	})
}

// V1 已随 Java 版发布，两边必须逐字节相同。Java 代码删除后可以去掉这个测试。
func TestV1MatchesJavaMigration(t *testing.T) {
	for _, dbType := range []string{"sqlite", "mysql"} {
		java, err := os.ReadFile("../../../backend/src/main/resources/db/migration/" + dbType + "/V1__init.sql")
		if err != nil {
			t.Skip("没有 Java 代码")
		}
		local, err := os.ReadFile("migrations/" + dbType + "/V1__init.sql")
		if err != nil || !bytes.Equal(java, local) {
			t.Errorf("%s 的 V1 与 Java 版不同：%v", dbType, err)
		}
	}
}
