package storage

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// signS3 按 AWS Signature Version 4 对 S3 PUT 请求签名。
func signS3(req *http.Request, region, accessKey, secretKey, payloadHash string, now time.Time) {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	canonicalURI := awsCanonicalPath(req.URL.Path)
	canonicalHeaders := "host:" + host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", auth)
}

// signCOS 按腾讯云 COS XML API v5 规范生成 Authorization 头。
func signCOS(req *http.Request, uriPathname, accessKey, secretKey string, now time.Time) {
	start := now.Unix() - 60
	end := now.Unix() + 3600
	signTime := fmt.Sprintf("%d;%d", start, end)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	signKey := hmacSHA1Hex(secretKey, signTime)
	httpString := strings.ToLower(req.Method) + "\n" +
		uriPathname + "\n\n" +
		"host=" + percentEncode(strings.ToLower(host), false) + "\n"
	stringToSign := "sha1\n" + signTime + "\n" + sha1Hex([]byte(httpString)) + "\n"
	signature := hmacSHA1Hex(signKey, stringToSign)

	auth := fmt.Sprintf("q-sign-algorithm=sha1&q-ak=%s&q-sign-time=%s&q-key-time=%s&q-header-list=host&q-url-param-list=&q-signature=%s",
		accessKey, signTime, signTime, signature)
	req.Header.Set("Authorization", auth)
}

// hashPayload 如果 body 支持 Seek 则计算 SHA-256 并复位，否则使用 UNSIGNED-PAYLOAD 避免把大文件读进内存。
func hashPayload(body io.Reader) (string, error) {
	seeker, ok := body.(io.ReadSeeker)
	if !ok {
		return "UNSIGNED-PAYLOAD", nil
	}
	pos, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return "UNSIGNED-PAYLOAD", nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, seeker); err != nil {
		return "", err
	}
	if _, err := seeker.Seek(pos, io.SeekStart); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func awsCanonicalPath(p string) string {
	if p == "" {
		return "/"
	}
	return percentEncode(p, true)
}

// encodePath 对对象键做路径段编码，保留斜杠和路径合法字符，与 Spring UriUtils.encodePath 一致。
func encodePath(path string) string {
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		c := path[i]
		if isPathChar(c) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isPathChar(c byte) bool {
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
		return true
	}
	switch c {
	case '-', '.', '_', '~', '/', '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=', ':', '@':
		return true
	}
	return false
}

func percentEncode(s string, keepSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || (keepSlash && c == '/') {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func hmacSHA1Hex(key, data string) string {
	mac := hmac.New(sha1.New, []byte(key))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}
