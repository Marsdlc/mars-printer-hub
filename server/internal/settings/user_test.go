package settings

import (
	"encoding/json"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/config"
	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
)

func TestRepairUserConfig(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		s := NewStore(db)
		db.MustExec("INSERT INTO user_config (user_id, config_json) VALUES (1, ?), (2, ?)", `{"powerWatt":0,"font":"fixture","pageSize":100}`, `{"powerWatt":42}`)
		read := func() {
			t.Helper()
			if _, err := s.UserConfig(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			var raw string
			if err := db.Get(&raw, "SELECT config_json FROM user_config WHERE user_id = 1"); err != nil {
				t.Fatal(err)
			}
			var saved UserConfig
			if err := json.Unmarshal([]byte(raw), &saved); err != nil || saved.defaults() {
				t.Fatal("未将缺少的字段补写到数据库", err)
			}
		}
		read()
		c, err := s.UserConfig(t.Context(), 1)
		if err != nil || !c.PowerWatt.IsZero() || *c.Font != "fixture" || *c.PageSize != 100 {
			t.Fatal("丢失已有配置", err)
		}
		c, err = s.UserConfig(t.Context(), 2)
		if err != nil || c.PowerWatt.String() != "42" {
			t.Fatal("其他用户的配置被覆盖", err)
		}
		if db.Type == config.SQLite {
			db.MustExec("UPDATE user_config SET config_json = 'broken' WHERE user_id = 1")
			read()
		}
	})
}

func TestUserConfigExponent(t *testing.T) {
	var c UserConfig
	if err := json.Unmarshal([]byte(`{"powerWatt":1e999999999}`), &c); err == nil && c.Validate() == nil {
		t.Fatal("不能把过大的指数展开为普通十进制文本")
	}
}
