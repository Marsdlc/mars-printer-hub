// Package secret 加密数据库中的敏感配置，密文格式与 Java 版相同：
// "v1:" + base64(12 字节 nonce + AES-256-GCM 密文)。
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/Marsdlc/mars-printer-hub/server/internal/startup"
)

const prefix = "v1:"

// Box 用安装密钥加密和解密。
type Box struct{ aead cipher.AEAD }

// Open 使用给定的密钥；密钥为空时读取文件，文件不存在则生成。
func Open(keyHex, file string) (*Box, error) {
	if keyHex != "" {
		key, err := parseKey(keyHex)
		if err != nil {
			return nil, startup.Fail("HUB_CONFIG_KEY 的格式无效", "请填写 64 位十六进制密钥（openssl rand -hex 32 生成）。", nil)
		}
		return newBox(key)
	}
	stored, err := os.ReadFile(file)
	if err == nil {
		key, err := parseKey(string(stored))
		if err != nil {
			return nil, startup.Fail("配置加密密钥文件 "+file+" 的内容无效",
				"请从备份恢复密钥文件。若使用新密钥，需在系统设置中重新填写 Home Assistant 令牌和对象存储配置。", nil)
		}
		return newBox(key)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, keyFileError(file, err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	if err := writeKey(file, key); err != nil {
		return nil, keyFileError(file, err)
	}
	slog.Warn("未设置 HUB_CONFIG_KEY，已生成配置加密密钥，请与数据库备份一起保存", "file", file)
	return newBox(key)
}

func keyFileError(file string, err error) error {
	return startup.Fail("无法读取或创建配置加密密钥文件 "+file,
		"让该目录对应用可写并持久保存（Docker 部署请挂载 /data），或用 HUB_CONFIG_KEY 直接提供密钥（openssl rand -hex 32 生成）。", err)
}

// writeKey 先写临时文件再改名，避免中途退出留下半个密钥。临时文件只有所有者可读写。
func writeKey(file string, key []byte) error {
	directory := filepath.Dir(file)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(directory, ".hub-config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(hex.EncodeToString(key) + "\n")
	if err = errors.Join(err, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), file)
}

func parseKey(value string) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimSpace(value))
	if err != nil || len(key) != 32 {
		return nil, errors.New("密钥必须是 64 位十六进制")
	}
	return key, nil
}

func newBox(key []byte) (*Box, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	return &Box{aead}, err
}

// Encrypt 加密文本。
func (b *Box) Encrypt(plaintext string) string {
	nonce := make([]byte, b.aead.NonceSize())
	rand.Read(nonce)
	return prefix + base64.StdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plaintext), nil))
}

// Decrypt 解密文本。密钥不对或内容损坏时返回错误。
func (b *Box) Decrypt(value string) (string, error) {
	encoded, ok := strings.CutPrefix(value, prefix)
	if !ok {
		return "", errors.New("不支持的密文格式")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) < b.aead.NonceSize()+b.aead.Overhead() {
		return "", errors.New("密文已损坏")
	}
	nonce, ciphertext := data[:b.aead.NonceSize()], data[b.aead.NonceSize():]
	plaintext, err := b.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", errors.New("无法解密，密钥可能已更换")
	}
	return string(plaintext), nil
}
