package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/lifei6671/opensource-hub/internal/release"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

// ImportSuggestions is transient editor input. Only a subsequent save persists these choices.
type ImportSuggestions struct {
	CategoryIDs []int64  `json:"category_ids"`
	TagIDs      []int64  `json:"tag_ids"`
	Platforms   []string `json:"platforms"`
	ReleaseTag  string   `json:"release_tag"`
	Warnings    []string `json:"warnings"`
	Failure     error    `json:"-"`
}

// This is a local editorial vocabulary, not a replacement for the site's taxonomy.
// Keys identify existing names/slugs; terms connect Chinese labels with repository topics.
var importVocabulary = []struct{ keys, terms string }{
	{"development 开发工具", "developer development ide code-editor terminal programming 开发 编程 终端"},
	{"system 系统工具", "system-utility system-monitor system-tools process-manager 系统工具 系统监控"},
	{"productivity 效率工具", "productivity automation launcher todo note-taking 效率 自动化 笔记 待办"},
	{"file-sync 文件传输与同步", "file-sync file-sharing file-transfer synchronization 文件同步 文件传输"},
	{"media 媒体播放与编辑", "video audio media-player video-editor music-player 视频 音频 播放器"},
	{"privacy 安全与隐私", "privacy security encryption password-manager 隐私 加密 密码管理"},
	{"download 下载工具 下载", "download downloader download-manager 下载 下载器"},
	{"design 图形与设计", "graphic-design image-editor drawing painting design-tools 绘图 图像编辑 设计工具"},
	{"local-ai 本地AI工具 本地ai工具", "llm local-ai local-llm ollama inference 大模型 本地模型"},
	{"reading 办公与阅读", "office ebook pdf-reader document-reader 办公 阅读 电子书"},
	{"browsers 浏览器", "browser web-browser 浏览器"},
	{"communication 通讯与社交", "chat messaging instant-messaging communication 聊天 通讯 即时通信"},
	{"games 游戏", "game gaming emulator 游戏 模拟器"},
	{"terminal 终端", "terminal terminal-emulator 终端"},
	{"ai 人工智能", "ai artificial-intelligence llm 人工智能 大模型"},
	{"notes 笔记", "notes note-taking 笔记"},
	{"cross-platform 跨平台", "cross-platform crossplatform 跨平台"},
}

func importTerm(text, term string) bool {
	text, term = strings.ToLower(text), strings.ToLower(term)
	if term == "" {
		return false
	}
	for _, r := range term {
		if unicode.Is(unicode.Han, r) {
			return strings.Contains(text, term)
		}
	}
	// Hyphens and punctuation delimit topics; short terms must not match inside words.
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	needle := strings.Join(strings.FieldsFunc(term, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	return strings.Contains(" "+strings.Join(words, " ")+" ", " "+needle+" ")
}

func matchesImportTaxon(name, slug, text string) bool {
	if importTerm(text, name) || importTerm(text, slug) {
		return true
	}
	for _, group := range importVocabulary {
		for _, key := range strings.Fields(group.keys) {
			if !strings.EqualFold(key, name) && !strings.EqualFold(key, slug) {
				continue
			}
			for _, term := range strings.Fields(group.terms) {
				if importTerm(text, term) {
					return true
				}
			}
		}
	}
	return false
}

func (s *Service) suggestImport(ctx context.Context, repo github.Repository) (*ImportSuggestions, error) {
	result := &ImportSuggestions{CategoryIDs: []int64{}, TagIDs: []int64{}, Platforms: []string{}, Warnings: []string{}}
	text := strings.Join(append([]string{repo.Name, repo.Description}, repo.Topics...), "\n")
	rows, err := s.DB.Read.QueryContext(ctx, `SELECT 'category',id,name,slug FROM categories UNION ALL SELECT 'tag',id,name,slug FROM tags ORDER BY 1,2`)
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var kind, name, slug string
		var id int64
		if err = rows.Scan(&kind, &id, &name, &slug); err != nil {
			rows.Close()
			return result, err
		}
		if !matchesImportTaxon(name, slug, text) {
			continue
		}
		if kind == "category" && len(result.CategoryIDs) < 100 {
			result.CategoryIDs = append(result.CategoryIDs, id)
		}
		if kind == "tag" && len(result.TagIDs) < 100 {
			result.TagIDs = append(result.TagIDs, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	// Recognition is optional and bounded separately from importing the repository.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	tag, assets, err := s.GitHub.NewestReleaseAssets(ctx, repo)
	if err != nil {
		result.Warnings = append(result.Warnings, "平台识别暂不可用，请手动选择。")
		return result, fmt.Errorf("import platform suggestions: %w", err)
	}
	result.ReleaseTag = tag
	platforms := map[string]bool{}
	for _, asset := range assets {
		if asset.State != "uploaded" {
			continue
		}
		c := release.Classify(asset.Name, nil)
		if c.PackageType != "installer" && c.PackageType != "portable" && c.PackageType != "archive" && c.Format != "exe" {
			continue
		}
		if c.PackageType == "source" || c.PackageType == "debug" {
			continue
		}
		if c.Platform != "unknown" {
			platforms[c.Platform] = true
		}
	}
	for _, platform := range []string{"windows", "macos", "linux", "android", "ios"} {
		if platforms[platform] {
			result.Platforms = append(result.Platforms, platform)
		}
	}
	if len(result.Platforms) == 0 {
		result.Warnings = append(result.Warnings, "未从最新发布中识别到平台，请手动选择。")
	}
	return result, nil
}
