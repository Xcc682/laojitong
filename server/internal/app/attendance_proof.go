package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

// 密封包防止传输中的直接改值和重放。设备标识及位置仍是客户端声明，
// 不能取代真实到场证明。核销后仍须通过原有的轮次、报名、围栏和设备校验。
const punchTTL = 35 * time.Second

func punchSession(c *gin.Context) string {
	return sha256hex(currentUser(c).ID + "\n" + bearerToken(c))
}
func punchBinding(c *gin.Context) string {
	return punchSession(c) + ":" + deviceKeyOf(strings.TrimSpace(c.GetHeader("X-Device-Id")))
}

var countPunchChallenges = redis.NewScript(`
local n=redis.call('INCR',KEYS[1])
if n==1 then redis.call('EXPIRE',KEYS[1],60) end
return n`)

// 使用 Lua 保证旧版 Redis 也可以原子取出并删除一次性密钥。
var takePunchKey = redis.NewScript(`
local v=redis.call('GET',KEYS[1])
if v then redis.call('DEL',KEYS[1]) end
return v`)

func (a *App) attendanceChallenge(c *gin.Context) {
	fail := func(e error) { writeError(c, requestIDOf(c), e) }
	if currentUser(c).Role != RoleStudent {
		fail(errForbidden("仅学生本人可签到或签退"))
		return
	}
	if !validDeviceID(strings.TrimSpace(c.GetHeader("X-Device-Id"))) {
		fail(errUnprocessable("DEVICE_REQUIRED", "请重新打开签到页", nil))
		return
	}
	var input struct {
		Public string `json:"public_key"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if c.ShouldBindJSON(&input) != nil || len(input.Public) != 64 {
		fail(errValidation("public_key", "请更新客户端后重试"))
		return
	}
	client, err := hex.DecodeString(input.Public)
	if err != nil {
		fail(errValidation("public_key", "无效的设备公钥"))
		return
	}
	ctx := c.Request.Context()
	prefix := a.Cfg.RedisPrefix + "punch:"
	n, err := countPunchChallenges.Run(ctx, a.RDB, []string{prefix + "limit:" + currentUser(c).ID}).Int()
	if err != nil {
		fail(errCodeService())
		return
	}
	if n > 30 {
		fail(errTooMany("操作频繁，请稍后重试", 60))
		return
	}
	pub, secret, err := box.GenerateKey(rand.Reader)
	if err != nil {
		fail(errCodeService())
		return
	}
	if _, err := curve25519.X25519(secret[:], client); err != nil {
		fail(errValidation("public_key", "无效的设备公钥"))
		return
	}
	var nonce [24]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		fail(errCodeService())
		return
	}
	id := hex.EncodeToString(nonce[:])
	pipe := a.RDB.TxPipeline()
	pipe.Set(ctx, prefix+punchBinding(c)+":"+id, append(client, secret[:]...), punchTTL)
	// 仅过渡期允许尚未使用新协议的旧会话。已升级会话拒绝降级。
	if a.Cfg.LegacyAttendance {
		pipe.Set(ctx, prefix+"sealed:"+punchSession(c), "1", a.Cfg.SessionTTL)
	}
	if _, err = pipe.Exec(ctx); err != nil {
		fail(errCodeService())
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"challenge": id, "public_key": hex.EncodeToString(pub[:])})
}

func (a *App) readPunch(w *writeCtx, in *attendanceInput) error {
	var fields map[string]json.RawMessage
	if err := w.bind(&fields); err != nil {
		return err
	}
	prefix := a.Cfg.RedisPrefix + "punch:"
	if fields["challenge"] == nil && fields["sealed"] == nil {
		// 过渡期仅允许未升级旧客户端创建的会话（不带 X-Student-Client）。新客户端会话必须使用密封包，不能跳过挑战降级。
		if a.Cfg.LegacyAttendance && currentUser(w.c).SessionClient == "" {
			seen, err := a.RDB.Exists(w.ctx(), prefix+"sealed:"+punchSession(w.c)).Result()
			if err != nil {
				return errCodeService()
			}
			if seen == 0 {
				return w.bind(in)
			}
		}
		return errConflict("PUNCH_UPDATE_REQUIRED", "请更新小程序或刷新网页后重试", nil)
	}
	invalid := errConflict("PUNCH_INVALID", "本次验证已失效，请重新操作", nil)
	var id, sealed string
	if len(fields) != 2 || json.Unmarshal(fields["challenge"], &id) != nil || json.Unmarshal(fields["sealed"], &sealed) != nil || len(id) != 48 || len(sealed) > 4096 {
		return invalid
	}
	nonce, err := hex.DecodeString(id)
	if err != nil {
		return invalid
	}
	ciphertext, err := hex.DecodeString(sealed)
	if err != nil {
		return invalid
	}
	key := prefix + punchBinding(w.c) + ":" + id
	raw, err := takePunchKey.Run(w.ctx(), a.RDB, []string{key}).Text()
	if errors.Is(err, redis.Nil) {
		return invalid
	}
	if err != nil || len(raw) != 64 {
		return errCodeService()
	}
	plain, ok := box.Open(nil, ciphertext, (*[24]byte)(nonce), (*[32]byte)([]byte(raw[:32])), (*[32]byte)([]byte(raw[32:])))
	if !ok {
		return invalid
	}
	var payload struct {
		attendanceInput
		Target string `json:"target"`
	}
	if json.Unmarshal(plain, &payload) != nil || payload.Target != w.c.Param("id") {
		return invalid
	}
	*in = payload.attendanceInput
	return nil
}
