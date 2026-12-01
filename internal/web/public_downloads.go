package web

import (
	"sort"
	"strings"

	"github.com/lifei6671/opensource-hub/internal/site"
)

func platformFromUserAgent(agent string) string {
	agent = strings.ToLower(agent)
	switch {
	case strings.Contains(agent, "android"):
		return "android"
	case strings.Contains(agent, "iphone"), strings.Contains(agent, "ipad"):
		return "ios"
	case strings.Contains(agent, "windows"):
		return "windows"
	case strings.Contains(agent, "macintosh"), strings.Contains(agent, "mac os"):
		return "macos"
	case strings.Contains(agent, "linux"):
		return "linux"
	default:
		return ""
	}
}

func installationFile(asset site.Asset) bool {
	return asset.Platform != "unknown" && (asset.PackageType == "installer" || asset.PackageType == "portable" || asset.PackageType == "archive")
}

func downloadRank(asset site.Asset) int {
	if asset.PackageType != "installer" {
		if asset.PackageType == "portable" {
			return 3
		}
		return 4
	}
	switch asset.Format {
	case "exe", "dmg", "apk":
		return 0
	case "msi", "msix", "pkg":
		return 1
	default:
		return 2
	}
}

// Keep all source eligibility checks in site.Store. This only organizes the
// already-filtered page and chooses among explicitly recommended files.
func prepareDownloads(page *publicPage) {
	groups := map[string][]site.Asset{}
	page.OtherFiles.DownloadsOpen = page.DownloadsOpen
	for _, asset := range page.Assets {
		if installationFile(asset) {
			groups[asset.Platform] = append(groups[asset.Platform], asset)
		} else {
			page.OtherFiles.Assets = append(page.OtherFiles.Assets, asset)
		}
	}
	for _, platform := range platforms {
		if assets := groups[platform.Value]; len(assets) > 0 {
			page.AssetGroups = append(page.AssetGroups, assetGroup{Platform: platform.Value, Assets: assets, DownloadsOpen: page.DownloadsOpen})
		}
		for _, supported := range page.AppPlatforms {
			if page.Version != nil && supported == platform.Value && supported != page.Platform {
				page.DownloadPlatforms = append(page.DownloadPlatforms, platform)
			}
		}
	}
	if !page.DownloadsOpen || page.AssetTotal > len(page.Assets) {
		return
	}
	candidates := []site.Asset{}
	universal := []site.Asset{}
	architectures, operatingSystems, formats := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, asset := range page.Assets {
		if !asset.Recommended || !installationFile(asset) || len(asset.Sources) == 0 {
			continue
		}
		if page.Platform != "" && asset.Platform != page.Platform || page.Architecture != "" && asset.Architecture != page.Architecture {
			continue
		}
		candidates = append(candidates, asset)
		if asset.Architecture == "universal" {
			universal = append(universal, asset)
		}
		operatingSystems[asset.Platform] = true
		if asset.Architecture != "universal" {
			architectures[asset.Architecture] = true
		}
		formats[asset.Format] = true
	}
	if page.Architecture == "" && len(universal) > 0 {
		candidates = universal
		architectures = map[string]bool{}
	}
	// A single button must not silently choose a chip or Linux distribution.
	if len(operatingSystems) != 1 || len(architectures) > 1 || architectures["unknown"] || operatingSystems["linux"] && len(formats) > 1 {
		return
	}
	sort.SliceStable(candidates, func(i, j int) bool { return downloadRank(candidates[i]) < downloadRank(candidates[j]) })
	for _, asset := range candidates {
		chosen := -1
		for index, source := range asset.Sources {
			if source.Recommended {
				chosen = index
				break
			}
			if chosen < 0 && source.Type == "official" {
				chosen = index
			}
		}
		if chosen < 0 {
			continue
		}
		source := asset.Sources[chosen]
		label := "官方下载"
		if source.Type == "mirror" {
			label = "授权镜像：" + source.Name
		} else if source.Type != "official" {
			label = "国内加速（第三方）：" + source.Name
		}
		page.PrimaryDownload = &downloadView{source.Href, label, asset.Platform, asset.Architecture, assetFormat(asset), asset.Size}
		return
	}
}
