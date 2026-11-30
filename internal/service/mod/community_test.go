package mod

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommunityCatalogIntegrity(t *testing.T) {
	keys := make(map[string]bool)
	folders := make(map[string]bool)
	repos := make(map[string]bool)
	for _, entry := range communityCatalog {
		if entry.Key == "" || entry.Name == "" || entry.Repo == "" || entry.Folder == "" {
			t.Fatalf("目录条目字段不完整: %+v", entry)
		}
		if keys[entry.Key] {
			t.Fatalf("重复的 key: %s", entry.Key)
		}
		if folders[entry.Folder] {
			t.Fatalf("重复的目录名: %s", entry.Folder)
		}
		if repos[entry.Repo] {
			t.Fatalf("重复的仓库: %s", entry.Repo)
		}
		if sanitizeFolder(entry.Folder) != entry.Folder {
			t.Fatalf("目录名会被清洗改变: %s", entry.Folder)
		}
		keys[entry.Key] = true
		folders[entry.Folder] = true
		repos[entry.Repo] = true
	}
}

func TestCommunityReleaseResolution(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/example/mod/releases/latest" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{
			"tag_name":"v1.2.3",
			"html_url":"https://github.com/example/mod/releases/tag/v1.2.3",
			"assets":[
				{"name":"mod.zip.sha256","browser_download_url":"https://example.com/mod.zip.sha256"},
				{"name":"mod-1.2.3.zip","browser_download_url":"https://example.com/mod-old.zip"},
				{"name":"mod.zip","browser_download_url":"https://example.com/mod.zip"}
			]
		}`)
	}))
	defer server.Close()

	resolver := newReleaseResolver()
	resolver.apiBase = server.URL
	entry := CommunityEntry{Key: "test", Repo: "example/mod", Asset: "mod.zip"}
	release := resolver.get(context.Background(), entry, true)
	if release.Version != "1.2.3" {
		t.Fatalf("版本号不正确: %q", release.Version)
	}
	if release.Download != "https://example.com/mod.zip" {
		t.Fatalf("未选中指定资产: %q", release.Download)
	}
	if release.Err != "" {
		t.Fatalf("解析发布信息报错: %s", release.Err)
	}

	// 第二次请求应命中缓存：关闭服务后仍能取到相同结果。
	server.Close()
	cached := resolver.get(context.Background(), entry, false)
	if cached.Download != release.Download || cached.Err != "" {
		t.Fatalf("缓存命中异常: %+v", cached)
	}
}

func TestCommunityReleaseNoZip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"tag_name":"v1.0.0","assets":[{"name":"mod.tar.gz","browser_download_url":"https://example.com/mod.tar.gz"}]}`)
	}))
	defer server.Close()

	resolver := newReleaseResolver()
	resolver.apiBase = server.URL
	release := resolver.get(context.Background(), CommunityEntry{Repo: "example/mod"}, true)
	if release.Err == "" || release.Download != "" {
		t.Fatalf("无 zip 资产时应报错: %+v", release)
	}
}
