package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}

func TestMigrate_WhenCalledTwice_ExpectIdempotent(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("首次迁移失败: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("重复迁移不应报错: %v", err)
	}
	versions, err := db.AppliedMigrations(context.Background())
	if err != nil {
		t.Fatalf("读取迁移记录失败: %v", err)
	}
	if len(versions) != 4 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 {
		t.Fatalf("迁移记录应为 [1 2 3 4]，实际 %v", versions)
	}
}

func TestSplitStatements_WhenScriptHasTrigger_ExpectGrouped(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	raw, err := migrationsFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatalf("读取迁移脚本失败: %v", err)
	}
	statements := SplitStatements(string(raw))
	if len(statements) != 12 {
		t.Fatalf("迁移脚本应拆出 12 条语句，实际 %d", len(statements))
	}
	triggers := 0
	for _, statement := range statements {
		if !strings.HasSuffix(statement, ";") {
			t.Fatalf("语句未以分号结尾: %s", statement)
		}
		if strings.HasPrefix(strings.ToUpper(statement), "CREATE TRIGGER") {
			triggers++
			if !strings.Contains(strings.ToUpper(statement), "BEGIN") || !strings.HasSuffix(strings.ToUpper(statement), "END;") {
				t.Fatalf("触发器语句拆分错误: %s", statement)
			}
		}
	}
	if triggers != 2 {
		t.Fatalf("应有 2 个触发器，实际 %d", triggers)
	}
}

func TestAuditLogs_WhenUpdateAttempted_ExpectRejected(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	entry, err := db.AppendAudit(context.Background(), AuditEntry{
		TS:     time.Now(),
		Action: "test.action",
		Result: "ok",
	})
	if err != nil {
		t.Fatalf("写入审计失败: %v", err)
	}
	if _, err := db.sql.ExecContext(context.Background(), `UPDATE audit_logs SET action = 'tampered' WHERE id = ?`, entry.ID); err == nil {
		t.Fatal("审计记录不应允许更新")
	}
	if _, err := db.sql.ExecContext(context.Background(), `DELETE FROM audit_logs WHERE id = ?`, entry.ID); err == nil {
		t.Fatal("审计记录不应允许删除")
	}
}

func TestAppendAudit_WhenMultipleEntries_ExpectHashChain(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	first, err := db.AppendAudit(context.Background(), AuditEntry{TS: time.Now(), Action: "test.first", Result: "ok"})
	if err != nil {
		t.Fatalf("写入第一条审计失败: %v", err)
	}
	second, err := db.AppendAudit(context.Background(), AuditEntry{TS: time.Now().Add(time.Second), Action: "test.second", Result: "ok"})
	if err != nil {
		t.Fatalf("写入第二条审计失败: %v", err)
	}
	if first.PrevHash != "" {
		t.Fatalf("首条记录的 prev_hash 应为空，实际 %s", first.PrevHash)
	}
	if second.PrevHash != first.Hash {
		t.Fatalf("第二条记录的 prev_hash 应等于第一条的 hash")
	}
	entries, err := db.ListAudit(context.Background(), 10)
	if err != nil {
		t.Fatalf("查询审计失败: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("应有 2 条记录，实际 %d", len(entries))
	}
	if entries[0].Action != "test.second" {
		t.Fatalf("审计应按时间倒序，首条实际为 %s", entries[0].Action)
	}
}

func TestCreateUser_WhenUsernameDuplicated_ExpectConflict(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	now := time.Now()
	user := User{ID: NewID(), Username: "admin", PasswordHash: "x", Role: "super", CreatedAt: now, UpdatedAt: now}
	if err := db.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("创建账号失败: %v", err)
	}
	duplicate := User{ID: NewID(), Username: "admin", PasswordHash: "y", Role: "ops", CreatedAt: now, UpdatedAt: now}
	if err := db.CreateUser(context.Background(), duplicate); err == nil {
		t.Fatal("重复账号应被拒绝")
	}
}

func TestUserByUsername_WhenMissing_ExpectNotFound(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if _, err := db.UserByUsername(context.Background(), "ghost"); err == nil {
		t.Fatal("不存在的账号应返回错误")
	}
}

func TestDeleteExpiredSessions_WhenExpired_ExpectRemoved(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	now := time.Now()
	user := User{ID: NewID(), Username: "admin", PasswordHash: "x", Role: "super", CreatedAt: now, UpdatedAt: now}
	if err := db.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("创建账号失败: %v", err)
	}
	session := Session{
		ID:         NewID(),
		UserID:     user.ID,
		TokenHash:  "hash",
		CreatedAt:  now.Add(-2 * time.Hour),
		LastSeenAt: now.Add(-2 * time.Hour),
		ExpiresAt:  now.Add(-time.Hour),
	}
	if err := db.CreateSession(context.Background(), session); err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	removed, err := db.DeleteExpiredSessions(context.Background(), now)
	if err != nil {
		t.Fatalf("清理会话失败: %v", err)
	}
	if removed != 1 {
		t.Fatalf("应清理 1 条会话，实际 %d", removed)
	}
}

func TestRecentMetrics_WithHostFields_ExpectRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	sample := MetricSample{
		TS:         now,
		CPUPercent: 12.5,
		MemUsed:    1 << 30,
		MemTotal:   4 << 30,
		SwapUsed:   0,
		SwapTotal:  2 << 30,
		DiskUsed:   10 << 30,
		DiskTotal:  40 << 30,
		HostCPU:    37.5,
		HostMem:    2 << 30,
	}
	if err := db.InsertMetric(ctx, sample); err != nil {
		t.Fatalf("写入指标失败: %v", err)
	}
	samples, err := db.RecentMetrics(ctx, now.Add(-time.Minute), 10)
	if err != nil {
		t.Fatalf("读取指标失败: %v", err)
	}
	if len(samples) != 1 {
		t.Fatalf("应读到 1 条指标，实际 %d", len(samples))
	}
	if samples[0].HostCPU != 37.5 || samples[0].HostMem != 2<<30 {
		t.Fatalf("主机字段读取错误: %+v", samples[0])
	}
}
