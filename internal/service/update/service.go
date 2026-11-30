package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
)

const (
	latestReleaseURL  = "https://api.github.com/repos/%s/releases/latest"
	releaseCacheTTL   = 15 * time.Minute
	releaseTimeout    = 20 * time.Second
	assetTimeout      = 10 * time.Minute
	maxAssetBytes     = 200 << 20
	updateTempPattern = ".7dtd-admin-update-"
)

type Status struct {
	Configured     bool   `json:"configured"`
	Repo           string `json:"repo"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	HasUpdate      bool   `json:"has_update"`
	CanSelfUpdate  bool   `json:"can_self_update"`
	Notes          string `json:"notes"`
	PageURL        string `json:"page_url"`
	PublishedAt    int64  `json:"published_at"`
	AssetName      string `json:"asset_name"`
	AssetSize      int64  `json:"asset_size"`
	CheckedAt      int64  `json:"checked_at"`
}

type release struct {
	Version     string
	Notes       string
	PageURL     string
	PublishedAt int64
	AssetName   string
	AssetURL    string
	AssetSize   int64
	ChecksumURL string
}

type Service struct {
	env     *env.Env
	repo    string
	current string
	client  *http.Client
	mu      sync.Mutex
	cached  *release
	expires time.Time
}

func New(environment *env.Env) *Service {
	return &Service{
		env:     environment,
		repo:    strings.TrimSpace(environment.Config.GitHubRepo),
		current: environment.Version,
		client:  &http.Client{Timeout: releaseTimeout},
	}
}

func (s *Service) Check(ctx context.Context, refresh bool) (Status, error) {
	if s.repo == "" {
		return Status{Configured: false, CurrentVersion: s.current, CanSelfUpdate: selfUpdateSupported()}, nil
	}
	latest, err := s.resolve(ctx, refresh)
	if err != nil {
		if apperr.Code(err) == apperr.CodeNotFound {
			return Status{
				Configured:     true,
				Repo:           s.repo,
				CurrentVersion: s.current,
				CanSelfUpdate:  selfUpdateSupported(),
				CheckedAt:      time.Now().Unix(),
			}, nil
		}
		return Status{}, err
	}
	return Status{
		Configured:     true,
		Repo:           s.repo,
		CurrentVersion: s.current,
		LatestVersion:  latest.Version,
		HasUpdate:      compareVersions(latest.Version, s.current) > 0,
		CanSelfUpdate:  selfUpdateSupported() && latest.AssetURL != "",
		Notes:          latest.Notes,
		PageURL:        latest.PageURL,
		PublishedAt:    latest.PublishedAt,
		AssetName:      latest.AssetName,
		AssetSize:      latest.AssetSize,
		CheckedAt:      time.Now().Unix(),
	}, nil
}

func (s *Service) Apply(ctx context.Context, actorID string) (jobs.Job, error) {
	if s.repo == "" {
		return jobs.Job{}, apperr.New(apperr.CodeValidationFailed, "未配置 GitHub 仓库，无法在线更新")
	}
	if !selfUpdateSupported() {
		return jobs.Job{}, apperr.New(apperr.CodePlatformUnsupported, "当前系统不支持面板自更新，请从 GitHub 手动下载替换")
	}
	executable, err := os.Executable()
	if err != nil {
		return jobs.Job{}, apperr.Wrap(apperr.CodeUpdateFailed, "无法定位面板可执行文件", err)
	}
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypePanelUpdate,
		Group:   jobs.GroupPanel,
		ActorID: actorID,
		Payload: map[string]any{"repo": s.repo},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			return s.install(runCtx, reporter, executable)
		},
	})
}

func (s *Service) Restart(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		_ = execSelf()
	}()
}

func (s *Service) install(ctx context.Context, reporter jobs.Reporter, executable string) (any, error) {
	reporter.Report(3, "正在获取最新版本")
	latest, err := s.resolve(ctx, true)
	if err != nil {
		return nil, err
	}
	if compareVersions(latest.Version, s.current) <= 0 {
		return nil, apperr.Newf(apperr.CodeConflict, "当前已是最新版本 %s", s.current)
	}
	if latest.AssetURL == "" {
		return nil, apperr.Newf(apperr.CodeNotFound, "版本 %s 未提供当前平台的构建产物", latest.Version)
	}

	directory := filepath.Dir(executable)
	target, err := os.CreateTemp(directory, updateTempPattern)
	if err != nil {
		if os.IsPermission(err) {
			return nil, apperr.Wrap(apperr.CodeUpdateFailed, "面板目录不可写，请将目录属主调整为服务运行用户后重试", err)
		}
		return nil, apperr.Wrap(apperr.CodeUpdateFailed, "无法在面板目录创建更新文件", err)
	}
	temporary := target.Name()
	target.Close()
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporary)
		}
	}()

	reporter.Report(8, "正在下载 "+latest.AssetName)
	digest, err := s.download(ctx, latest.AssetURL, temporary, latest.AssetSize, func(percent int) {
		reporter.Report(10+percent*70/100, fmt.Sprintf("正在下载更新包 %d%%", percent))
	})
	if err != nil {
		return nil, err
	}

	if latest.ChecksumURL != "" {
		reporter.Report(82, "正在校验更新包")
		expected, err := s.checksum(ctx, latest.ChecksumURL, latest.AssetName)
		if err != nil {
			return nil, err
		}
		if expected != "" && !strings.EqualFold(expected, digest) {
			return nil, apperr.Newf(apperr.CodeUpdateFailed, "更新包校验失败，期望 %s，实际 %s", expected, digest)
		}
	}

	if !looksExecutable(temporary) {
		return nil, apperr.New(apperr.CodeUpdateFailed, "下载的文件不是可执行程序，已放弃更新")
	}
	if err := os.Chmod(temporary, 0o755); err != nil {
		return nil, apperr.Wrap(apperr.CodeUpdateFailed, "无法设置可执行权限", err)
	}

	reporter.Report(88, "正在备份当前版本")
	backup := executable + ".bak-" + s.current
	if err := copyFile(executable, backup); err != nil {
		return nil, apperr.Wrap(apperr.CodeUpdateFailed, "备份当前版本失败，已放弃更新", err)
	}

	reporter.Report(94, "正在替换面板程序")
	if err := os.Rename(temporary, executable); err != nil {
		return nil, apperr.Wrap(apperr.CodeUpdateFailed, "替换面板程序失败", err)
	}
	removeTemporary = false
	reporter.Report(100, "已更新到 "+latest.Version)
	return map[string]any{
		"version":         latest.Version,
		"previous":        s.current,
		"backup":          backup,
		"needs_restart":   true,
		"downloaded_size": latest.AssetSize,
	}, nil
}

func (s *Service) resolve(ctx context.Context, refresh bool) (*release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !refresh && s.cached != nil && time.Now().Before(s.expires) {
		return s.cached, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(latestReleaseURL, s.repo), nil)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "构建更新请求失败", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "7dtd-admin/"+s.current)
	response, err := s.client.Do(request)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeServiceUnavailable, "无法连接 GitHub，请检查服务器网络或代理设置", err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, apperr.Newf(apperr.CodeNotFound, "仓库 %s 还没有发布任何版本", s.repo)
	case http.StatusForbidden:
		return nil, apperr.New(apperr.CodeServiceUnavailable, "GitHub 接口触发限流，请稍后重试")
	default:
		return nil, apperr.Newf(apperr.CodeServiceUnavailable, "GitHub 返回状态码 %d", response.StatusCode)
	}

	var payload githubRelease
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, apperr.Wrap(apperr.CodeServiceUnavailable, "解析 GitHub 版本信息失败", err)
	}
	if strings.TrimSpace(payload.TagName) == "" {
		return nil, apperr.New(apperr.CodeNotFound, "GitHub 未返回有效的版本号")
	}

	resolved := &release{
		Version:     payload.TagName,
		Notes:       strings.TrimSpace(payload.Body),
		PageURL:     payload.HTMLURL,
		PublishedAt: payload.PublishedAt.Unix(),
	}
	for _, asset := range payload.Assets {
		name := strings.ToLower(asset.Name)
		if strings.Contains(name, "checksum") || strings.Contains(name, "sha256") || strings.Contains(name, "sha512") || strings.HasSuffix(name, ".sum") {
			if resolved.ChecksumURL == "" {
				resolved.ChecksumURL = asset.BrowserDownloadURL
			}
			continue
		}
		if resolved.AssetURL == "" && strings.Contains(name, runtime.GOOS+"-"+runtime.GOARCH) {
			resolved.AssetName = asset.Name
			resolved.AssetURL = asset.BrowserDownloadURL
			resolved.AssetSize = asset.Size
		}
	}

	s.cached = resolved
	s.expires = time.Now().Add(releaseCacheTTL)
	return resolved, nil
}

func (s *Service) download(ctx context.Context, url, target string, size int64, report func(int)) (string, error) {
	requestCtx, cancel := context.WithTimeout(ctx, assetTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, url, nil)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "构建下载请求失败", err)
	}
	request.Header.Set("User-Agent", "7dtd-admin/"+s.current)
	response, err := s.client.Do(request)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeServiceUnavailable, "下载更新包失败", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", apperr.Newf(apperr.CodeServiceUnavailable, "下载更新包失败，状态码 %d", response.StatusCode)
	}
	if response.ContentLength > maxAssetBytes {
		return "", apperr.New(apperr.CodeUpdateFailed, "更新包超过 200MB，已放弃下载")
	}
	if size <= 0 {
		size = response.ContentLength
	}

	file, err := os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeUpdateFailed, "无法写入更新文件", err)
	}
	defer file.Close()

	hasher := sha256.New()
	source := &progressReader{reader: io.LimitReader(response.Body, maxAssetBytes), total: size, report: report}
	if _, err := io.Copy(io.MultiWriter(file, hasher), source); err != nil {
		return "", apperr.Wrap(apperr.CodeServiceUnavailable, "下载更新包中断", err)
	}
	if err := file.Sync(); err != nil {
		return "", apperr.Wrap(apperr.CodeUpdateFailed, "写入更新文件失败", err)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (s *Service) checksum(ctx context.Context, url, assetName string) (string, error) {
	requestCtx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, url, nil)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "构建校验请求失败", err)
	}
	request.Header.Set("User-Agent", "7dtd-admin/"+s.current)
	response, err := s.client.Do(request)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeServiceUnavailable, "下载校验文件失败", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", apperr.Newf(apperr.CodeServiceUnavailable, "下载校验文件失败，状态码 %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", apperr.Wrap(apperr.CodeServiceUnavailable, "读取校验文件失败", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName {
			return fields[0], nil
		}
	}
	return "", nil
}

type progressReader struct {
	reader io.Reader
	total  int64
	read   int64
	last   int
	report func(int)
}

func (p *progressReader) Read(buffer []byte) (int, error) {
	count, err := p.reader.Read(buffer)
	p.read += int64(count)
	if p.total > 0 && p.report != nil {
		percent := int(p.read * 100 / p.total)
		if percent >= p.last+5 {
			p.last = percent
			p.report(percent)
		}
	}
	return count, err
}

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}
