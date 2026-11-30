package mod

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	maxUploadBytes  = 200 << 20
	maxExtractBytes = 2 << 30
	maxArchiveFiles = 5000
	modInfoFileName = "ModInfo.xml"
)

var (
	// 官方 ModInfo.xml 是属性格式（<Name value="X"/>），少数模组用文本格式（<Name>X</Name>），两种都要支持。
	modNamePattern     = regexp.MustCompile(`(?is)<Name\s+value\s*=\s*["']([^"']+)["']`)
	modDisplayPattern  = regexp.MustCompile(`(?is)<DisplayName\s+value\s*=\s*["']([^"']+)["']`)
	modVersionPattern  = regexp.MustCompile(`(?is)<Version\s+value\s*=\s*["']([^"']+)["']`)
	modAuthorPattern   = regexp.MustCompile(`(?is)<Author\s+value\s*=\s*["']([^"']+)["']`)
	modNameTextPattern = regexp.MustCompile(`(?is)<Name>\s*([^<]+?)\s*</Name>`)
	modDisplayTextPatt = regexp.MustCompile(`(?is)<DisplayName>\s*([^<]+?)\s*</DisplayName>`)
	modVersionTextPatt = regexp.MustCompile(`(?is)<Version>\s*([^<]+?)\s*</Version>`)
	modAuthorTextPatt  = regexp.MustCompile(`(?is)<Author>\s*([^<]+?)\s*</Author>`)
)

type ModInfo struct {
	Name        string
	DisplayName string
	Version     string
	Author      string
}

type Service struct {
	env       *env.Env
	community *releaseResolver
}

func New(environment *env.Env) *Service {
	return &Service{env: environment, community: newReleaseResolver()}
}

func (s *Service) List(ctx context.Context) ([]store.Mod, error) {
	paths := s.env.Driver.Paths()
	if err := os.MkdirAll(paths.ModsDir, 0o755); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "创建模组目录失败", err)
	}
	folders := make([]string, 0)
	enabledMap := make(map[string]bool)
	for _, item := range s.scanDir(paths.ModsDir) {
		folders = append(folders, item)
		enabledMap[item] = true
	}
	for _, item := range s.scanDir(paths.DisabledModsDir) {
		folders = append(folders, item)
		enabledMap[item] = false
	}
	now := time.Now().UTC()
	for _, folder := range folders {
		directory := s.directoryFor(folder, enabledMap[folder])
		info, err := readModInfo(directory)
		state := "installed"
		if !enabledMap[folder] {
			state = "disabled"
		}
		if err != nil {
			state = "broken"
		}
		size, _ := dirSize(directory)
		record := store.Mod{
			ID:          store.NewID(),
			Folder:      folder,
			Name:        info.Name,
			DisplayName: info.DisplayName,
			Version:     info.Version,
			Author:      info.Author,
			Source:      "upload",
			Enabled:     enabledMap[folder],
			SizeBytes:   size,
			State:       state,
			InstalledAt: now,
		}
		if existing, err := s.env.DB.ModByFolder(ctx, folder); err == nil {
			record.ID = existing.ID
			record.Source = existing.Source
			record.SourceURL = existing.SourceURL
			record.InstalledAt = existing.InstalledAt
			record.InstalledBy = existing.InstalledBy
		}
		_ = s.env.DB.UpsertMod(ctx, record)
	}
	_ = s.env.DB.DeleteModsExcept(ctx, folders)
	return s.env.DB.ListMods(ctx)
}

func (s *Service) Detail(ctx context.Context, id string) (store.Mod, string, error) {
	item, err := s.env.DB.ModByID(ctx, id)
	if err != nil {
		return store.Mod{}, "", err
	}
	directory := s.directoryFor(item.Folder, item.Enabled)
	raw, err := os.ReadFile(filepath.Join(directory, modInfoFileName))
	if err != nil {
		return item, "", nil
	}
	return item, string(raw), nil
}

func (s *Service) scanDir(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	result := make([]string, 0)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), modInfoFileName)); err != nil {
			continue
		}
		result = append(result, entry.Name())
	}
	return result
}

func (s *Service) directoryFor(folder string, enabled bool) string {
	paths := s.env.Driver.Paths()
	if enabled {
		return filepath.Join(paths.ModsDir, folder)
	}
	return filepath.Join(paths.DisabledModsDir, folder)
}

func (s *Service) Upload(ctx context.Context, filename string, reader io.Reader, size int64, actorID string) (store.Mod, error) {
	if size > maxUploadBytes {
		return store.Mod{}, apperr.New(apperr.CodeUploadTooLarge, "压缩包超过 200MB 上限")
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".zip") {
		return store.Mod{}, apperr.New(apperr.CodeUnsupportedArchive, "只支持 zip 格式的模组包")
	}
	tempDir, err := os.MkdirTemp(s.env.DataDir, "mod-upload-*")
	if err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建临时目录失败", err)
	}
	defer func() {
		_ = os.RemoveAll(tempDir)
	}()
	archivePath := filepath.Join(tempDir, "upload.zip")
	archiveFile, err := os.Create(archivePath)
	if err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建上传文件失败", err)
	}
	written, err := io.Copy(archiveFile, io.LimitReader(reader, maxUploadBytes+1))
	if err != nil {
		_ = archiveFile.Close()
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "保存上传文件失败", err)
	}
	_ = archiveFile.Close()
	if written > maxUploadBytes {
		return store.Mod{}, apperr.New(apperr.CodeUploadTooLarge, "压缩包超过 200MB 上限")
	}
	return s.installArchive(ctx, archivePath, filename, actorID, "upload", "")
}

func (s *Service) installArchive(ctx context.Context, archivePath, filename, actorID, source, sourceURL string) (store.Mod, error) {
	workDir, err := os.MkdirTemp(s.env.DataDir, "mod-extract-*")
	if err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建解压目录失败", err)
	}
	defer func() {
		_ = os.RemoveAll(workDir)
	}()
	if err := extractZip(archivePath, workDir); err != nil {
		return store.Mod{}, err
	}
	root, err := findModRoot(workDir)
	if err != nil {
		return store.Mod{}, err
	}
	info, err := readModInfo(root)
	if err != nil {
		return store.Mod{}, apperr.New(apperr.CodeUnsupportedArchive, "模组包内缺少可解析的 ModInfo.xml")
	}
	folder := sanitizeFolder(info.Name)
	if folder == "" {
		folder = sanitizeFolder(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	}
	if folder == "" {
		return store.Mod{}, apperr.New(apperr.CodeUnsupportedArchive, "无法确定模组目录名")
	}
	paths := s.env.Driver.Paths()
	target := filepath.Join(paths.ModsDir, folder)
	if _, err := os.Stat(target); err == nil {
		return store.Mod{}, apperr.Newf(apperr.CodeConflict, "模组 %s 已存在，请先删除旧版本", folder)
	}
	if err := os.MkdirAll(paths.ModsDir, 0o755); err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建模组目录失败", err)
	}
	if err := os.Rename(root, target); err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "安装模组失败", err)
	}
	size, _ := dirSize(target)
	digest, _ := fileDigest(filepath.Join(target, modInfoFileName))
	record := store.Mod{
		ID:          store.NewID(),
		Folder:      folder,
		Name:        info.Name,
		DisplayName: info.DisplayName,
		Version:     info.Version,
		Author:      info.Author,
		Source:      source,
		SourceURL:   sourceURL,
		Enabled:     true,
		SizeBytes:   size,
		SHA256:      digest,
		State:       "installed",
		InstalledAt: time.Now().UTC(),
		InstalledBy: actorID,
	}
	if err := s.env.DB.UpsertMod(ctx, record); err != nil {
		return store.Mod{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionModUpload,
		TargetType: "mod",
		TargetID:   folder,
		Detail:     map[string]any{"source": source, "url": sourceURL, "version": info.Version},
	})
	return record, nil
}

func (s *Service) SetEnabled(ctx context.Context, id, actorID string, enabled bool) (store.Mod, error) {
	record, err := s.env.DB.ModByID(ctx, id)
	if err != nil {
		return store.Mod{}, err
	}
	paths := s.env.Driver.Paths()
	from := filepath.Join(paths.ModsDir, record.Folder)
	to := filepath.Join(paths.DisabledModsDir, record.Folder)
	if enabled {
		from = filepath.Join(paths.DisabledModsDir, record.Folder)
		to = filepath.Join(paths.ModsDir, record.Folder)
	}
	if from == to {
		return record, nil
	}
	if _, err := os.Stat(from); err != nil {
		return store.Mod{}, apperr.New(apperr.CodeNotFound, "模组目录不存在，请刷新列表")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建模组目录失败", err)
	}
	if err := os.Rename(from, to); err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "移动模组目录失败", err)
	}
	if err := s.env.DB.SetModEnabled(ctx, id, enabled); err != nil {
		return store.Mod{}, err
	}
	record.Enabled = enabled
	if enabled {
		record.State = "installed"
	} else {
		record.State = "disabled"
	}
	action := "mod.enable"
	if !enabled {
		action = "mod.disable"
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     action,
		TargetType: "mod",
		TargetID:   record.Folder,
	})
	return record, nil
}

func (s *Service) Delete(ctx context.Context, id, actorID string) error {
	record, err := s.env.DB.ModByID(ctx, id)
	if err != nil {
		return err
	}
	paths := s.env.Driver.Paths()
	for _, directory := range []string{
		filepath.Join(paths.ModsDir, record.Folder),
		filepath.Join(paths.DisabledModsDir, record.Folder),
	} {
		if err := os.RemoveAll(directory); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "删除模组目录失败", err)
		}
	}
	if err := s.env.DB.DeleteMod(ctx, id); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "mod.delete",
		TargetType: "mod",
		TargetID:   record.Folder,
	})
}

func (s *Service) Pull(ctx context.Context, actorID string, urls []string) (jobs.Job, error) {
	cleaned := make([]string, 0, len(urls))
	for _, item := range urls {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
			return jobs.Job{}, apperr.Newf(apperr.CodeValidationFailed, "下载地址不合法：%s", trimmed)
		}
		cleaned = append(cleaned, trimmed)
	}
	if len(cleaned) == 0 {
		return jobs.Job{}, apperr.New(apperr.CodeValidationFailed, "请至少填写一个下载地址")
	}
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeModPull,
		Group:   jobs.GroupMods,
		ActorID: actorID,
		Payload: map[string]any{"urls": cleaned},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			results := make([]map[string]any, 0, len(cleaned))
			for index, url := range cleaned {
				base := index * 100 / len(cleaned)
				reporter.Report(base, fmt.Sprintf("正在下载 %d/%d", index+1, len(cleaned)))
				name, err := s.downloadAndInstall(runCtx, url, actorID)
				item := map[string]any{"url": url, "ok": err == nil}
				if err != nil {
					item["error"] = err.Error()
				} else {
					item["folder"] = name
				}
				results = append(results, item)
			}
			reporter.Report(100, "批量拉取完成")
			return map[string]any{"results": results}, nil
		},
	})
}

func (s *Service) downloadAndInstall(ctx context.Context, url, actorID string) (string, error) {
	archivePath, cleanup, err := s.fetchArchive(ctx, url)
	if err != nil {
		return "", err
	}
	defer cleanup()
	record, err := s.installArchive(ctx, archivePath, filepath.Base(url), actorID, "remote", url)
	if err != nil {
		return "", err
	}
	return record.Folder, nil
}

// fetchArchive 下载 zip 到临时目录并做大小限制校验；调用方负责调用 cleanup 清理临时目录。
func (s *Service) fetchArchive(ctx context.Context, url string) (string, func(), error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", nil, apperr.Wrap(apperr.CodeValidationFailed, "下载地址不合法", err)
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return "", nil, apperr.Wrap(apperr.CodeInternal, "下载失败", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		return "", nil, apperr.Newf(apperr.CodeInternal, "下载失败，HTTP %d", response.StatusCode)
	}
	tempDir, err := os.MkdirTemp(s.env.DataDir, "mod-remote-*")
	if err != nil {
		return "", nil, apperr.Wrap(apperr.CodeInternal, "创建临时目录失败", err)
	}
	path := filepath.Join(tempDir, "mod.zip")
	file, err := os.Create(path)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return "", nil, apperr.Wrap(apperr.CodeInternal, "创建临时文件失败", err)
	}
	written, err := io.Copy(file, io.LimitReader(response.Body, maxUploadBytes+1))
	_ = file.Close()
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return "", nil, apperr.Wrap(apperr.CodeInternal, "保存下载内容失败", err)
	}
	if written > maxUploadBytes {
		_ = os.RemoveAll(tempDir)
		return "", nil, apperr.New(apperr.CodeUploadTooLarge, "模组包超过 200MB 上限")
	}
	return path, func() { _ = os.RemoveAll(tempDir) }, nil
}

// Update 从来源 URL 重新下载并覆盖安装模组；仅支持 remote 来源，保持原启用状态。
func (s *Service) Update(ctx context.Context, id, actorID string) (store.Mod, error) {
	record, err := s.env.DB.ModByID(ctx, id)
	if err != nil {
		return store.Mod{}, err
	}
	if (record.Source != "remote" && record.Source != "community") || strings.TrimSpace(record.SourceURL) == "" {
		return store.Mod{}, apperr.New(apperr.CodeValidationFailed, "只有通过 URL 或社区库安装的模组支持在线更新；本模组来源为本地上传，请删除后重新上传新版本")
	}

	archivePath, cleanup, err := s.fetchArchive(ctx, record.SourceURL)
	if err != nil {
		return store.Mod{}, err
	}
	defer cleanup()

	workDir, err := os.MkdirTemp(s.env.DataDir, "mod-update-*")
	if err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建解压目录失败", err)
	}
	defer func() {
		_ = os.RemoveAll(workDir)
	}()
	if err := extractZip(archivePath, workDir); err != nil {
		return store.Mod{}, err
	}
	root, err := findModRoot(workDir)
	if err != nil {
		return store.Mod{}, err
	}
	info, err := readModInfo(root)
	if err != nil {
		return store.Mod{}, apperr.New(apperr.CodeUnsupportedArchive, "模组包内缺少可解析的 ModInfo.xml")
	}
	if sanitizeFolder(info.Name) != record.Folder {
		return store.Mod{}, apperr.Newf(apperr.CodeValidationFailed, "下载内容是模组 %s，与已安装的 %s 不一致，拒绝覆盖", sanitizeFolder(info.Name), record.Folder)
	}

	paths := s.env.Driver.Paths()
	oldDir := filepath.Join(paths.ModsDir, record.Folder)
	if !record.Enabled {
		oldDir = filepath.Join(paths.DisabledModsDir, record.Folder)
	}
	backupDir, err := os.MkdirTemp(s.env.DataDir, "mod-backup-*")
	if err != nil {
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "创建备份目录失败", err)
	}
	defer func() {
		_ = os.RemoveAll(backupDir)
	}()

	hadOld := false
	if _, err := os.Stat(oldDir); err == nil {
		if err := moveDir(oldDir, filepath.Join(backupDir, record.Folder)); err != nil {
			return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "备份旧版本失败", err)
		}
		hadOld = true
	}
	if err := moveDir(root, oldDir); err != nil {
		if hadOld {
			_ = moveDir(filepath.Join(backupDir, record.Folder), oldDir)
		}
		return store.Mod{}, apperr.Wrap(apperr.CodeInternal, "安装新版本失败", err)
	}

	size, _ := dirSize(oldDir)
	digest, _ := fileDigest(filepath.Join(oldDir, modInfoFileName))
	record.DisplayName = info.DisplayName
	record.Version = info.Version
	record.Author = info.Author
	record.SizeBytes = size
	record.SHA256 = digest
	record.InstalledAt = time.Now().UTC()
	record.State = "installed"
	if !record.Enabled {
		record.State = "disabled"
	}
	if err := s.env.DB.UpsertMod(ctx, record); err != nil {
		return store.Mod{}, err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "mod.update",
		TargetType: "mod",
		TargetID:   record.Folder,
		Detail:     map[string]any{"url": record.SourceURL, "version": info.Version},
	})
	return record, nil
}

func readModInfo(directory string) (ModInfo, error) {
	raw, err := os.ReadFile(filepath.Join(directory, modInfoFileName))
	if err != nil {
		return ModInfo{}, apperr.Wrap(apperr.CodeNotFound, "未找到 ModInfo.xml", err)
	}
	content := string(raw)
	info := ModInfo{
		Name:        firstMatchAny(content, modNamePattern, modNameTextPattern),
		DisplayName: firstMatchAny(content, modDisplayPattern, modDisplayTextPatt),
		Version:     firstMatchAny(content, modVersionPattern, modVersionTextPatt),
		Author:      firstMatchAny(content, modAuthorPattern, modAuthorTextPatt),
	}
	if info.Name == "" && info.DisplayName == "" {
		return ModInfo{}, apperr.New(apperr.CodeUnsupportedArchive, "ModInfo.xml 缺少必要字段")
	}
	if info.Name == "" {
		info.Name = info.DisplayName
	}
	return info, nil
}

func firstMatch(pattern *regexp.Regexp, content string) string {
	match := pattern.FindStringSubmatch(content)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

// firstMatchAny 依次尝试多个模式，返回第一个非空命中（属性格式优先于文本格式）。
func firstMatchAny(content string, patterns ...*regexp.Regexp) string {
	for _, pattern := range patterns {
		if value := firstMatch(pattern, content); value != "" {
			return value
		}
	}
	return ""
}

func findModRoot(workDir string) (string, error) {
	if _, err := os.Stat(filepath.Join(workDir, modInfoFileName)); err == nil {
		return workDir, nil
	}
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "读取解压目录失败", err)
	}
	var directories []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		directories = append(directories, filepath.Join(workDir, entry.Name()))
	}
	if len(directories) == 1 {
		if _, err := os.Stat(filepath.Join(directories[0], modInfoFileName)); err == nil {
			return directories[0], nil
		}
	}
	for _, directory := range directories {
		if _, err := os.Stat(filepath.Join(directory, modInfoFileName)); err == nil {
			return directory, nil
		}
	}
	return "", apperr.New(apperr.CodeUnsupportedArchive, "模组包内未找到 ModInfo.xml")
}

func extractZip(archivePath, targetDir string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return apperr.Wrap(apperr.CodeUnsupportedArchive, "压缩包格式异常", err)
	}
	defer func() {
		_ = reader.Close()
	}()
	if len(reader.File) > maxArchiveFiles {
		return apperr.New(apperr.CodeUnsupportedArchive, "压缩包条目过多，已拒绝")
	}
	total := int64(0)
	for _, entry := range reader.File {
		destination, err := safeJoin(targetDir, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
			}
			continue
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return apperr.New(apperr.CodeUnsupportedArchive, "压缩包包含符号链接，已拒绝")
		}
		total += int64(entry.UncompressedSize64)
		if total > maxExtractBytes {
			return apperr.New(apperr.CodeUnsupportedArchive, "解压体积超限，已拒绝")
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
		}
		source, err := entry.Open()
		if err != nil {
			return apperr.Wrap(apperr.CodeUnsupportedArchive, "读取压缩包条目失败", err)
		}
		out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, entry.Mode())
		if err != nil {
			_ = source.Close()
			return apperr.Wrap(apperr.CodeInternal, "写入文件失败", err)
		}
		_, copyErr := io.Copy(out, source)
		_ = source.Close()
		_ = out.Close()
		if copyErr != nil {
			return apperr.Wrap(apperr.CodeUnsupportedArchive, "解压文件失败", copyErr)
		}
	}
	return nil
}

func safeJoin(base, name string) (string, error) {
	cleaned := filepath.Clean(filepath.Join(base, name))
	relative, err := filepath.Rel(base, cleaned)
	if err != nil || strings.HasPrefix(relative, "..") {
		return "", apperr.New(apperr.CodeUnsupportedArchive, "压缩包包含越界路径")
	}
	return cleaned, nil
}

func sanitizeFolder(value string) string {
	trimmed := strings.TrimSpace(value)
	trimmed = strings.ReplaceAll(trimmed, " ", "_")
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, trimmed)
	return strings.Trim(cleaned, "-.")
}

func dirSize(root string) (int64, error) {
	total := int64(0)
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = file.Close()
	}()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// moveDir 优先同盘 rename，跨设备时回退为复制后删除。
func moveDir(source, target string) error {
	if err := os.Rename(source, target); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := copyDir(source, target); err != nil {
		return err
	}
	return os.RemoveAll(source)
}

func copyDir(source, target string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, info.Mode().Perm())
	})
}
