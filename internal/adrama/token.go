package adrama

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"sync"
	"time"
)

// Client version the API expects. The server rejects older clients with 426.
const clientVersion = 122

// APK fingerprint constants the client proof binds to: signature hash, classes.dex
// hash and central-directory hash of the official 2.0.B8 build.
const (
	apkSigHash = "RnOwbxSOwFfoOVvIGBXCQ1+0Ss09utMuz9udPGuFSug="
	apkDexHash = "vj7iGPwJcufudt5goKEue1Q6gplmlly7D/tv2hr2aBI="
	apkCDHash  = "HDGKUcW9Pe36Undt"
)

// Mask used for the proof's ipad/opad blocks (32 bytes, then zero padded).
var proofMask = []byte{
	0xe1, 0xf0, 0x1c, 0xf3, 0x9e, 0x92, 0xc1, 0x86, 0xa4, 0xc3, 0x81, 0x16, 0xcc, 0x69, 0xbf, 0x5c,
	0xd6, 0x14, 0x4b, 0x78, 0x46, 0x11, 0x8d, 0xb9, 0xb4, 0x07, 0xc7, 0xf0, 0x67, 0xbb, 0x67, 0xb2,
}

const publicKeyB64 = "MIICIjANBgkqhkiG9w0BAQEFAAOCAg8AMIICCgKCAgEAlvxOZWZqo0BxWiLpv5Q8" +
	"FYj2bc+cRYxfJ04TcnhxC6Y+LZ4OugJc+GUUPyvyEx8zS1udyI62pOosD2erPf4Z" +
	"44pA6u+lA9dliG3KbC5XWWGQPuvY0uonVWotUUKfWfGW4vIbb5RAUGiAvvmuomIv" +
	"1se9p/4iigMjjMH506Qg23xuRJhpTUzuRgW9Mw9sJjyBQJtyk2efIqsucwfwGkO1" +
	"Yu6+2iLkwZrh0Eso4bG7vlDFKFWHWdqqYniP3EB1ZDhGQiqQJbvDGP/J6CAi50vr" +
	"ufdXThaZXQmcKBvmOaDetTh8jQ0vUGd5IixJzmMotqbmuwDi5Jfl9fO3FPcQjqey" +
	"BtG5CFaHSxVsS+ooH/ipuuCZg2Xux7GQknHnqUgS4t9z5TQ71fE+E9bVgvZXYQdk" +
	"PBy6WRFBRNLlRQ31308qTnVPGH35PfjUP11BT01apH4owPT24jImOIKVQONKAamv" +
	"Bh/3PIZl3H1pmqer1BrjLmmtgDpzv89c5D8YDNB64zJDsWrCO8wDbX7JnHCT5Uw+" +
	"fQslC0i8qNsLXMJ2M81FhuUWRlH3XGLm1qTLVatle2HVLKEoC2wM7WfISSAQfKO9" +
	"NjDRliY6OysH8w5EfpCfI3AOyWBGq66vIB4HG0PQHunUeFzj4w1eJVXuW5Rj9eGB" +
	"Jh/Qa7ma9sr6LKSrWxT/ZyECAwEAAQ=="

var (
	keyOnce sync.Once
	key     *rsa.PublicKey
	keyErr  error
)

func loadKey() (*rsa.PublicKey, error) {
	keyOnce.Do(func() {
		der, err := base64.StdEncoding.DecodeString(publicKeyB64)
		if err != nil {
			keyErr = err
			return
		}
		pub, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			keyErr = err
			return
		}
		rk, ok := pub.(*rsa.PublicKey)
		if !ok {
			keyErr = fmt.Errorf("adrama: неверный тип ключа %T", pub)
			return
		}
		key = rk
	})
	return key, keyErr
}

// proof returns the native "npf" value: base64url(sha256(opad || sha256(ipad || msg))[:16]).
func proof(ts int64, lc int, did string) string {
	var block [64]byte
	copy(block[:], proofMask)

	var inner [64 + 512]byte
	for i, b := range block {
		inner[i] = b ^ 0x36
	}
	msg := fmt.Sprintf("adr2|%d|%d|%d|%s|%s|%s|%s|%d", clientVersion, ts, lc, did, apkSigHash, apkDexHash, apkCDHash, deviceFlags)
	n := copy(inner[64:], msg)
	first := sha256.Sum256(inner[:64+n])

	var outer [64 + 32]byte
	for i, b := range block {
		outer[i] = b ^ 0x5c
	}
	copy(outer[64:], first[:])
	second := sha256.Sum256(outer[:])

	return base64.RawURLEncoding.EncodeToString(second[:16])
}

// appToken builds the encrypted X-App-Token payload.
func appToken(did string) (string, error) {
	pub, err := loadKey()
	if err != nil {
		return "", err
	}
	ts := time.Now().UnixMilli()
	payload := map[string]any{
		"pkg": "com.xlproject.adrama", "cls": "com.xlproject.adrama.AdramaApp",
		"sig": apkSigHash, "fsig": "", "hk": 0, "hk2": 0, "ads": false,
		"distr": "play", "mvc": 0, "nsig": apkSigHash, "dxh": apkDexHash,
		"cdh": apkCDHash, "nf": deviceFlags, "lc": 0, "ts": ts,
		"npf": proof(ts, 0, did), "apc": 0, "asc": 0, "apa": 0,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	enc, err := rsa.EncryptPKCS1v15(rand.Reader, pub, raw)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

// deviceInfo mirrors the client fingerprint the app sends in X-Device-Token.
func deviceInfo(did string) map[string]any {
	return map[string]any{
		"did": did, "os": "14", "sdk": 34, "mid": "AP2A.240905.003",
		"fp":    "google/sdk_gphone64_x86_64/emu64xa:14/UE1A.230829.036.A1/11228894:userdebug/dev-keys",
		"model": "sdk_gphone64_x86_64", "brand": "google", "dev": "emu64xa",
		"prod": "sdk_gphone64_x86_64", "hw": "ranchu", "board": "goldfish_x86_64",
		"abi": "x86_64", "sw": 1080, "sh": 2400, "dpi": 420, "ram": 4, "cores": 8,
		"lang": "ru-RU",
	}
}

func deviceToken(did string) (string, error) {
	pub, err := loadKey()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(deviceInfo(did))
	if err != nil {
		return "", err
	}
	enc, err := rsa.EncryptPKCS1v15(rand.Reader, pub, raw)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(enc), nil
}

// deviceFlags mirrors the native anti-tamper result for a non-modified install.
const deviceFlags = 8

var _ = pem.Decode
