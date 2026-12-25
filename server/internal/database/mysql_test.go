package database

import (
	"strings"
	"testing"
)

func TestJDBCURLIsConverted(t *testing.T) {
	c, location, err := mysqlConfig("jdbc:mysql://db.example.com/hub?useSSL=false&allowPublicKeyRetrieval=true&serverTimezone=Asia/Shanghai&characterEncoding=utf8", "mars", "p@ss:/?#")
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != "db.example.com:3306" || c.DBName != "hub" || c.User != "mars" || c.Passwd != "p@ss:/?#" ||
		c.TLSConfig != "false" || location.String() != "Asia/Shanghai" {
		t.Fatalf("转换结果不对：%s %s %s", c.Addr, c.DBName, location)
	}
	if c, _, err = mysqlConfig("jdbc:mysql://[::1]:3307/hub?sslMode=REQUIRED", "u", ""); err != nil || c.Addr != "[::1]:3307" || c.TLSConfig != "skip-verify" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestInvalidJDBCURLDoesNotLeakPassword(t *testing.T) {
	for _, value := range []string{"jdbc:mysql://db", "jdbc:mysql://a:3306,b:3306/hub", "jdbc:mysql://user:hunter2@db:bad/hub", "jdbc:mysql://db/hub?serverTimezone=Nowhere"} {
		_, _, err := mysqlConfig(value, "u", "hunter2")
		if err == nil {
			t.Errorf("%s 应当报错", value)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("错误信息泄露了密码：%v", err)
		}
	}
}
