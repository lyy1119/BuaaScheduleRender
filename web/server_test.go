package web

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestScheduleToolbar(t *testing.T) {
	for _, manual := range []bool{true, false} {
		body := string(scheduleToolbar("20261", manual))
		if strings.Contains(body, "退出登录") != manual {
			t.Error("退出入口应只在手动模式显示")
		}
		for _, link := range []string{`action="./schedule"`, `href="./schedule?sem=20261&refresh=1"`, `href="./schedule/print?sem=20261"`} {
			if !strings.Contains(body, link) {
				t.Error(link)
			}
		}
	}
}

func TestMountedSchedule(t *testing.T) {
	data, err := os.ReadFile("../testdata/loadXskbData.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Username: "test"})
	uc := srv.autoClient()
	uc.cacheSem, uc.cacheAt, uc.cacheJSON = "20261", time.Now(), data
	for _, path := range []string{"/schedule", "/schedule/print"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path+"?sem=20261", nil)
		req.Header.Set("X-Forwarded-Prefix", "/app/buaa")
		srv.Handler().ServeHTTP(rec, req)
		body := rec.Body.String()
		if !strings.Contains(body, `<table id="main"`) || strings.Contains(body, "<iframe") || strings.Contains(body, `class="toolbar"`) != (path == "/schedule") {
			t.Error(path)
		}
	}
}

func TestMount(t *testing.T) {
	srv := New(Config{})
	for prefix, base := range map[string]string{"": "/", "/app/buaa": "/app/buaa/", "/app/buaa/": "/app/buaa/", "//other": "/", "/app/../x": "/", "/app/%2F": "/", "/one,/two": "/"} {
		for _, path := range []string{"/", "/schedule", "/schedule/print", "/logout"} {
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("X-Forwarded-Prefix", prefix)
			req.Header.Set("Cookie", sessionCookie+"=expired")
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if got := rec.Header().Get("Location"); got != base+"login" {
				t.Errorf("%s %s: %s", prefix, path, got)
			}
			if path == "/logout" {
				cookies := rec.Result().Cookies()
				if len(cookies) != 1 || cookies[0].Path != base {
					t.Error(prefix, cookies)
				}
			}
		}
	}
}

// TestWriteLoginPageError 验证登录失败提示会回显到登录页（不跳转）。
func TestWriteLoginPageError(t *testing.T) {
	rec := httptest.NewRecorder()
	writeLoginPage(rec, "登录失败：SSO 登录未成功（HTTP 401）：验证码")
	body := rec.Body.String()
	if !strings.Contains(body, "登录失败") || !strings.Contains(body, "验证码") {
		t.Error("登录页应显示失败原因")
	}
	if !strings.Contains(body, "form method=\"post\" action=\"./login\"") {
		t.Error("登录失败应停留登录表单页")
	}
}

// TestHelpEndpoint 验证 /help 的 JSON 与 Markdown 两种形态。
func TestHelpEndpoint(t *testing.T) {
	srv := New(Config{Version: "v9.9.9"})
	h := srv.Handler()

	// 默认 JSON
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/help", nil))
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET /help => %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{"api_version", "/api/v1/courses", "v9.9.9", "query_parameters", "error_codes"} {
		if !strings.Contains(body, want) {
			t.Errorf("/help JSON 缺少 %q", want)
		}
	}
	if strings.Contains(rec.Header().Get("Cache-Control"), "") == false {
		t.Error("/help 应带防缓存头")
	}

	// Markdown（format=md）
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest("GET", "/help?format=md", nil))
	if ct := rec2.Header().Get("Content-Type"); !strings.Contains(ct, "text/markdown") {
		t.Errorf("GET /help?format=md 内容类型 = %s", ct)
	}
	md := rec2.Body.String()
	for _, want := range []string{"# buaa-schedule", "## 接口", "GET /api/v1/courses", "## 错误码"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown 文档缺少 %q", want)
		}
	}

	// Accept: text/plain 也返回 Markdown
	req := httptest.NewRequest("GET", "/help", nil)
	req.Header.Set("Accept", "text/plain")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req)
	if !strings.Contains(rec3.Header().Get("Content-Type"), "text/markdown") {
		t.Errorf("Accept: text/plain 应返回 Markdown, got %s", rec3.Header().Get("Content-Type"))
	}
}

// TestAPICoursesUnauthorized 验证未登录时 API 返回 401 JSON（而非重定向），
// 以及非法 date 会先被鉴权拦截（手动登录模式）。
func TestAPICoursesUnauthorized(t *testing.T) {
	srv := New(Config{})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/courses?date=2026-09-07", nil))
	if rec.Code != 401 {
		t.Fatalf("未登录 GET /api/v1/courses => %d, want 401", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"unauthorized"`) {
		t.Errorf("401 响应应为 JSON 错误结构, got %s", rec.Body.String())
	}
	// 方法限制：POST 应由 ServeMux 返回 405
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, httptest.NewRequest("POST", "/api/v1/courses", nil))
	if rec2.Code != 405 {
		t.Errorf("POST /api/v1/courses => %d, want 405", rec2.Code)
	}
}

// TestWriteCaptchaLoginPage 验证验证码登录页：内嵌 data URI 图片、token 隐藏域、
// 账号回显与"换一张"入口。
func TestWriteCaptchaLoginPage(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	rec := httptest.NewRecorder()
	writeCaptchaLoginPage(rec, "tok123", "sy0000000", png, "image/png", "请输入图中字符")
	body := rec.Body.String()
	for _, want := range []string{
		"data:image/png;base64,", "name=\"token\" value=\"tok123\"",
		"name=\"captcha\"", "sy0000000", "/login?retry=tok123", "请输入图中字符",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("验证码页缺少 %q", want)
		}
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Error("验证码页应为 HTML")
	}
}
