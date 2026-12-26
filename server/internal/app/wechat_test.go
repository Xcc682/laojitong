package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestStudentSelfieAndWechat(t *testing.T) {
	e := newTestEnv(t)
	e.app.Cfg.WXSecret = "test-only"
	e.app.exchangeWX = func(_ context.Context, _, _, code string) (string, error) {
		if code == "unusable" {
			return "", nil
		}
		return "wx-id-" + code, nil
	}
	client := func(r *http.Request) { r.Header.Set("X-Student-Client", "mini") }
	register := func(no string) string {
		return str(e.ok("POST", "/auth/register", "", chainData{"student_no": no, "name": "学生测试", "password": "testing123", "college_name": "计算机与大数据学院", "major": "软件工程"}, client)["token"])
	}
	tok, second := register("202510803301"), register("202510803302")
	code := chainData{"code": "first"}
	e.fail("POST", "/sessions/wechat", "", code, 401, "WX_NOT_BOUND")
	e.fail("POST", "/me/wechat", tok, code, 409, "SELFIE_REQUIRED")
	e.fail("GET", "/state", tok, nil, 409, "PROFILE_REQUIRED")
	e.fail("POST", "/me/wechat", e.login("stu1"), code, 403, "FORBIDDEN")
	upload := func(token string, raw []byte, want int) {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, _ := writer.CreateFormFile("file", "selfie.jpg")
		part.Write(raw)
		writer.Close()
		r, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/me/selfie", &buf)
		r.Header.Set("Content-Type", writer.FormDataContentType())
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			var info map[string]any
			json.NewDecoder(res.Body).Decode(&info)
			t.Fatalf("selfie expected %d got %d %v", want, res.StatusCode, info)
		}
	}
	var empty bytes.Buffer
	jpeg.Encode(&empty, image.NewRGBA(image.Rect(0, 0, 480, 480)), nil)
	upload(tok, empty.Bytes(), 422)
	photo, err := os.ReadFile("../../../mini/src/static/avatars/f1.jpg")
	if err != nil {
		t.Fatal(err)
	}
	upload(tok, photo, 200)
	e.fail("GET", "/me/selfie", second, nil, 404, "NOT_FOUND")
	e.fail("GET", "/state", tok, nil, 409, "PROFILE_REQUIRED")
	e.fail("POST", "/me/wechat", tok, chainData{"code": "unusable"}, 409, "WX_CODE_INVALID")
	e.ok("POST", "/me/wechat", tok, code)
	e.fail("POST", "/me/wechat", tok, chainData{"code": "different"}, 409, "WX_MISMATCH")
	upload(second, photo, 200)
	e.fail("POST", "/me/wechat", second, code, 409, "WX_TAKEN")
	e.ok("DELETE", "/sessions/current", tok, nil)
	auto := e.ok("POST", "/sessions/wechat", "", code)
	newToken := str(auto["token"])
	user := e.state(newToken)["user"].(chainData)
	if newToken == tok || user["account"] != "202510803301" || user["wechat_verified"] != true || user["has_selfie"] != true {
		t.Fatal("bad restored session")
	}
	own := str(e.ok("GET", "/me/selfie", newToken, nil)["avatar"])
	if len(own) < 100 {
		t.Fatal("thumbnail not available")
	}

	// 个人自拍通过报名关系映射到当前审核行，不能用报名编号冒充学生编号。
	admin, leader := e.login("admin"), e.login(testDefaultLeader)
	id, _ := e.createActivity(admin, e.activityBody("头像核对", 4))
	enrollment := e.applyEnroll(id, newToken)
	path := "/activities/" + id + "/applications"
	queue := func() string {
		response := e.req("GET", path, leader, nil)
		if response.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatal("private thumbnail cached")
		}
		row := p0bItems(t, response.Body)[0]
		if row["id"] != enrollment["id"] || row["student_id"] != nil {
			t.Fatal("wrong enrollment identity")
		}
		return str(row["avatar"])
	}
	avatar := queue()
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(avatar, "data:image/jpeg;base64,"))
	if err != nil || avatar == own {
		t.Fatal("expected a thumbnail")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 84 || cfg.Height != 84 {
		t.Fatal("bad thumbnail")
	}
	e.fail("GET", path, newToken, nil, 403, "FORBIDDEN")
	e.fail("GET", path, e.login("stu2"), nil, 403, "FORBIDDEN")
	img, _ := jpeg.Decode(bytes.NewReader(photo))
	var changed bytes.Buffer
	jpeg.Encode(&changed, img, &jpeg.Options{Quality: 50})
	upload(newToken, changed.Bytes(), 200)
	updated := queue()
	if updated == "" || updated == avatar {
		t.Fatal("stale review photo")
	}
	e.approveEnroll(id, enrollment, leader)
	roster := e.ok("GET", "/activities/"+id+"/roster", leader, nil)["items"].([]any)
	if len(roster) != 1 || roster[0].(chainData)["avatar"] != updated {
		t.Fatal("roster has a different avatar")
	}
}
