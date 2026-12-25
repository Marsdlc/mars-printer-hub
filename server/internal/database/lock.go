package database

import "github.com/Marsdlc/mars-printer-hub/server/internal/config"

// ForUpdate 在 MySQL 事务中锁住选中的行。SQLite 的写事务在开始时已取得写锁。
func (db *DB) ForUpdate() string {
	if db.Type == config.MySQL {
		return " FOR UPDATE"
	}
	return ""
}
