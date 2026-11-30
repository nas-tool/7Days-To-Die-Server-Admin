package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/auth"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver/native"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/scheduler"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/backup"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/configsvc"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/mod"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/player"
	gamesrv "github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/settings"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/user"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/worldmap"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/web"
)

func newTestServer(t *testing.T) (*httptest.Server, *http.Client) {
	return newTestServerWithAdmin(t, false)
}

func newTestServerWithAdmin(t *testing.T, seedAdmin bool, forcePasswordChange ...bool) (*httptest.Server, *http.Client) {
	t.Helper()
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	db, err := store.Open(context.Background(), filepath.Join(cfg.DataDir, "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("执行迁移失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	bus := events.NewBus()
	jobManager := jobs.NewManager(db, bus, 1)
	recorder := audit.NewRecorder(db, nil)
	gameDriver := native.New(native.Options{
		DataDir: cfg.DataDir,
		LogDir:  filepath.Join(cfg.DataDir, "logs"),
		RunDir:  filepath.Join(cfg.DataDir, "run"),
	})
	telnet := game.NewClient(cfg.Telnet.Addr, cfg.Telnet.Password, time.Second, time.Second)
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     recorder,
		Jobs:      jobManager,
		Events:    bus,
		Driver:    gameDriver,
		Telnet:    telnet,
		Platform:  platform.Current(),
		DataDir:   cfg.DataDir,
		LogDir:    filepath.Join(cfg.DataDir, "logs"),
		BackupDir: filepath.Join(cfg.DataDir, "backups"),
		Version:   "test",
	}
	gameService := gamesrv.New(environment)
	backupService := backup.New(environment, gameService)
	gameService.SetBeforeUpdateHook(func(ctx context.Context, actorID, note string) error {
		return backupService.CreateBeforeUpdate(ctx, actorID, note)
	})
	authService := auth.NewService(db, time.Hour, 24*time.Hour, nil)
	if seedAdmin {
		mustChange := len(forcePasswordChange) > 0 && forcePasswordChange[0]
		if _, err := authService.CreateInitialAdmin(context.Background(), "admin", "Sup3rSecret!2026", mustChange, "127.0.0.1", "test"); err != nil {
			t.Fatalf("创建测试管理员失败: %v", err)
		}
	}
	server := New(Deps{
		Config:        &cfg,
		Logger:        logger,
		Version:       "test",
		DB:            db,
		Auth:          authService,
		Audit:         recorder,
		Assets:        web.Dist(),
		StartedAt:     time.Now(),
		Driver:        gameDriver,
		Telnet:        telnet,
		Server:        gameService,
		ConfigService: configsvc.New(environment),
		Backup:        backupService,
		Player:        player.New(environment),
		Mod:           mod.New(environment),
		Settings:      settings.New(environment),
		Users:         user.New(environment),
		Jobs:          jobManager,
		Events:        bus,
		Scheduler:     scheduler.New(db, logger),
		World:         worldmap.New(environment),
	})
	httptestServer := httptest.NewServer(server)
	t.Cleanup(httptestServer.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("创建 Cookie jar 失败: %v", err)
	}
	return httptestServer, &http.Client{Jar: jar, Timeout: 10 * time.Second}
}

func doJSON(t *testing.T, client *http.Client, method, url string, body any, withCSRFHeader bool) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if withCSRFHeader {
		request.Header.Set("X-Requested-With", "7dtd-admin")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	_ = response.Body.Close()
	return response, payload
}

func TestMeta_WhenFresh_ExpectNotInitialized(t *testing.T) {
	server, client := newTestServer(t)
	response, payload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/meta", nil, false)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200，实际 %d，响应 %s", response.StatusCode, payload)
	}
	var meta metaResponse
	if err := json.Unmarshal(payload, &meta); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if meta.Initialized {
		t.Fatal("全新实例不应处于已初始化状态")
	}
	if meta.Driver != "native" {
		t.Fatalf("驱动应为 native，实际 %s", meta.Driver)
	}
	if meta.PanelVersion != "test" {
		t.Fatalf("版本号应为 test，实际 %s", meta.PanelVersion)
	}
}

func TestLogin_WhenCSRFHeaderMissing_ExpectForbidden(t *testing.T) {
	server, client := newTestServerWithAdmin(t, true)
	response, payload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "Sup3rSecret!2026",
	}, false)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("状态码应为 403，实际 %d，响应 %s", response.StatusCode, payload)
	}
	if !strings.Contains(string(payload), "CSRF_FAILED") {
		t.Fatalf("应返回 CSRF_FAILED，实际 %s", payload)
	}
}

func TestLogin_WhenValid_ExpectSessionAndAudit(t *testing.T) {
	server, client := newTestServerWithAdmin(t, true)
	response, payload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "Sup3rSecret!2026",
	}, true)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200，实际 %d，响应 %s", response.StatusCode, payload)
	}
	var session sessionResponse
	if err := json.Unmarshal(payload, &session); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	if session.User.Username != "admin" || session.User.Role != "super" {
		t.Fatalf("应返回超级管理员会话，实际 %+v", session.User)
	}
	if len(session.Permissions) == 0 {
		t.Fatal("应返回权限列表")
	}

	meResponse, mePayload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/auth/me", nil, false)
	if meResponse.StatusCode != http.StatusOK {
		t.Fatalf("会话应有效，实际 %d，响应 %s", meResponse.StatusCode, mePayload)
	}

	auditResponse, auditPayload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/audit", nil, false)
	if auditResponse.StatusCode != http.StatusOK {
		t.Fatalf("查询审计失败，实际 %d，响应 %s", auditResponse.StatusCode, auditPayload)
	}
	var list auditListResponse
	if err := json.Unmarshal(auditPayload, &list); err != nil {
		t.Fatalf("解析审计响应失败: %v", err)
	}
	found := false
	for _, item := range list.Items {
		if item.Action == audit.ActionLogin {
			found = true
		}
	}
	if !found {
		t.Fatalf("应记录一条登录审计，实际 %+v", list.Items)
	}
}

func newAuthedTestServer(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	server, client := newTestServerWithAdmin(t, true)
	response, payload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "Sup3rSecret!2026",
	}, true)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("登录失败: %d %s", response.StatusCode, payload)
	}
	return server, client
}

func TestMe_WhenNoCookie_ExpectUnauthenticated(t *testing.T) {
	server, client := newTestServer(t)
	response, payload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/auth/me", nil, false)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("状态码应为 401，实际 %d，响应 %s", response.StatusCode, payload)
	}
	if !strings.Contains(string(payload), "UNAUTHENTICATED") {
		t.Fatalf("应返回 UNAUTHENTICATED，实际 %s", payload)
	}
}

func TestLogin_WhenPasswordWrong_ExpectUnauthorized(t *testing.T) {
	server, client := newTestServerWithAdmin(t, true)
	response, payload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "WrongPassword!2026",
	}, true)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("状态码应为 401，实际 %d，响应 %s", response.StatusCode, payload)
	}
	if !strings.Contains(string(payload), "INVALID_CREDENTIALS") {
		t.Fatalf("应返回 INVALID_CREDENTIALS，实际 %s", payload)
	}
}

func TestStatic_WhenRoot_ExpectHTML(t *testing.T) {
	server, client := newTestServer(t)
	response, err := client.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("请求首页失败: %v", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("状态码应为 200，实际 %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("首页应为 HTML，实际 %s", contentType)
	}
}

func TestStatic_WhenPageWithoutSlash_ExpectHTML(t *testing.T) {
	server, client := newTestServer(t)
	response, err := client.Get(server.URL + "/dashboard")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("无尾斜杠的页面应返回 200，实际 %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("应返回 HTML，实际 %s", contentType)
	}
}

func TestStatic_WhenUnknownPath_Expect404(t *testing.T) {
	server, client := newTestServer(t)
	response, err := client.Get(server.URL + "/not-exist-page")
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("状态码应为 404，实际 %d", response.StatusCode)
	}
}

func TestEventsStream_WhenMiddlewareWrapsWriter_ExpectHelloFrame(t *testing.T) {
	server, client := newAuthedTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	stream, err := client.Do(request)
	if err != nil {
		t.Fatalf("建立事件流失败: %v", err)
	}
	defer func() {
		_ = stream.Body.Close()
	}()
	if stream.StatusCode != http.StatusOK {
		t.Fatalf("事件流状态码应为 200，实际 %d", stream.StatusCode)
	}
	if contentType := stream.Header.Get("Content-Type"); !strings.Contains(contentType, "text/event-stream") {
		t.Fatalf("响应类型应为 text/event-stream，实际 %s", contentType)
	}
	buffer := make([]byte, 128)
	read, err := stream.Body.Read(buffer)
	if err != nil {
		t.Fatalf("读取首帧失败: %v", err)
	}
	if !strings.Contains(string(buffer[:read]), "event: hello") {
		t.Fatalf("首帧应为 hello，实际 %q", string(buffer[:read]))
	}
}

func TestPasswordChangeRequired_WhenMustChange_ExpectBlockedUntilChanged(t *testing.T) {
	server, client := newTestServerWithAdmin(t, true, true)
	loginResponse, loginPayload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/login", map[string]string{
		"username": "admin",
		"password": "Sup3rSecret!2026",
	}, true)
	if loginResponse.StatusCode != http.StatusOK {
		t.Fatalf("登录失败，实际 %d，响应 %s", loginResponse.StatusCode, loginPayload)
	}
	meResponse, mePayload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/auth/me", nil, false)
	if meResponse.StatusCode != http.StatusOK {
		t.Fatalf("强制改密期间 /auth/me 必须可用，实际 %d，响应 %s", meResponse.StatusCode, mePayload)
	}
	var session sessionResponse
	if err := json.Unmarshal(mePayload, &session); err != nil {
		t.Fatalf("解析 /auth/me 失败: %v", err)
	}
	if !session.User.MustChangePassword {
		t.Fatal("应返回 must_change_password=true")
	}

	blockedResponse, blockedPayload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/jobs", nil, false)
	if blockedResponse.StatusCode != http.StatusForbidden {
		t.Fatalf("未改密时业务接口应返回 403，实际 %d，响应 %s", blockedResponse.StatusCode, blockedPayload)
	}
	if !strings.Contains(string(blockedPayload), apperr.CodePasswordChangeReq) {
		t.Fatalf("应返回 PASSWORD_CHANGE_REQUIRED，实际 %s", blockedPayload)
	}

	changeResponse, changePayload := doJSON(t, client, http.MethodPost, server.URL+"/api/v1/auth/password", map[string]string{
		"old_password": "Sup3rSecret!2026",
		"new_password": "NewSecret2026",
	}, true)
	if changeResponse.StatusCode != http.StatusNoContent && changeResponse.StatusCode != http.StatusOK {
		t.Fatalf("修改密码失败，实际 %d，响应 %s", changeResponse.StatusCode, changePayload)
	}
	afterResponse, afterPayload := doJSON(t, client, http.MethodGet, server.URL+"/api/v1/jobs", nil, false)
	if afterResponse.StatusCode != http.StatusOK {
		t.Fatalf("改密后业务接口应恢复 200，实际 %d，响应 %s", afterResponse.StatusCode, afterPayload)
	}
}
