package store

// 密码 / 安全码的储存（C1 修正）：
//   - 新格式：Argon2id（每条凭据独立随机盐），以 PHC 字串存进 pass_hash / secret 栏位：
//     $argon2id$v=19$m=19456,t=2,p=1$<盐 base64>$<杂凑 base64>
//     参数取 OWASP 建议（19 MiB、2 次迭代、1 路平行）：2 vCPU 上一次约几十毫秒，
//     配合 session 的哈希信号量（同时最多 2 条）不会被拿来打 CPU / 内存。
//   - 旧格式（改版前）：客户端算好的 MD5 十六进制原值。开机迁移（migrate.go v2）会把它们
//     再用 Argon2id 包一层（$argon2id-md5$...，输入是 "md5:<十六进制>"），数据库洩露也不能
//     直接拿来登录；玩家下次用明文密码成功登录时，自动换成新格式的直哈希。
//   - 客户端现在经 TLS/WSS 送明文密码，服务端才哈希；明文不落库、不写日志。

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemoryKiB = 19456 // 19 MiB
	argonTime      = 2
	argonThreads   = 1
	argonSaltLen   = 16
	argonKeyLen    = 32
)

// hashCredential 把明文凭据哈希成 PHC 字串。
func hashCredential(plain string) ([]byte, error) {
	return argon2Encode("argon2id", []byte(plain))
}

// wrapLegacyMD5 把旧版存的 MD5 十六进制再包一层 Argon2id（迁移用）。
func wrapLegacyMD5(md5hex string) ([]byte, error) {
	return argon2Encode("argon2id-md5", []byte("md5:"+strings.ToLower(md5hex)))
}

func argon2Encode(kind string, input []byte) ([]byte, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key := argon2.IDKey(input, salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	enc := base64.RawStdEncoding
	return []byte(fmt.Sprintf("$%s$v=19$m=%d,t=%d,p=%d$%s$%s",
		kind, argonMemoryKiB, argonTime, argonThreads, enc.EncodeToString(salt), enc.EncodeToString(key))), nil
}

// isLegacyMD5 判断存的值是不是旧版的 MD5 十六进制原值。
func isLegacyMD5(stored []byte) bool {
	if len(stored) != 32 {
		return false
	}
	_, err := hex.DecodeString(string(stored))
	return err == nil
}

// verifyCredential 核对明文凭据与存的值，回传是否对、以及是否该升级成新格式（旧 MD5 或包过的）。
// 存的值格式不认得（例如更旧的 PBKDF2 账号）一律回不对。
func verifyCredential(stored []byte, plain string) (ok, upgrade bool) {
	s := string(stored)
	switch {
	case strings.HasPrefix(s, "$argon2id$v="):
		return argon2Verify(s, []byte(plain)), false
	case strings.HasPrefix(s, "$argon2id-md5$v="):
		sum := md5.Sum([]byte(plain))
		return argon2Verify(s, []byte("md5:"+hex.EncodeToString(sum[:]))), true
	case isLegacyMD5(stored):
		sum := md5.Sum([]byte(plain))
		return subtle.ConstantTimeCompare(stored, []byte(hex.EncodeToString(sum[:]))) == 1, true
	default:
		return false, false
	}
}

func argon2Verify(encoded string, input []byte) bool {
	parts := strings.Split(encoded, "$")
	// ["", kind, "v=19", "m=...,t=...,p=...", salt, key]
	if len(parts) != 6 || parts[2] != "v=19" {
		return false
	}
	var m, t uint32
	var p uint8
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			return false
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false
		}
		switch k {
		case "m":
			m = uint32(n)
		case "t":
			t = uint32(n)
		case "p":
			p = uint8(n)
		default:
			return false
		}
	}
	// 参数上限：库被改过也不让它把内存 / CPU 吃光
	if m == 0 || m > 1<<20 || t == 0 || t > 100 || p == 0 || p > 64 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err := enc.DecodeString(parts[4])
	if err != nil || len(salt) == 0 || len(salt) > 64 {
		return false
	}
	want, err := enc.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > 128 {
		return false
	}
	got := argon2.IDKey(input, salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyVerify 在账号不存在时也跑一次同等成本的验证，免得用回应时间猜账号存不存在。
var dummyHash []byte

func dummyVerify(plain string) {
	if dummyHash == nil {
		dummyHash, _ = hashCredential("dummy-password-for-timing")
	}
	if dummyHash != nil {
		verifyCredential(dummyHash, plain)
	}
}
