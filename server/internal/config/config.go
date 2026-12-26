// Package config 读取环境变量。变量名与 Java 版相同，现有的 Compose 文件不用改。
package config

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
)

// DBType 是数据库类型。
type DBType string

const (
	SQLite DBType = "sqlite"
	MySQL  DBType = "mysql"
)

const (
	defaultSQLitePath    = "/data/mars-printer-hub.db"
	defaultMySQLURL      = "jdbc:mysql://localhost:3306/mars_printer_hub"
	defaultMySQLUsername = "printer_hub"
)

// Config 是程序的启动配置。
type Config struct {
	Address string
	Port    int
	// WebDir 是前端构建产物所在目录。
	WebDir string

	DBType        DBType
	SQLitePath    string
	MySQLURL      string
	MySQLUsername string
	MySQLPassword string

	// ConfigKey 为空时从 ConfigKeyFile 读取，文件不存在则自动生成。
	ConfigKey     string
	ConfigKeyFile string

	// Intranet 表示自部署模式。
	Intranet    bool
	CORSOrigins []string
	// PasskeyRPID 和 PasskeyOrigins 是没有在系统设置中保存时使用的 Passkey 域名和来源，为空时使用本机地址。
	PasskeyRPID    string
	PasskeyOrigins []string

	// LANConnect 表示优先通过局域网连接打印机，只在自部署模式生效。
	LANConnect bool
	// ConnectOnStart 表示启动后立即连接所有打印机。
	ConnectOnStart bool
	// ObserveOnly 用于和旧版同时试运行：只读取打印机状态，不发送任何控制指令。
	ObserveOnly bool
	// PrinterPort 是打印机的 MQTT 端口，为 0 时使用 8883。只供测试修改。
	PrinterPort int
	// CloudHost 是拓竹云的 MQTT 地址，为空时按用户的区域选择。只供测试修改。
	CloudHost string
	// CloudAPI 是拓竹云的接口地址，为空时按用户的区域选择。只供测试修改。
	CloudAPI string

	// Ignored 是已不再使用、但仍被设置的变量名，启动时提示用户。
	Ignored []string
}

// Load 读取配置，getenv 通常是 os.Getenv。
func Load(getenv func(string) string) (Config, error) {
	first := func(names ...string) string {
		for _, name := range names {
			if value := strings.TrimSpace(getenv(name)); value != "" {
				return value
			}
		}
		return ""
	}
	c := Config{
		Address:       first("SERVER_ADDRESS"),
		Port:          8123,
		WebDir:        first("MPH_WEB_DIR"),
		MySQLUsername: first("SPRING_DATASOURCE_USERNAME"),
		// 密码可能以空格开头或结尾，不做裁剪
		MySQLPassword: getenv("SPRING_DATASOURCE_PASSWORD"),
		ConfigKey:     first("HUB_CONFIG_KEY"),
		ConfigKeyFile: first("MPH_CONFIG_KEY_FILE"),
		Intranet:      true,
		LANConnect:    true,
		PasskeyRPID:   first("PASSKEY_RPID", "PASSKEY_RP_ID"),
	}
	if c.WebDir == "" {
		c.WebDir = "/app/web"
	}
	if value := first("SERVER_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 0 || port > 65535 {
			return c, startup.Fail("SERVER_PORT 的值无效："+value, "请填写 0 到 65535 之间的端口号。", nil)
		}
		c.Port = port
	}
	for _, option := range []struct {
		target *bool
		names  []string
	}{
		{&c.Intranet, []string{"BAMBU_INTRANET"}},
		// Spring Boot 会忽略变量名中的连字符，两种写法都有人使用
		{&c.LANConnect, []string{"BAMBU_LANCONNECT", "BAMBU_LAN_CONNECT"}},
		{&c.ConnectOnStart, []string{"BAMBU_MQTT_INITALL", "BAMBU_MQTT_INIT_ALL"}},
		{&c.ObserveOnly, []string{"MPH_OBSERVE_ONLY"}},
	} {
		value := first(option.names...)
		if value == "" {
			continue
		}
		enabled, err := parseBool(value)
		if err != nil {
			return c, startup.Fail(option.names[0]+" 的值无效："+value, "请填写 true 或 false。", nil)
		}
		*option.target = enabled
	}
	c.CORSOrigins = list(first("APP_CORS_ALLOWEDORIGINS", "APP_CORS_ALLOWED_ORIGINS"))
	c.PasskeyOrigins = list(first("PASSKEY_ORIGINS"))
	if err := c.resolveDatabase(first("MPH_DB_TYPE"), first("SPRING_DATASOURCE_URL"), first("MPH_SQLITE_PATH")); err != nil {
		return c, err
	}
	if c.ConfigKeyFile == "" {
		// 与 Java 版一致：使用 MySQL 时密钥也放在 SQLite 默认目录，即 Docker 的 /data
		c.ConfigKeyFile = filepath.Join(filepath.Dir(c.SQLitePath), "hub-config.key")
	}
	for _, name := range []string{"JAVA_OPTS", "SPRING_DATA_REDIS_HOST", "SPRING_DATA_REDIS_PORT", "SPRING_DATA_REDIS_DATABASE",
		"SPRING_DATA_REDIS_USERNAME", "SPRING_DATA_REDIS_PASSWORD", "SPRING_DATA_REDIS_URL", "HUB_LEGACY_KEY"} {
		if first(name) != "" {
			c.Ignored = append(c.Ignored, name)
		}
	}
	return c, nil
}

func (c *Config) resolveDatabase(dbType, url, sqlitePath string) error {
	isMySQL := strings.HasPrefix(url, "jdbc:mysql:") || strings.HasPrefix(url, "jdbc:mariadb:")
	switch {
	case dbType != "":
		c.DBType = DBType(strings.ToLower(dbType))
		if c.DBType != SQLite && c.DBType != MySQL {
			return startup.Fail("MPH_DB_TYPE 的值无效："+dbType, "请填写 sqlite 或 mysql。", nil)
		}
	case isMySQL:
		c.DBType = MySQL
	case url != "":
		return startup.Fail("无法从 SPRING_DATASOURCE_URL 判断数据库类型",
			"MySQL 请使用 jdbc:mysql:// 地址；SQLite 请删除 SPRING_DATASOURCE_URL，并用 MPH_SQLITE_PATH 指定数据库文件。", nil)
	default:
		c.DBType = SQLite
	}
	if sqlitePath == "" {
		sqlitePath = defaultSQLitePath
	}
	absolute, err := filepath.Abs(sqlitePath)
	if err != nil {
		return startup.Fail("MPH_SQLITE_PATH 的值无效", "请填写数据库文件的完整路径。", err)
	}
	c.SQLitePath = absolute
	if c.DBType == SQLite {
		if url != "" {
			return startup.Fail("MPH_DB_TYPE=sqlite 时不能同时设置 SPRING_DATASOURCE_URL",
				"如需继续使用 MySQL，请设置 MPH_DB_TYPE=mysql；SQLite 数据库文件用 MPH_SQLITE_PATH 指定。", nil)
		}
		return nil
	}
	if url == "" {
		url = defaultMySQLURL
	}
	if c.MySQLUsername == "" {
		c.MySQLUsername = defaultMySQLUsername
	}
	c.MySQLURL = url
	return nil
}

// list 拆分用逗号分隔的内容，忽略空项。
func list(value string) []string {
	var items []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// parseBool 接受 Spring Boot 支持的布尔写法。
func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true", "on", "yes", "1":
		return true, nil
	case "false", "off", "no", "0":
		return false, nil
	}
	return false, strconv.ErrSyntax
}
