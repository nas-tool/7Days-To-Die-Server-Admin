package backup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
)

const remoteSettingKey = "backup.remote"

// RemoteConfig 是 WebDAV 异地备份的配置。
type RemoteConfig struct {
	Enabled           bool   `json:"enabled"`
	URL               string `json:"url"`
	Username          string `json:"username"`
	Password          string `json:"password"`
	Keep              int    `json:"keep"`
	UploadAfterCreate bool   `json:"upload_after_create"`
}

var hrefPattern = regexp.MustCompile(`(?is)<[a-z0-9]+:href[^>]*>([^<]+)</[a-z0-9]+:href>`)
var plainHrefPattern = regexp.MustCompile(`(?is)<href[^>]*>([^<]+)</href>`)

// RemoteConfig 读取当前配置，缺省值按「关闭 + 保留 7 份 + 自动上传」处理。
func (s *Service) RemoteConfig(ctx context.Context) (RemoteConfig, error) {
	config := RemoteConfig{Keep: 7, UploadAfterCreate: true}
	raw, err := s.env.DB.Setting(ctx, remoteSettingKey)
	if err != nil || raw == "" {
		return config, nil
	}
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return RemoteConfig{Keep: 7, UploadAfterCreate: true}, nil
	}
	if config.Keep < 1 {
		config.Keep = 7
	}
	return config, nil
}

// SaveRemoteConfig 保存并校验异地备份配置。
func (s *Service) SaveRemoteConfig(ctx context.Context, actorID string, config RemoteConfig) error {
	config.URL = strings.TrimRight(strings.TrimSpace(config.URL), "/")
	if config.Keep < 1 || config.Keep > 365 {
		return apperr.New(apperr.CodeValidationFailed, "远端保留份数需在 1-365 之间").WithField("keep", "请填写 1-365")
	}
	if config.Enabled {
		parsed, err := url.Parse(config.URL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return apperr.New(apperr.CodeValidationFailed, "远端地址需为 http(s) 的 WebDAV 目录地址").
				WithField("url", "例如 https://dav.example.com/7dtd-backup")
		}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "序列化异地备份配置失败", err)
	}
	if err := s.env.DB.SetSetting(ctx, remoteSettingKey, string(raw), actorID, time.Now().UTC()); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "backup_remote",
		Detail: map[string]any{
			"enabled": config.Enabled,
			"url":     config.URL,
			"keep":    config.Keep,
			"user":    config.Username,
		},
	})
}

// TestRemote 检查目录可写：先尝试创建集合，再列出内容。
func (s *Service) TestRemote(ctx context.Context, config RemoteConfig) error {
	config.URL = strings.TrimRight(strings.TrimSpace(config.URL), "/")
	if config.URL == "" {
		return apperr.New(apperr.CodeValidationFailed, "请先填写远端地址")
	}
	if err := s.ensureCollection(ctx, config); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, "PROPFIND", config.URL, strings.NewReader(propfindBody))
	if err != nil {
		return apperr.Wrap(apperr.CodeValidationFailed, "远端地址无效", err)
	}
	request.Header.Set("Depth", "0")
	request.Header.Set("Content-Type", "application/xml; charset=utf-8")
	if config.Username != "" {
		request.SetBasicAuth(config.Username, config.Password)
	}
	response, err := s.httpClient().Do(request)
	if err != nil {
		return apperr.Wrap(apperr.CodeServiceUnavailable, "连接远端存储失败："+err.Error(), err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusMultiStatus && response.StatusCode != http.StatusOK {
		return apperr.Newf(apperr.CodeServiceUnavailable, "远端返回 %d，请检查地址、账号或目录权限", response.StatusCode)
	}
	return nil
}

// UploadBackup 手动把某个备份推到远端，返回远端地址。
func (s *Service) UploadBackup(ctx context.Context, id, actorID string) (string, error) {
	config, err := s.RemoteConfig(ctx)
	if err != nil {
		return "", err
	}
	if config.URL == "" {
		return "", apperr.New(apperr.CodeValidationFailed, "还没有配置异地存储地址")
	}
	record, err := s.env.DB.BackupByID(ctx, id)
	if err != nil {
		return "", err
	}
	if record.State != "ready" {
		return "", apperr.New(apperr.CodeValidationFailed, "备份尚未完成，无法上传")
	}
	localPath := filepath.Join(s.env.BackupDir, record.RelPath)
	_ = s.env.DB.SetBackupRemote(ctx, id, "uploading", "")
	remoteURL, uploadErr := s.upload(ctx, config, localPath, record.Filename)
	if uploadErr != nil {
		_ = s.env.DB.SetBackupRemote(ctx, id, "failed", "")
		return "", uploadErr
	}
	_ = s.env.DB.SetBackupRemote(ctx, id, "uploaded", remoteURL)
	_ = s.pruneRemote(ctx, config)
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "backup.remote_upload",
		TargetType: "backup",
		TargetID:   id,
		Detail:     map[string]any{"url": remoteURL, "filename": record.Filename},
	})
	return remoteURL, nil
}

func (s *Service) upload(ctx context.Context, config RemoteConfig, localPath, filename string) (string, error) {
	file, err := os.Open(localPath)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeNotFound, "读取备份文件失败", err)
	}
	defer func() {
		_ = file.Close()
	}()
	info, err := file.Stat()
	if err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "读取备份文件大小失败", err)
	}
	if err := s.ensureCollection(ctx, config); err != nil {
		return "", err
	}
	target := config.URL + "/" + url.PathEscape(filename)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, target, file)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeValidationFailed, "远端地址无效", err)
	}
	request.ContentLength = info.Size()
	request.Header.Set("Content-Type", "application/octet-stream")
	if config.Username != "" {
		request.SetBasicAuth(config.Username, config.Password)
	}
	response, err := s.httpClient().Do(request)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeServiceUnavailable, "上传到远端失败："+err.Error(), err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		_ = response.Body.Close()
	}()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", apperr.Newf(apperr.CodeServiceUnavailable, "远端拒绝上传（HTTP %d）", response.StatusCode)
	}
	return target, nil
}

func (s *Service) ensureCollection(ctx context.Context, config RemoteConfig) error {
	request, err := http.NewRequestWithContext(ctx, "MKCOL", config.URL, nil)
	if err != nil {
		return apperr.Wrap(apperr.CodeValidationFailed, "远端地址无效", err)
	}
	if config.Username != "" {
		request.SetBasicAuth(config.Username, config.Password)
	}
	response, err := s.httpClient().Do(request)
	if err != nil {
		return apperr.Wrap(apperr.CodeServiceUnavailable, "连接远端存储失败："+err.Error(), err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	// 405 表示目录已存在，409 表示父目录不存在
	switch response.StatusCode {
	case http.StatusCreated, http.StatusOK, http.StatusNoContent, http.StatusMethodNotAllowed:
		return nil
	case http.StatusConflict:
		return apperr.New(apperr.CodeServiceUnavailable, "远端父目录不存在，请先在 WebDAV 里创建该路径")
	default:
		return apperr.Newf(apperr.CodeServiceUnavailable, "远端返回 %d，请检查账号与目录权限", response.StatusCode)
	}
}

// pruneRemote 按保留份数删除远端最旧的备份。
func (s *Service) pruneRemote(ctx context.Context, config RemoteConfig) error {
	if config.Keep <= 0 {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, "PROPFIND", config.URL+"/", strings.NewReader(propfindBody))
	if err != nil {
		return err
	}
	request.Header.Set("Depth", "1")
	request.Header.Set("Content-Type", "application/xml; charset=utf-8")
	if config.Username != "" {
		request.SetBasicAuth(config.Username, config.Password)
	}
	response, err := s.httpClient().Do(request)
	if err != nil {
		return err
	}
	defer func() {
		_ = response.Body.Close()
	}()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return err
	}
	names := parseHrefs(string(body))
	if len(names) <= config.Keep {
		return nil
	}
	sort.Strings(names)
	for _, name := range names[:len(names)-config.Keep] {
		deleteRequest, err := http.NewRequestWithContext(ctx, http.MethodDelete, config.URL+"/"+url.PathEscape(name), nil)
		if err != nil {
			continue
		}
		if config.Username != "" {
			deleteRequest.SetBasicAuth(config.Username, config.Password)
		}
		if deleteResponse, err := s.httpClient().Do(deleteRequest); err == nil {
			_ = deleteResponse.Body.Close()
		}
	}
	return nil
}

func parseHrefs(body string) []string {
	matches := hrefPattern.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		matches = plainHrefPattern.FindAllStringSubmatch(body, -1)
	}
	names := make([]string, 0, len(matches))
	for _, match := range matches {
		raw := strings.TrimSpace(match[1])
		if raw == "" || strings.HasSuffix(raw, "/") {
			continue
		}
		name := path.Base(strings.TrimSuffix(raw, "/"))
		if !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		if decoded, err := url.PathUnescape(name); err == nil {
			name = decoded
		}
		names = append(names, name)
	}
	return names
}

func (s *Service) httpClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Minute}
}

const propfindBody = `<?xml version="1.0" encoding="utf-8"?>
<d:propfind xmlns:d="DAV:">
  <d:prop><d:displayname/><d:getcontentlength/><d:getlastmodified/></d:prop>
</d:propfind>`
