package settings

import (
	"slices"
	"testing"

	"github.com/Marsdlc/mars-printer-hub/server/internal/database"
	"github.com/Marsdlc/mars-printer-hub/server/internal/testdb"
)

// 域名依次取系统设置、环境变量和本机地址。
func TestPasskeyDefaultsComeFromEnvironment(t *testing.T) {
	testdb.EachMigrated(t, func(t *testing.T, db *database.DB) {
		s := NewStore(db)
		expect := func(rpID string, origins ...string) {
			t.Helper()
			gotID, gotOrigins, err := s.Passkey(t.Context())
			if err != nil || gotID != rpID || !slices.Equal(gotOrigins, origins) {
				t.Fatalf("%s %v %v", gotID, gotOrigins, err)
			}
		}
		expect("localhost", "http://localhost:5173", "http://localhost:8123")
		s.PasskeyRPID, s.PasskeyOrigins = "env.example.com", []string{"https://env.example.com"}
		expect("env.example.com", "https://env.example.com")
		for key, value := range map[string]string{rpIDKey: "saved.example.com", originsKey: `["https://saved.example.com"]`} {
			if err := s.Set(t.Context(), key, value); err != nil {
				t.Fatal(err)
			}
		}
		expect("saved.example.com", "https://saved.example.com")
	})
}
