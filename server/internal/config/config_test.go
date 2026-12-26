package config

import (
	"slices"
	"testing"
)

func load(t *testing.T, env map[string]string) (Config, error) {
	t.Helper()
	return Load(func(name string) string { return env[name] })
}

func TestDefaultsUseSQLite(t *testing.T) {
	c, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.DBType != SQLite || c.SQLitePath != "/data/mars-printer-hub.db" || c.ConfigKeyFile != "/data/hub-config.key" ||
		c.Port != 8123 || !c.Intranet {
		t.Fatalf("默认配置不对：%+v", c)
	}
}

// 对应用户现有的 docker-compose.external.yml：没有 MPH_DB_TYPE，按地址判断为 MySQL。
func TestExistingExternalCompose(t *testing.T) {
	c, err := load(t, map[string]string{
		"SPRING_DATA_REDIS_HOST":     "host.docker.internal",
		"SPRING_DATASOURCE_URL":      "jdbc:mysql://host.docker.internal:3306/mars_printer_hub?useSSL=false&allowPublicKeyRetrieval=true",
		"SPRING_DATASOURCE_USERNAME": "mars",
		"SPRING_DATASOURCE_PASSWORD": "secret",
		"BAMBU_INTRANET":             "true",
		"JAVA_OPTS":                  "-Xms64m",
		"PASSKEY_RPID":               "print.example.com",
		"PASSKEY_ORIGINS":            "https://print.example.com, https://print.example.com:8443",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.DBType != MySQL || c.MySQLUsername != "mars" || c.ConfigKeyFile != "/data/hub-config.key" {
		t.Fatalf("配置不对：%+v", c)
	}
	if c.PasskeyRPID != "print.example.com" || !slices.Equal(c.PasskeyOrigins, []string{"https://print.example.com", "https://print.example.com:8443"}) {
		t.Fatalf("Passkey 配置不对：%+v", c)
	}
	if !slices.Equal(c.Ignored, []string{"JAVA_OPTS", "SPRING_DATA_REDIS_HOST"}) {
		t.Fatalf("忽略的变量不对：%v", c.Ignored)
	}
}

func TestInvalidValuesAreRejected(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"SQLite 不能带数据源地址": {"MPH_DB_TYPE": "sqlite", "SPRING_DATASOURCE_URL": "jdbc:mysql://db/hub"},
		"未知数据库":           {"MPH_DB_TYPE": "postgres"},
		"无法识别的地址":         {"SPRING_DATASOURCE_URL": "jdbc:postgresql://db/hub"},
		"端口":              {"SERVER_PORT": "abc"},
		"布尔值":             {"BAMBU_INTRANET": "maybe"},
	} {
		if _, err := load(t, env); err == nil {
			t.Errorf("%s：应当拒绝启动", name)
		}
	}
}
