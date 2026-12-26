package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"golang.org/x/crypto/nacl/box"
	"testing"
	"time"
)

func TestAttendanceProof(t *testing.T) {
	e := newTestEnv(t)
	host, stu, leader := e.login("host"), e.login("stu1"), e.login(testDefaultLeader)
	device := withDevice("qa-punch-device")
	body := e.activityBody("扫码与位置验证", 10)
	body["attendance_mode"] = "qr"
	body["geo_lat"], body["geo_lng"], body["geo_radius_m"] = 25.5118, 119.04833, 150
	id, v := e.createActivity(host, body)
	e.enrollApproved(id, stu, leader)
	now := e.now()
	e.exec(`UPDATE activities SET start_at=$2, deadline=$2,end_at=$3 WHERE id=$1`, id, now.Add(-time.Minute), now.Add(time.Hour))
	e.ok("POST", "/activities/"+id+"/actions", host, chainData{"action": "open", "version": v})
	round := e.ok("POST", "/activities/"+id+"/rounds", host, chainData{})
	path := "/activities/" + id + "/attendance"
	direct := "/attendance/submit"
	plain := chainData{"code": round["qr_payload"], "method": "scan", "lat": 25.5118, "lng": 119.04833, "accuracy": 10, "kind": "in", "target": id}
	pack := func() chainData {
		pub, secret, err := box.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		challenge := e.ok("POST", "/attendance/challenge", stu, chainData{"public_key": hex.EncodeToString(pub[:])}, device)
		nonce, _ := hex.DecodeString(str(challenge["challenge"]))
		server, _ := hex.DecodeString(str(challenge["public_key"]))
		data, _ := json.Marshal(plain)
		sealed := box.Seal(nil, data, (*[24]byte)(nonce), (*[32]byte)(server), secret)
		return chainData{"challenge": challenge["challenge"], "sealed": hex.EncodeToString(sealed)}
	}
	bad := pack()
	// 过渡期旧会话可以继续使用，已协商的会话不能降级。
	e.fail("POST", path, stu, plain, 409, "PUNCH_UPDATE_REQUIRED", noGeo(), device)
	// 带 X-Student-Client 的新客户端会话即使在过渡期也不能跳过挑战直接明文提交。
	newClient := func(r *http.Request) { r.Header.Set("X-Student-Client", "mini") }
	miniTok := str(e.req(http.MethodPost, "/sessions", "", chainData{"account": "s02", "password": "demo123"}, newClient).Body["token"])
	e.fail("POST", direct, miniTok, plain, 409, "PUNCH_UPDATE_REQUIRED", device)
	// 未协商挑战的旧客户端会话在过渡期仍可使用明文提交（这里被未报名权限拦截，说明已越过密封校验）。
	legacyTok := e.login("s02")
	legacyResp := e.req(http.MethodPost, direct, legacyTok, plain, device)
	if legacyResp.Status == 200 || str(legacyResp.Body["code"]) == "PUNCH_UPDATE_REQUIRED" || str(legacyResp.Body["code"]) == "PUNCH_INVALID" {
		t.Fatalf("旧会话过渡期明文请求不应被密封校验拦截: %d %s", legacyResp.Status, string(legacyResp.Raw))
	}
	e.app.Cfg.LegacyAttendance = false
	e.fail("POST", direct, e.login("s02"), plain, 409, "PUNCH_UPDATE_REQUIRED", device)
	bad["sealed"] = "11" + str(bad["sealed"])[2:] + "00"
	e.fail("POST", path, stu, bad, 409, "PUNCH_INVALID", noGeo(), device)
	e.fail("POST", direct, stu, pack(), 409, "PUNCH_INVALID", device)
	plain["lat"] = 26.5
	e.fail("POST", path, stu, pack(), 422, "GEO_OUT_OF_RANGE", noGeo(), device)
	plain["lat"] = 25.5118
	packet := pack()
	e.fail("POST", path, stu, packet, 409, "PUNCH_INVALID", noGeo(), withDevice("another-device"))
	other := str(e.ok("POST", "/sessions", "", chainData{"account": "stu1", "password": "demo123"})["token"])
	e.fail("POST", path, other, packet, 409, "PUNCH_INVALID", noGeo(), device)
	packet["lng"] = 119.04833
	e.fail("POST", path, stu, packet, 409, "PUNCH_INVALID", noGeo(), device)
	delete(packet, "lng")
	if p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, id) != 0 {
		t.Fatal("failed attempt wrote an event")
	}
	r := e.ok("POST", path, stu, packet, noGeo(), device, withKey("qa-sealed-retry"))
	replay := e.ok("POST", path, stu, packet, noGeo(), device, withKey("qa-sealed-retry"))
	if r["event_id"] == nil || r["event_id"] != replay["event_id"] {
		t.Fatal("wrong idempotent receipt")
	}
	e.fail("POST", path, stu, packet, 409, "PUNCH_INVALID", noGeo(), device)
	delete(plain, "target")
	if e.ok("POST", direct, stu, pack(), device)["already"] != true {
		t.Fatal("direct entry did not match original event")
	}
	if p0bCount(e, `SELECT count(*) FROM attendance_events WHERE activity_id=$1`, id) != 1 {
		t.Fatal("duplicate event")
	}
}
