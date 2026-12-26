package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"os"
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
	if len(str(e.ok("GET", "/me/selfie", newToken, nil)["avatar"])) < 100 {
		t.Fatal("thumbnail not available")
	}
}
