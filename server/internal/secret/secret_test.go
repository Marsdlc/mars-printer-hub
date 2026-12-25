package secret

import (
	"os"
	"path/filepath"
	"testing"
)

const testKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func TestDecryptsValueWrittenByJava(t *testing.T) {
	box, err := Open(testKey, "")
	if err != nil {
		t.Fatal(err)
	}
	// 由 Java 版 v1.0.7 写入 sys_app_config 的合成令牌
	got, err := box.Decrypt("v1:ggYvElR5zbs8d8c66lzdBx6C+3RYXJiSkK8JvvXkWeUcltp2hznDZm6fbWOR+w==")
	if err != nil || got != "synthetic-ha-token" {
		t.Fatalf("解密结果不对：%q %v", got, err)
	}
}

func TestRoundTripAndTampering(t *testing.T) {
	box, _ := Open(testKey, "")
	encrypted := box.Encrypt("中文 token")
	if got, err := box.Decrypt(encrypted); err != nil || got != "中文 token" {
		t.Fatalf("%q %v", got, err)
	}
	for _, value := range []string{"", "plain", "v1:", "v1:!!!", "v1:AAAA", encrypted[:len(encrypted)-4] + "AAAA"} {
		if _, err := box.Decrypt(value); err == nil {
			t.Errorf("%q 应当解密失败", value)
		}
	}
}

func TestKeyFileIsGeneratedOnceAndReused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data", "hub-config.key")
	first, err := Open("", file)
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(file)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("密钥文件权限不对：%v", info.Mode())
	}
	second, err := Open("", file)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := second.Decrypt(first.Encrypt("x")); err != nil || got != "x" {
		t.Fatalf("重启后密钥变了：%v", err)
	}
	if err := os.WriteFile(file, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open("", file); err == nil {
		t.Fatal("密钥文件损坏时应当拒绝启动，不能重新生成")
	}
}
