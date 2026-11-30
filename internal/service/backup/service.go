package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/server"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

type Manifest struct {
	World         string `json:"world"`
	GameName      string `json:"game_name"`
	ServerVersion string `json:"server_version"`
	PanelVersion  string `json:"panel_version"`
	CreatedAt     string `json:"created_at"`
	Kind          string `json:"kind"`
	Note          string `json:"note"`
}

type Policy struct {
	Keep             int    `json:"keep"`
	Schedule         string `json:"schedule"`
	StopBeforeBackup bool   `json:"stop_before_backup"`
	SaveWaitSeconds  int    `json:"save_wait_seconds"`
}

type Service struct {
	env    *env.Env
	server *server.Service
}

func New(environment *env.Env, serverService *server.Service) *Service {
	return &Service{env: environment, server: serverService}
}

type noopReporter struct{}

func (noopReporter) Report(int, string) {}

func (noopReporter) Log(string) {}

func (s *Service) CreateBeforeUpdate(ctx context.Context, actorID, note string) error {
	_, err := s.create(ctx, noopReporter{}, actorID, note, "before_update", false)
	return err
}

func (s *Service) Create(ctx context.Context, actorID, note, kind string, stopFirst bool) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeBackup,
		Group:   jobs.GroupArchive,
		ActorID: actorID,
		Payload: map[string]any{"note": note, "kind": kind, "stop_first": stopFirst},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			return s.create(runCtx, reporter, actorID, note, kind, stopFirst)
		},
	})
}

func (s *Service) create(ctx context.Context, reporter jobs.Reporter, actorID, note, kind string, stopFirst bool) (any, error) {
	paths := s.env.Driver.Paths()
	if _, err := os.Stat(paths.SavesDir); err != nil {
		return nil, apperr.Wrap(apperr.CodeNotFound, "未找到存档目录，无法备份", err).WithDetails(map[string]any{"path": paths.SavesDir})
	}
	consistent := false
	if stopFirst {
		reporter.Report(5, "按配置先停止服务器")
		if err := s.server.StopSync(ctx, actorID, false); err != nil {
			return nil, err
		}
		consistent = true
	} else if s.server.Snapshot(ctx).State.IsRunning() {
		reporter.Report(5, "通知游戏保存世界")
		if _, err := s.env.Telnet.Send(ctx, "saveworld"); err == nil {
			wait := time.Duration(s.env.Config.Backup.SaveWaitSeconds) * time.Second
			if wait <= 0 {
				wait = 20 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
			consistent = true
		}
	}
	if err := os.MkdirAll(s.env.BackupDir, 0o700); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "创建备份目录失败", err)
	}
	now := time.Now().UTC()
	filename := fmt.Sprintf("7dtd-%s-%s.tar.gz", sanitize(paths.SavesDir), now.Format("20060102-150405"))
	relative := filepath.Join(now.Format("2006"), now.Format("01"), filename)
	finalPath := filepath.Join(s.env.BackupDir, relative)
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "创建备份目录失败", err)
	}
	recordID := store.NewID()
	record := store.Backup{
		ID:            recordID,
		Filename:      filename,
		RelPath:       relative,
		Kind:          kind,
		Note:          note,
		Consistent:    consistent,
		State:         "creating",
		CreatedBy:     actorID,
		CreatedAt:     now,
		ServerVersion: s.server.Snapshot(ctx).Version,
	}
	record.World, record.GameName = s.readWorldInfo(ctx)
	if err := s.env.DB.InsertBackup(ctx, record); err != nil {
		return nil, err
	}
	reporter.Report(20, "正在打包存档")
	size, digest, err := s.archive(ctx, paths.SavesDir, finalPath, record, reporter)
	if err != nil {
		_ = s.env.DB.UpdateBackupState(ctx, recordID, "failed", 0, "")
		return nil, err
	}
	if err := s.env.DB.UpdateBackupState(ctx, recordID, "ready", size, digest); err != nil {
		return nil, err
	}
	reporter.Report(95, "清理过期备份")
	_ = s.cleanup(ctx)
	if remote, cfgErr := s.RemoteConfig(ctx); cfgErr == nil && remote.Enabled && remote.UploadAfterCreate && remote.URL != "" {
		reporter.Report(96, "上传到异地存储")
		if remoteURL, uploadErr := s.upload(ctx, remote, finalPath, filename); uploadErr != nil {
			_ = s.env.DB.SetBackupRemote(ctx, recordID, "failed", "")
			_ = s.env.Audit.Record(ctx, audit.Entry{
				ActorID:    actorID,
				Action:     "backup.remote_upload",
				TargetType: "backup",
				TargetID:   recordID,
				Detail:     map[string]any{"error": uploadErr.Error(), "filename": filename},
			})
		} else {
			_ = s.env.DB.SetBackupRemote(ctx, recordID, "uploaded", remoteURL)
			_ = s.pruneRemote(ctx, remote)
		}
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionBackupCreate,
		TargetType: "backup",
		TargetID:   recordID,
		Detail:     map[string]any{"filename": filename, "size": size, "kind": kind, "note": note, "consistent": consistent},
	})
	return map[string]any{"backup_id": recordID, "filename": filename, "size": size}, nil
}

func (s *Service) archive(ctx context.Context, sourceDir, target string, record store.Backup, reporter jobs.Reporter) (int64, string, error) {
	total, err := dirSize(sourceDir)
	if err != nil {
		return 0, "", err
	}
	if total > 0 {
		if err := ensureSpace(filepath.Dir(target), total); err != nil {
			return 0, "", err
		}
	}
	file, err := os.Create(target)
	if err != nil {
		return 0, "", apperr.Wrap(apperr.CodeInternal, "创建备份文件失败", err)
	}
	digest := sha256.New()
	writer := io.MultiWriter(file, digest)
	gzipWriter := gzip.NewWriter(writer)
	tarWriter := tar.NewWriter(gzipWriter)
	written := int64(0)
	manifest, err := json.Marshal(Manifest{
		World:         record.World,
		GameName:      record.GameName,
		ServerVersion: record.ServerVersion,
		PanelVersion:  s.env.Version,
		CreatedAt:     record.CreatedAt.Format(time.RFC3339),
		Kind:          record.Kind,
		Note:          record.Note,
	})
	if err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		_ = file.Close()
		return 0, "", apperr.Wrap(apperr.CodeInternal, "生成备份清单失败", err)
	}
	if err := tarWriter.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifest)), ModTime: time.Now()}); err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		_ = file.Close()
		return 0, "", apperr.Wrap(apperr.CodeInternal, "写入备份清单失败", err)
	}
	if _, err := tarWriter.Write(manifest); err != nil {
		_ = tarWriter.Close()
		_ = gzipWriter.Close()
		_ = file.Close()
		return 0, "", apperr.Wrap(apperr.CodeInternal, "写入备份清单失败", err)
	}
	base := filepath.Dir(sourceDir)
	err = filepath.Walk(sourceDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		relative, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		if info.IsDir() {
			header.Name += "/"
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return nil
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tarWriter, source)
		_ = source.Close()
		if copyErr != nil {
			return copyErr
		}
		written += info.Size()
		if reporter != nil && total > 0 {
			reporter.Report(20+int(written*70/total), "正在打包存档")
		}
		return nil
	})
	closeErr := tarWriter.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = gzipWriter.Close()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(target)
		return 0, "", apperr.Wrap(apperr.CodeInternal, "打包存档失败", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return 0, "", apperr.Wrap(apperr.CodeInternal, "读取备份文件失败", err)
	}
	return info.Size(), hex.EncodeToString(digest.Sum(nil)), nil
}

func (s *Service) List(ctx context.Context, limit int) ([]store.Backup, error) {
	return s.env.DB.ListBackups(ctx, limit)
}

func (s *Service) Restore(ctx context.Context, id, actorID, note string, startAfter bool) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeRestore,
		Group:   jobs.GroupArchive,
		ActorID: actorID,
		Payload: map[string]any{"backup_id": id, "start_after": startAfter},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			return s.restore(runCtx, reporter, id, actorID, note, startAfter)
		},
	})
}

func (s *Service) restore(ctx context.Context, reporter jobs.Reporter, id, actorID, note string, startAfter bool) (any, error) {
	record, err := s.env.DB.BackupByID(ctx, id)
	if err != nil {
		return nil, err
	}
	sourcePath := filepath.Join(s.env.BackupDir, record.RelPath)
	if _, err := os.Stat(sourcePath); err != nil {
		return nil, apperr.Wrap(apperr.CodeNotFound, "备份文件不存在", err)
	}
	paths := s.env.Driver.Paths()
	reporter.Report(5, "停止服务器")
	if err := s.server.StopSync(ctx, actorID, true); err != nil {
		return nil, err
	}
	reporter.Report(15, "回档前先备份当前存档")
	if _, err := s.create(ctx, &silentReporter{}, actorID, "回档前自动备份："+note, "pre_restore", false); err != nil {
		return nil, apperr.Wrap(apperr.CodeRestoreFailed, "回档前备份失败，已中止", err)
	}
	tempDir, err := os.MkdirTemp(s.env.BackupDir, "restore-*")
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "创建临时目录失败", err)
	}
	defer func() {
		_ = os.RemoveAll(tempDir)
	}()
	reporter.Report(35, "解包备份文件")
	if err := extractTarGz(sourcePath, tempDir, reporter); err != nil {
		return nil, err
	}
	extractedSaves := filepath.Join(tempDir, filepath.Base(paths.SavesDir))
	if _, err := os.Stat(extractedSaves); err != nil {
		return nil, apperr.New(apperr.CodeRestoreFailed, "备份包中未找到存档目录，可能不是本面板生成的备份")
	}
	reporter.Report(70, "替换存档目录")
	backupOld := paths.SavesDir + ".pre-restore-" + time.Now().Format("20060102150405")
	if _, err := os.Stat(paths.SavesDir); err == nil {
		if err := os.Rename(paths.SavesDir, backupOld); err != nil {
			return nil, apperr.Wrap(apperr.CodeRestoreFailed, "无法移动现有存档", err)
		}
	}
	if err := os.Rename(extractedSaves, paths.SavesDir); err != nil {
		if _, statErr := os.Stat(backupOld); statErr == nil {
			_ = os.Rename(backupOld, paths.SavesDir)
		}
		return nil, apperr.Wrap(apperr.CodeRestoreFailed, "替换存档失败，已回滚", err)
	}
	_ = os.RemoveAll(backupOld)
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionBackupRestore,
		TargetType: "backup",
		TargetID:   id,
		Detail:     map[string]any{"note": note, "start_after": startAfter, "filename": record.Filename},
	})
	if startAfter {
		reporter.Report(85, "回档完成，正在启动服务器")
		if err := s.server.StartSync(ctx); err != nil {
			return map[string]any{"restored": true, "started": false}, err
		}
	}
	return map[string]any{"restored": true, "started": startAfter}, nil
}

func (s *Service) Delete(ctx context.Context, id, actorID string) error {
	record, err := s.env.DB.BackupByID(ctx, id)
	if err != nil {
		return err
	}
	path := filepath.Join(s.env.BackupDir, record.RelPath)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return apperr.Wrap(apperr.CodeInternal, "删除备份文件失败", err)
	}
	if err := s.env.DB.DeleteBackup(ctx, id); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     "backup.delete",
		TargetType: "backup",
		TargetID:   id,
		Detail:     map[string]any{"filename": record.Filename},
	})
}

func (s *Service) FilePath(ctx context.Context, id string) (string, string, error) {
	record, err := s.env.DB.BackupByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	path := filepath.Join(s.env.BackupDir, record.RelPath)
	relative, err := filepath.Rel(s.env.BackupDir, path)
	if err != nil || strings.HasPrefix(relative, "..") {
		return "", "", apperr.New(apperr.CodeNotFound, "备份路径非法")
	}
	return path, record.Filename, nil
}

func (s *Service) Policy(ctx context.Context) (Policy, error) {
	policy := Policy{
		Keep:             s.env.Config.Backup.Keep,
		Schedule:         s.env.Config.Backup.Schedule,
		StopBeforeBackup: s.env.Config.Backup.StopBeforeBackup,
		SaveWaitSeconds:  s.env.Config.Backup.SaveWaitSeconds,
	}
	if raw, err := s.env.DB.Setting(ctx, "backup.policy"); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &policy)
	}
	return policy, nil
}

func (s *Service) UpdatePolicy(ctx context.Context, policy Policy, actorID string) error {
	if policy.Keep < 1 {
		return apperr.New(apperr.CodeValidationFailed, "保留份数至少为 1").WithField("keep", "至少 1 份")
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "序列化备份策略失败", err)
	}
	if err := s.env.DB.SetSetting(ctx, "backup.policy", string(raw), actorID, time.Now().UTC()); err != nil {
		return err
	}
	return s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionSettingsUpdate,
		TargetType: "backup_policy",
		Detail:     map[string]any{"policy": policy},
	})
}

func (s *Service) cleanup(ctx context.Context) error {
	policy, err := s.Policy(ctx)
	if err != nil {
		return err
	}
	excess, err := s.env.DB.ExcessBackups(ctx, policy.Keep)
	if err != nil {
		return err
	}
	sort.Slice(excess, func(i, j int) bool {
		return excess[i].CreatedAt.Before(excess[j].CreatedAt)
	})
	for _, item := range excess {
		path := filepath.Join(s.env.BackupDir, item.RelPath)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			continue
		}
		_ = s.env.DB.DeleteBackup(ctx, item.ID)
	}
	return nil
}

func (s *Service) readWorldInfo(ctx context.Context) (string, string) {
	document, err := servercfg.Load(s.env.Driver.Paths().ConfigFile)
	if err != nil {
		return "", ""
	}
	world, _ := document.Get("GameWorld")
	gameName, _ := document.Get("GameName")
	return world, gameName
}

func dirSize(root string) (int64, error) {
	total := int64(0)
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func ensureSpace(dir string, needed int64) error {
	diskInfo, err := platform.DiskInfo(dir)
	if err != nil {
		return nil
	}
	if diskInfo.Total-diskInfo.Used < uint64(needed) {
		return apperr.New(apperr.CodeConflict, "磁盘剩余空间不足，无法创建备份")
	}
	return nil
}

func extractTarGz(archivePath, targetDir string, reporter jobs.Reporter) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return apperr.Wrap(apperr.CodeRestoreFailed, "打开备份文件失败", err)
	}
	defer func() {
		_ = file.Close()
	}()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return apperr.Wrap(apperr.CodeRestoreFailed, "备份文件格式异常", err)
	}
	defer func() {
		_ = gzipReader.Close()
	}()
	reader := tar.NewReader(gzipReader)
	count := 0
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return apperr.Wrap(apperr.CodeRestoreFailed, "解包失败", err)
		}
		count++
		if count > 200000 {
			return apperr.New(apperr.CodeRestoreFailed, "备份包含过多文件，已中止")
		}
		destination, err := safeJoin(targetDir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return apperr.Wrap(apperr.CodeRestoreFailed, "创建目录失败", err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				return apperr.Wrap(apperr.CodeRestoreFailed, "创建目录失败", err)
			}
			out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return apperr.Wrap(apperr.CodeRestoreFailed, "写入文件失败", err)
			}
			if _, err := io.Copy(out, reader); err != nil {
				_ = out.Close()
				return apperr.Wrap(apperr.CodeRestoreFailed, "解包文件失败", err)
			}
			_ = out.Close()
		}
		if reporter != nil && count%200 == 0 {
			reporter.Report(-1, fmt.Sprintf("已解包 %d 个文件", count))
		}
	}
	return nil
}

func safeJoin(base, name string) (string, error) {
	cleaned := filepath.Clean(filepath.Join(base, name))
	relative, err := filepath.Rel(base, cleaned)
	if err != nil || strings.HasPrefix(relative, "..") {
		return "", apperr.New(apperr.CodeRestoreFailed, "备份包含越界路径")
	}
	return cleaned, nil
}

func sanitize(value string) string {
	base := filepath.Base(value)
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, base)
	if cleaned == "" {
		return "saves"
	}
	return cleaned
}

type silentReporter struct{}

func (silentReporter) Report(int, string) {}

func (silentReporter) Log(string) {}
