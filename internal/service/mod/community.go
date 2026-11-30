package mod

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

// CommunityEntry 是内置的社区模组目录条目。发布包地址在运行时从 GitHub Releases 解析，
// 避免把带版本号的下载链接写死在代码里；Asset 用于在多产物发布中选定 zip（留空取第一个 zip）。
type CommunityEntry struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Category    string `json:"category"`
	Compat      string `json:"compat"`
	Folder      string `json:"folder"`
	Repo        string `json:"repo"`
	Asset       string `json:"asset,omitempty"`
}

// communityCatalog 只收录开源、有 Release zip、且经检查 ModInfo.xml 可解析的服务端模组。
// Compat 是发布包声明的适配版本，安装前请管理员自行核对服务器版本。
var communityCatalog = []CommunityEntry{
	{Key: "improved-hordes", Name: "Improved Hordes", Description: "重写尸潮行为，分阶段生成步行尸潮，支持配置与Heat Map联动", Author: "FilUnderscore", Category: "玩法", Compat: "V2.x", Folder: "ImprovedHordes", Repo: "FilUnderscore/ImprovedHordes", Asset: "ImprovedHordes.zip"},
	{Key: "robotic-inbox", Name: "Robotic Inbox", Description: "特殊收纳箱：自动把物品整理分发到附近的储物箱与工作站", Author: "kanaverum", Category: "便利", Compat: "V1.4", Folder: "kanaverum-robotic-inbox", Repo: "jonathan-robertson/robotic-inbox", Asset: "robotic-inbox-6.1.1-7dtd-1.4-b8.zip"},
	{Key: "quantum-elevators", Name: "Quantum Elevators", Description: "放置式电梯面板，支持远距离垂直传送（需配置）", Author: "kanaverum", Category: "便利", Compat: "V1.4", Folder: "kanaverum-quantum-elevators", Repo: "jonathan-robertson/quantum-elevators", Asset: "quantum-elevators-5.0.1-7dtd-1.4-b8.zip"},
	{Key: "amnesia", Name: "Amnesia", Description: "按条件重置玩家进度（死亡后丢失技能/背包等），适合硬核服", Author: "kanaverum", Category: "玩法", Compat: "V1.0+", Folder: "kanaverum-amnesia", Repo: "jonathan-robertson/amnesia", Asset: "amnesia.zip"},
	{Key: "kitsune-auger-reach", Name: "Kitsune Auger Reach", Description: "增加电钻/铲子的挖掘距离，纯服务端 XML 修改", Author: "Kitsune-Den", Category: "平衡", Compat: "V3.x", Folder: "KitsuneAugerReach", Repo: "Kitsune-Den/KitsuneAugerReach"},
	{Key: "kitsune-trap-xp", Name: "Kitsune Trap XP", Description: "陷阱击杀给满额经验，支持小队共享", Author: "Kitsune-Den", Category: "平衡", Compat: "V2.6", Folder: "KitsuneTrapXP", Repo: "Kitsune-Den/KitsuneTrapXP", Asset: "KitsuneTrapXP-0.8.1-V2.6.zip"},
	{Key: "kitsune-pvp", Name: "Kitsune PvP Extended", Description: "服务端 PvP 伤害再平衡，PvE 保持原版", Author: "Kitsune-Den", Category: "平衡", Compat: "V2.x", Folder: "KitsunePvPExtended", Repo: "Kitsune-Den/KitsunePvPExtended"},
	{Key: "kitsune-zombie-reach", Name: "Kitsune Zombie Reach", Description: "缩短僵尸水平近战距离，降低隔墙打人的问题", Author: "Kitsune-Den", Category: "平衡", Compat: "V2.x", Folder: "KitsuneZombieReach", Repo: "Kitsune-Den/KitsuneZombieReach"},
	{Key: "kitsune-spikes", Name: "Kitsune Spikes Extended", Description: "可点燃的钢制尖刺与可升级锥形陷阱", Author: "Kitsune-Den", Category: "玩法", Compat: "V3.x", Folder: "KitsuneSpikesExtended", Repo: "Kitsune-Den/KitsuneSpikesExtended"},
	{Key: "server7", Name: "Server7", Description: "服务器与 Discord 联动：通知、指令、报表等集成", Author: "thiagorigonatti", Category: "集成", Compat: "V1.0+", Folder: "Server7", Repo: "thiagorigonatti/server-7", Asset: "Server7.zip"},
}

type cachedRelease struct {
	Version   string
	Download  string
	Page      string
	FetchedAt time.Time
	Err       string
}

type releaseResolver struct {
	mu      sync.Mutex
	cache   map[string]cachedRelease
	client  *http.Client
	apiBase string
}

func newReleaseResolver() *releaseResolver {
	return &releaseResolver{
		cache:   make(map[string]cachedRelease),
		client:  &http.Client{Timeout: 12 * time.Second},
		apiBase: "https://api.github.com",
	}
}

func (resolver *releaseResolver) get(ctx context.Context, entry CommunityEntry, force bool) cachedRelease {
	ttl := 30 * time.Minute
	resolver.mu.Lock()
	cached, ok := resolver.cache[entry.Repo]
	resolver.mu.Unlock()
	if ok && !force {
		lifetime := time.Since(cached.FetchedAt)
		if (cached.Err == "" && lifetime < ttl) || (cached.Err != "" && lifetime < 2*time.Minute) {
			return cached
		}
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/repos/%s/releases/latest", resolver.apiBase, entry.Repo), nil)
	if err != nil {
		return cachedRelease{Err: "无法构造 GitHub 请求", FetchedAt: time.Now()}
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "7dtd-admin-community-catalog")
	response, err := resolver.client.Do(request)
	if err != nil {
		if ok {
			cached.Err = "GitHub 暂不可达，显示上次缓存的版本信息"
			return cached
		}
		return cachedRelease{Err: "GitHub 暂不可达，请稍后重试", FetchedAt: time.Now()}
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return cachedRelease{Err: fmt.Sprintf("GitHub 返回 HTTP %d", response.StatusCode), FetchedAt: time.Now()}
	}
	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(response.Body).Decode(&release); err != nil {
		return cachedRelease{Err: "解析 GitHub 发布信息失败", FetchedAt: time.Now()}
	}
	result := cachedRelease{Version: strings.TrimPrefix(release.TagName, "v"), Page: release.HTMLURL, FetchedAt: time.Now()}
	for _, asset := range release.Assets {
		if !strings.HasSuffix(strings.ToLower(asset.Name), ".zip") {
			continue
		}
		if entry.Asset != "" && asset.Name != entry.Asset {
			continue
		}
		result.Download = asset.URL
		break
	}
	if result.Download == "" {
		result.Err = "该发布没有可下载的 zip 包"
	}
	resolver.mu.Lock()
	resolver.cache[entry.Repo] = result
	resolver.mu.Unlock()
	return result
}

// CommunityMod 是社区库返回给前端的目录项。
type CommunityMod struct {
	Key              string `json:"key"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Author           string `json:"author"`
	Category         string `json:"category"`
	Compat           string `json:"compat"`
	Repo             string `json:"repo"`
	Folder           string `json:"folder"`
	LatestVersion    string `json:"latest_version"`
	ReleaseURL       string `json:"release_url"`
	DownloadURL      string `json:"download_url"`
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installed_version"`
	UpToDate         bool   `json:"up_to_date"`
	Error            string `json:"error"`
}

func (s *Service) CommunityList(ctx context.Context, force bool) []CommunityMod {
	installed := make(map[string]store.Mod)
	if records, err := s.env.DB.ListMods(ctx); err == nil {
		for _, record := range records {
			installed[record.Folder] = record
		}
	}

	result := make([]CommunityMod, len(communityCatalog))
	var wg sync.WaitGroup
	semaphore := make(chan struct{}, 6)
	for index, entry := range communityCatalog {
		result[index] = CommunityMod{
			Key: entry.Key, Name: entry.Name, Description: entry.Description,
			Author: entry.Author, Category: entry.Category, Compat: entry.Compat,
			Repo: entry.Repo, Folder: entry.Folder,
		}
		wg.Add(1)
		go func(index int, entry CommunityEntry) {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			release := s.community.get(ctx, entry, force)
			item := &result[index]
			item.LatestVersion = release.Version
			item.ReleaseURL = release.Page
			item.DownloadURL = release.Download
			item.Error = release.Err
			if record, ok := installed[entry.Folder]; ok {
				item.Installed = true
				item.InstalledVersion = record.Version
				item.UpToDate = release.Version != "" &&
					strings.HasPrefix(record.Version, release.Version)
			}
		}(index, entry)
	}
	wg.Wait()
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Installed != result[j].Installed {
			return !result[i].Installed
		}
		return result[i].Name < result[j].Name
	})
	return result
}

// CommunityInstall 一键安装/更新社区模组。安装以任务形式执行，避免下载大包时阻塞 HTTP 请求。
func (s *Service) CommunityInstall(ctx context.Context, key, actorID string) (jobs.Job, error) {
	var entry *CommunityEntry
	for index := range communityCatalog {
		if communityCatalog[index].Key == key {
			entry = &communityCatalog[index]
			break
		}
	}
	if entry == nil {
		return jobs.Job{}, apperr.New(apperr.CodeNotFound, "社区库中未找到该模组")
	}
	release := s.community.get(ctx, *entry, false)
	if release.Download == "" {
		message := "无法获取下载地址，请稍后重试"
		if release.Err != "" {
			message = release.Err
		}
		return jobs.Job{}, apperr.New(apperr.CodeInternal, message)
	}
	downloadURL := release.Download
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeModPull,
		Group:   jobs.GroupMods,
		ActorID: actorID,
		Payload: map[string]any{"key": key, "url": downloadURL},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			reporter.Report(10, fmt.Sprintf("正在下载 %s", entry.Name))
			existing, err := s.env.DB.ModByFolder(runCtx, entry.Folder)
			if err == nil && existing.ID != "" {
				reporter.Report(35, "已安装同名模组，正在更新")
				record, updateErr := s.Update(runCtx, existing.ID, actorID)
				if updateErr != nil {
					return nil, updateErr
				}
				reporter.Report(100, fmt.Sprintf("%s 已更新到 %s", entry.Name, record.Version))
				return map[string]any{"key": key, "folder": record.Folder, "mode": "updated"}, nil
			}
			archivePath, cleanup, err := s.fetchArchive(runCtx, downloadURL)
			if err != nil {
				return nil, err
			}
			defer cleanup()
			reporter.Report(55, "正在校验并解压")
			record, err := s.installArchive(runCtx, archivePath, entry.Folder+".zip", actorID, "community", downloadURL)
			if err != nil {
				return nil, err
			}
			reporter.Report(100, fmt.Sprintf("%s 已安装 %s", entry.Name, record.Version))
			return map[string]any{"key": key, "folder": record.Folder, "mode": "installed"}, nil
		},
	})
}
