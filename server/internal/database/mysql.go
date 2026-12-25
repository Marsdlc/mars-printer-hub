package database

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
)

// mysqlConfig 把 Java 版使用的 JDBC 地址转换为 Go 驱动的配置。
func mysqlConfig(jdbcURL, username, password string) (*mysql.Config, *time.Location, error) {
	invalid := func(reason string) error {
		return startup.Fail("SPRING_DATASOURCE_URL 无法使用："+reason,
			"请使用 jdbc:mysql://主机:端口/库名 格式，例如 jdbc:mysql://host.docker.internal:3306/mars_printer_hub。", nil)
	}
	// 解析错误可能带有原始地址和密码，不能直接输出
	parsed, err := url.Parse(strings.TrimPrefix(jdbcURL, "jdbc:"))
	if err != nil {
		return nil, nil, invalid("地址格式不正确")
	}
	host, database := parsed.Hostname(), strings.Trim(parsed.Path, "/")
	switch {
	case strings.Contains(parsed.Host, ","):
		return nil, nil, invalid("不支持多个主机")
	case database == "":
		return nil, nil, invalid("缺少库名")
	}
	if host == "" {
		host = "localhost"
	}
	port := parsed.Port()
	if port == "" {
		port = "3306"
	}

	c := mysql.NewConfig()
	// UPDATE 返回匹配的行数而不是实际改变的行数，与 SQLite 一致
	c.ClientFoundRows = true
	c.Net, c.Addr, c.DBName = "tcp", net.JoinHostPort(host, port), database
	c.User, c.Passwd = username, password
	c.Timeout = 10 * time.Second
	c.TLSConfig = "preferred"
	location := time.Local
	if parsed.User != nil && username == "" {
		c.User = parsed.User.Username()
		c.Passwd, _ = parsed.User.Password()
	}
	for name, values := range parsed.Query() {
		value := values[len(values)-1]
		switch strings.ToLower(name) {
		case "usessl":
			if strings.EqualFold(value, "false") {
				c.TLSConfig = "false"
			}
		case "sslmode":
			switch strings.ToUpper(value) {
			case "DISABLED":
				c.TLSConfig = "false"
			case "PREFERRED":
				c.TLSConfig = "preferred"
			case "REQUIRED":
				c.TLSConfig = "skip-verify"
			case "VERIFY_CA", "VERIFY_IDENTITY":
				c.TLSConfig = "true"
			default:
				return nil, nil, invalid("sslMode 的值不支持")
			}
		case "servertimezone", "connectiontimezone":
			if strings.EqualFold(value, "LOCAL") || strings.EqualFold(value, "SERVER") {
				continue
			}
			if location, err = time.LoadLocation(value); err != nil {
				return nil, nil, invalid("时区 " + value + " 不存在")
			}
		}
	}
	// 让 CURRENT_TIMESTAMP 与程序写入的时间使用同一时区。每次建立连接时计算，兼容夏令时。
	err = c.Apply(mysql.BeforeConnect(func(_ context.Context, c *mysql.Config) error {
		if c.Params == nil {
			c.Params = map[string]string{}
		}
		c.Params["time_zone"] = "'" + time.Now().In(location).Format("-07:00") + "'"
		return nil
	}))
	return c, location, err
}

func describeMySQL(c *mysql.Config) string { return fmt.Sprintf("MySQL (%s/%s)", c.Addr, c.DBName) }
